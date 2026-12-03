package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"grokbot/internal/platform"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type testSecretStore struct {
	gcm cipher.AEAD
}

func (s *testSecretStore) Decrypt(ciphertextBase64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(ciphertextBase64)
	if err != nil {
		return "", errors.New("bad base64")
	}
	if len(raw) < 3+12+16 || string(raw[:3]) != "v10" {
		return "", errors.New("bad format")
	}
	plain, err := s.gcm.Open(nil, raw[3:15], raw[15:], nil)
	if err != nil {
		return "", errors.New("decrypt failed")
	}
	return string(plain), nil
}

func (s *testSecretStore) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := s.gcm.Seal(nil, nonce, []byte(plaintext), nil)
	out := make([]byte, 0, 3+len(nonce)+len(ct))
	out = append(out, "v10"...)
	out = append(out, nonce...)
	out = append(out, ct...)
	return base64.StdEncoding.EncodeToString(out), nil
}

func newTestSecretStore(t *testing.T) platform.SecretStore {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	return &testSecretStore{gcm: gcm}
}

func installTestSecretStore(t *testing.T) platform.SecretStore {
	t.Helper()
	store := newTestSecretStore(t)
	orig := openSecretStoreFn
	openSecretStoreFn = func(_ string) (platform.SecretStore, error) { return store, nil }
	t.Cleanup(func() { openSecretStoreFn = orig })
	return store
}

func makeTestJWT(expUnix int64, email string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := map[string]any{"exp": expUnix, "sub": "u-1"}
	if email != "" {
		payload["email"] = email
	}
	payBytes, _ := json.Marshal(payload)
	pay := base64.RawURLEncoding.EncodeToString(payBytes)
	return hdr + "." + pay + ".sig"
}

func writeTestAppDataSecretsToPath(t *testing.T, path string, outerFields map[string]any, accounts map[string]map[string]string, active string) {
	t.Helper()
	outer := map[string]any{}
	maps.Copy(outer, outerFields)
	if accounts != nil {
		encodedAccounts := map[string]map[string]string{}
		for aid, fields := range accounts {
			encodedAccounts[aid] = map[string]string{}
			maps.Copy(encodedAccounts[aid], fields)
		}
		innerBytes, _ := json.Marshal(map[string]any{
			"active":   active,
			"accounts": encodedAccounts,
		})
		outer["cursor-accounts"] = string(innerBytes)
	}
	outerBytes, _ := json.Marshal(outer)
	if err := os.WriteFile(path, outerBytes, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeTestAppDataSecrets(t *testing.T, outerFields map[string]any, accounts map[string]map[string]string, active string) string {
	t.Helper()
	dir := t.TempDir()
	writeTestAppDataSecretsToPath(t, filepath.Join(dir, "sand-secrets.json"), outerFields, accounts, active)
	return dir
}

func writePersistenceSlice(t *testing.T, appDataDir, logicalKey string, value any) {
	t.Helper()
	persistDir := filepath.Join(appDataDir, "sand-client-persistence")
	if err := os.MkdirAll(persistDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stem := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(logicalKey)))
	raw, err := json.Marshal(map[string]any{"value": value})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(persistDir, stem+".blob"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

type testCLIEnv struct {
	t            *testing.T
	Secrets      platform.SecretStore
	AccessToken  string
	RefreshToken string
	AppDataDir   string
	ConfigPath   string
	BackendURL   string
}

func newTestCLIEnv(t *testing.T, backendURL string) *testCLIEnv {
	t.Helper()
	store := installTestSecretStore(t)
	validJWT := makeTestJWT(time.Now().Add(time.Hour).Unix(), "cli@example.com")
	refreshTok := "ref-secret-token"
	accSealed, _ := seal(store, validJWT)
	refSealed, _ := seal(store, refreshTok)
	machSealed, _ := seal(store, "mach-1")
	teamSealed, _ := seal(store, "team-1")
	profileJSON, _ := json.Marshal(map[string]string{"email": "cli@example.com"})
	profileSealed, _ := seal(store, string(profileJSON))

	appData := writeTestAppDataSecrets(t, map[string]any{
		"cursor-machine-id": machSealed,
	}, map[string]map[string]string{
		"acc-1": {
			"cursor-access-token":     accSealed,
			"cursor-refresh-token":    refSealed,
			"cursor-selected-team-id": teamSealed,
			"cursor-account-profile":  profileSealed,
		},
	}, "acc-1")

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfgContent := fmt.Sprintf("app_data_dir = %q\nbackend_url = %q\n\n[proxy]\nmode = \"direct\"\n", appData, backendURL)
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}

	return &testCLIEnv{
		t:            t,
		Secrets:      store,
		AccessToken:  validJWT,
		RefreshToken: refreshTok,
		AppDataDir:   appData,
		ConfigPath:   cfgPath,
		BackendURL:   backendURL,
	}
}

func runCLICaptured(t *testing.T, ctx context.Context, argv []string) (int, string, string, error) {
	t.Helper()
	var stderrBuf syncBuffer
	setObsTestWriter(&stderrBuf)
	cleanupObs := func() {
		setObsTestWriter(nil)
		resetDefaultObserver()
	}
	t.Cleanup(cleanupObs)
	defer cleanupObs()

	origStdout := os.Stdout
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = wPipe

	outCh := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, rPipe)
		_ = rPipe.Close()
		outCh <- buf.String()
	}()

	code, runErr := run(ctx, argv)
	_ = wPipe.Close()
	os.Stdout = origStdout
	stdout := <-outCh
	return code, stdout, stderrBuf.String(), runErr
}

func (e *testCLIEnv) run(ctx context.Context, args ...string) (int, string, string, error) {
	e.t.Helper()
	argv := append([]string{"--config", e.ConfigPath}, args...)
	return runCLICaptured(e.t, ctx, argv)
}

func (e *testCLIEnv) runJSON(ctx context.Context, args ...string) (int, map[string]any, string, error) {
	e.t.Helper()
	argv := append([]string{"--config", e.ConfigPath, "--json"}, args...)
	code, stdout, stderr, err := runCLICaptured(e.t, ctx, argv)
	var parsed map[string]any
	if trimmed := strings.TrimSpace(stdout); trimmed != "" {
		if uErr := json.Unmarshal([]byte(trimmed), &parsed); uErr != nil {
			e.t.Fatalf("failed to parse JSON stdout %q: %v", stdout, uErr)
		}
	}
	return code, parsed, stderr, err
}

func b64JSON(t *testing.T, obj any) string {
	t.Helper()
	raw, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func writeConnectFrame(t *testing.T, w io.Writer, flusher http.Flusher, payload any, compress bool) {
	t.Helper()
	var frame []byte
	if compress {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		var gzBuf bytes.Buffer
		gz := gzip.NewWriter(&gzBuf)
		if _, err := gz.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		compressed := gzBuf.Bytes()
		frame = make([]byte, 5+len(compressed))
		frame[0] = 0x01
		binary.BigEndian.PutUint32(frame[1:5], uint32(len(compressed)))
		copy(frame[5:], compressed)
	} else {
		var err error
		frame, err = encodeConnectEnvelope(payload)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Write(frame); err != nil {
		return
	}
	if flusher != nil {
		flusher.Flush()
	}
}

func writeConnectEndError(t *testing.T, w io.Writer, flusher http.Flusher, errObj map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"error": errObj})
	if err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, 5+len(raw))
	frame[0] = 0x02
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(raw)))
	copy(frame[5:], raw)
	_, _ = w.Write(frame)
	if flusher != nil {
		flusher.Flush()
	}
}

func assertValidJSONL(t *testing.T, rawStderr string, forbidden ...string) {
	t.Helper()
	trimmed := strings.TrimSpace(rawStderr)
	if trimmed == "" {
		t.Fatal("expected non-empty JSONL stderr output")
	}
	for line := range strings.SplitSeq(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !json.Valid([]byte(line)) {
			t.Fatalf("invalid JSONL stderr line: %q", line)
		}
	}
	for _, secret := range forbidden {
		if secret != "" && strings.Contains(rawStderr, secret) {
			t.Fatalf("stderr leaked forbidden secret %q: %s", secret, rawStderr)
		}
	}
}

func isAmbiguousAgentError(err error) bool {
	var target *ambiguousAgentError
	return errors.As(err, &target)
}
