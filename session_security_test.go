package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"grokbot/internal/i18n"
	"grokbot/internal/platform"
)

type endlessZeroLineReader struct {
	chunk []byte
}

func (r *endlessZeroLineReader) Read(p []byte) (int, error) {
	if len(r.chunk) == 0 {
		r.chunk = bytes.Repeat([]byte("a"), 64*1024)
	}
	return copy(p, r.chunk), nil
}

type ssePaddingReader struct {
	header     string
	headerOff  int
	chunkLine  []byte
	remaining  int
	curLine    []byte
	curLineOff int
	trailer    string
	trailerOff int
}

func newSSEPaddingReader(header string, totalEventBytes int, trailer string) *ssePaddingReader {
	const lineSize = 16 * 1024
	chunk := make([]byte, lineSize)
	chunk[0] = ':'
	chunk[1] = ' '
	for i := 2; i < lineSize-2; i++ {
		chunk[i] = 'x'
	}
	chunk[lineSize-2] = '\r'
	chunk[lineSize-1] = '\n'
	return &ssePaddingReader{
		header:    header,
		chunkLine: chunk,
		remaining: totalEventBytes - len(header),
		trailer:   trailer,
	}
}

func (r *ssePaddingReader) Read(p []byte) (int, error) {
	if r.headerOff < len(r.header) {
		n := copy(p, r.header[r.headerOff:])
		r.headerOff += n
		return n, nil
	}
	if r.curLineOff < len(r.curLine) {
		n := copy(p, r.curLine[r.curLineOff:])
		r.curLineOff += n
		return n, nil
	}
	if r.remaining > 0 {
		if r.remaining >= len(r.chunkLine) {
			r.remaining -= len(r.chunkLine)
			r.curLine = r.chunkLine
		} else {
			tailLen := r.remaining
			r.remaining = 0
			last := make([]byte, tailLen)
			last[0] = ':'
			for i := 1; i < tailLen-2; i++ {
				last[i] = 'x'
			}
			if tailLen >= 4 {
				last[tailLen-2] = '\r'
				last[tailLen-1] = '\n'
			} else if tailLen >= 2 {
				if tailLen == 3 {
					last[1] = 'x'
				}
				last[tailLen-1] = '\n'
			}
			r.curLine = last
		}
		r.curLineOff = 0
		n := copy(p, r.curLine[r.curLineOff:])
		r.curLineOff += n
		return n, nil
	}
	if r.trailerOff < len(r.trailer) {
		n := copy(p, r.trailer[r.trailerOff:])
		r.trailerOff += n
		return n, nil
	}
	return 0, io.EOF
}

func TestSessionCipherInvariantsAndMalformedSecrets(t *testing.T) {
	store := installTestSecretStore(t)
	otherStore := newTestSecretStore(t)

	want := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.test-token"
	sealed, err := seal(store, want)
	if err != nil {
		t.Fatalf("seal failed: %v", err)
	}
	got, err := unseal(store, sealed)
	if err != nil || got != want {
		t.Fatalf("unseal got %q (err=%v), want %q", got, err, want)
	}

	if _, err := unseal(nil, sealed); err == nil {
		t.Fatal("expected nil store to fail unseal")
	}
	if _, err := seal(nil, want); err == nil {
		t.Fatal("expected nil store to fail seal")
	}
	if _, err := unseal(otherStore, sealed); err == nil {
		t.Fatal("expected wrong secret store to fail decryption")
	}
	if _, err := unseal(store, base64.StdEncoding.EncodeToString([]byte("v10short"))); err == nil {
		t.Fatal("expected truncated v10 ciphertext to fail")
	}
	if _, err := unseal(store, "scoped:v1:not-64-hex:"+sealed); err == nil {
		t.Fatal("expected malformed scoped:v1 prefix to fail")
	}

	// Verify via loadSession that plaintext:v1: and file-key-bound formats are rejected.
	machSealed, _ := seal(store, "mach-1")
	plainAppData := writeTestAppDataSecrets(t, map[string]any{
		"cursor-machine-id": machSealed,
	}, map[string]map[string]string{
		"acc-plain": {
			"cursor-access-token": "plaintext:v1:leaked-token",
		},
	}, "acc-plain")
	if _, err := loadSession(Config{AppDataDir: plainAppData}); err == nil {
		t.Fatal("expected loadSession to reject plaintext:v1: token")
	}

	boundCipher, err := seal(store, "\x00sand-local-exec-file-key:v1\x00foreign")
	if err != nil {
		t.Fatal(err)
	}
	boundAppData := writeTestAppDataSecrets(t, map[string]any{
		"cursor-machine-id": machSealed,
	}, map[string]map[string]string{
		"acc-bound": {
			"cursor-access-token": boundCipher,
		},
	}, "acc-bound")
	if _, err := loadSession(Config{AppDataDir: boundAppData}); err == nil {
		t.Fatal("expected loadSession to reject file-key-bound secret")
	}

	// Missing accounts, unknown version, or invalid active ID must fail without touching the OS credential store or falling back to top-level tokens.
	openCalled := false
	origOpen := openSecretStoreFn
	openSecretStoreFn = func(dir string) (platform.SecretStore, error) {
		openCalled = true
		return origOpen(dir)
	}
	t.Cleanup(func() { openSecretStoreFn = origOpen })

	for _, tc := range []struct {
		name string
		raw  string
	}{
		{name: "empty_object", raw: `{}`},
		{name: "unsupported_version_num", raw: fmt.Sprintf(`{"version":99,"cursor-access-token":%q}`, sealed)},
		{name: "unsupported_version_str", raw: fmt.Sprintf(`{"version":"1","cursor-access-token":%q}`, sealed)},
		{name: "unsupported_version_null", raw: fmt.Sprintf(`{"version":null,"cursor-access-token":%q}`, sealed)},
		{name: "null_active_ignores_top_level", raw: fmt.Sprintf(`{"version":1,"cursor-access-token":%q,"cursor-accounts":"{\"active\":null,\"accounts\":{\"acc-1\":{\"cursor-access-token\":\"unused\"}}}"}`, sealed)},
		{name: "missing_active_ignores_top_level", raw: fmt.Sprintf(`{"version":1,"cursor-access-token":%q,"cursor-accounts":"{\"active\":\"missing\",\"accounts\":{\"acc-1\":{\"cursor-access-token\":\"unused\"}}}"}`, sealed)},
		{name: "corrupt_accounts_not_string", raw: `{"version":1,"cursor-accounts":123}`},
		{name: "corrupt_accounts_bad_json", raw: `{"version":1,"cursor-accounts":"{bad"}`},
		{name: "corrupt_accounts_bad_active_type", raw: `{"version":1,"cursor-accounts":"{\"active\":123,\"accounts\":{}}"}`},
		{name: "corrupt_accounts_bad_map_type", raw: `{"version":1,"cursor-accounts":"{\"active\":\"a\",\"accounts\":[]}"}`},
	} {
		badDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(badDir, "sand-secrets.json"), []byte(tc.raw), 0o600)
		if _, err := loadSession(Config{AppDataDir: badDir}); err == nil {
			t.Fatalf("expected loadSession(%s) to fail", tc.name)
		}
	}
	if openCalled {
		t.Fatal("expected loadSession not to open secret store for rejected version or inactive account")
	}

	// Restore mock store to check version=1, no top-level teamId inheritance for multi-account, blank access token rejection, and legacy top-level fallback when cursor-accounts is absent.
	openSecretStoreFn = origOpen
	topTeamSealed, _ := seal(store, "stale-top-team")
	v1Dir := writeTestAppDataSecrets(t, map[string]any{
		"version":                 1,
		"cursor-machine-id":       machSealed,
		"cursor-selected-team-id": topTeamSealed,
	}, map[string]map[string]string{
		"acc-v1": {"cursor-access-token": sealed},
	}, "acc-v1")
	v1Sess, err := loadSession(Config{AppDataDir: v1Dir})
	if err != nil || v1Sess.AccessToken != want || v1Sess.TeamID != "" {
		t.Fatalf("expected version=1 personal account not to inherit top-level teamId, got sess=%+v err=%v", v1Sess, err)
	}

	blankSealed, _ := seal(store, "   ")
	blankDir := writeTestAppDataSecrets(t, nil, map[string]map[string]string{
		"acc-blank": {"cursor-access-token": blankSealed},
	}, "acc-blank")
	if _, err := loadSession(Config{AppDataDir: blankDir}); err == nil {
		t.Fatal("expected loadSession to reject whitespace-only decrypted access token")
	}

	legacyDir := writeTestAppDataSecrets(t, map[string]any{
		"version":             1,
		"cursor-access-token": sealed,
		"cursor-machine-id":   machSealed,
	}, nil, "")
	legacySess, err := loadSession(Config{AppDataDir: legacyDir})
	if err != nil || legacySess.AccountID != "" || legacySess.AccessToken != want {
		t.Fatalf("expected legacy top-level sand-secrets.json to load, got sess=%+v err=%v", legacySess, err)
	}
	if err := writeSessionTokens(context.Background(), legacySess, "legacy-new-access", "legacy-new-refresh"); err != nil {
		t.Fatalf("expected legacy writeSessionTokens to succeed: %v", err)
	}
	reloadedLegacy, err := loadSession(Config{AppDataDir: legacyDir})
	if err != nil || reloadedLegacy.AccessToken != "legacy-new-access" || reloadedLegacy.RefreshToken != "legacy-new-refresh" {
		t.Fatalf("expected reloaded legacy session to match written tokens, got sess=%+v err=%v", reloadedLegacy, err)
	}

	// Restore the real OS credential store and verify host platform behavior.
	openSecretStoreFn = platform.OpenSecretStore
	switch runtime.GOOS {
	case "windows":
		badKeyDir := writeTestAppDataSecrets(t, nil, map[string]map[string]string{
			"acc-bad": {"cursor-access-token": sealed},
		}, "acc-bad")
		_ = os.WriteFile(filepath.Join(badKeyDir, "Local State"), []byte(`{"os_crypt":{"encrypted_key":"`+base64.StdEncoding.EncodeToString([]byte("v10-non-dpapi"))+`"}}`), 0o600)
		if _, err := loadSession(Config{AppDataDir: badKeyDir}); err == nil {
			t.Fatal("expected loadSession to reject non-DPAPI Local State key")
		}
	case "linux":
		const scopeHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		linuxEncryptV10 := func(plain string) string {
			key, kErr := pbkdf2.Key(sha1.New, "peanuts", []byte("saltysalt"), 1, 16)
			if kErr != nil {
				t.Fatal(kErr)
			}
			block, bErr := aes.NewCipher(key)
			if bErr != nil {
				t.Fatal(bErr)
			}
			padLen := aes.BlockSize - (len(plain) % aes.BlockSize)
			padded := append([]byte(plain), bytes.Repeat([]byte{byte(padLen)}, padLen)...)
			ct := make([]byte, len(padded))
			cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(ct, padded)
			return base64.StdEncoding.EncodeToString(append([]byte("v10"), ct...))
		}
		linuxDir := writeTestAppDataSecrets(t, map[string]any{
			"cursor-machine-id": linuxEncryptV10("linux-mach"),
		}, map[string]map[string]string{
			"acc-linux": {
				"cursor-access-token":  "scoped:v1:" + scopeHex + ":" + linuxEncryptV10("linux-access-tok"),
				"cursor-refresh-token": linuxEncryptV10("linux-refresh-tok"),
			},
		}, "acc-linux")
		sess, lErr := loadSession(Config{AppDataDir: linuxDir})
		if lErr != nil || sess.AccessToken != "linux-access-tok" || sess.RefreshToken != "linux-refresh-tok" || sess.MachineID != "linux-mach" {
			t.Fatalf("expected real Linux v10 loadSession to succeed, got sess=%+v err=%v", sess, lErr)
		}
		if wErr := writeSessionTokens(context.Background(), sess, "linux-rotated-access", "linux-rotated-refresh"); wErr != nil {
			t.Fatalf("expected real Linux v10 writeSessionTokens to succeed: %v", wErr)
		}
		reloaded, rErr := loadSession(Config{AppDataDir: linuxDir})
		if rErr != nil || reloaded.AccessToken != "linux-rotated-access" || reloaded.RefreshToken != "linux-rotated-refresh" || reloaded.AccessScope != scopeHex {
			t.Fatalf("expected reloaded Linux v10 session to match written tokens, got sess=%+v err=%v", reloaded, rErr)
		}
	}
}

func TestSessionWritebackPreservesFieldsAndConcurrency(t *testing.T) {
	store := installTestSecretStore(t)
	const scopeHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	oldAccess, _ := seal(store, "old-access")
	oldRefresh, _ := seal(store, "old-refresh")
	machine, _ := seal(store, "machine-123")

	inner := map[string]any{
		"active":     "acc-1",
		"extraInner": 42,
		"accounts": map[string]any{
			"acc-1": map[string]any{
				"cursor-access-token":  "scoped:v1:" + scopeHex + ":" + oldAccess,
				"cursor-refresh-token": "scoped:v1:" + scopeHex + ":" + oldRefresh,
				"untouched-account":    "keep-me",
			},
		},
	}
	innerBytes, _ := json.Marshal(inner)
	outer := map[string]any{
		"cursor-accounts":   string(innerBytes),
		"cursor-machine-id": machine,
		"extraOuter":        map[string]any{"nested": true},
	}
	outerBytes, _ := json.Marshal(outer)

	dir := t.TempDir()
	secretsPath := filepath.Join(dir, "sand-secrets.json")
	if err := os.WriteFile(secretsPath, outerBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := Config{AppDataDir: dir, BackendURL: "https://api2.cursor.sh", Proxy: ProxyConfig{Mode: "direct"}}
	sess, err := loadSession(cfg)
	if err != nil {
		t.Fatalf("loadSession failed: %v", err)
	}
	if err := writeSessionTokens(context.Background(), sess, "new-access", "new-refresh"); err != nil {
		t.Fatalf("writeSessionTokens failed: %v", err)
	}

	if runtime.GOOS != "windows" {
		info, sErr := os.Stat(secretsPath)
		if sErr != nil {
			t.Fatal(sErr)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("expected 0600 file permissions on rewritten secrets, got %o", info.Mode().Perm())
		}
	}

	savedBytes, err := os.ReadFile(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(savedBytes), "scoped:v1:"+scopeHex+":") {
		t.Fatalf("expected scoped:v1 prefix preserved on disk, got %s", string(savedBytes))
	}
	var savedOuter map[string]any
	if err := json.Unmarshal(savedBytes, &savedOuter); err != nil {
		t.Fatal(err)
	}
	if savedOuter["extraOuter"] == nil {
		t.Fatal("extraOuter was dropped")
	}
	var savedInner map[string]any
	if err := json.Unmarshal([]byte(savedOuter["cursor-accounts"].(string)), &savedInner); err != nil {
		t.Fatal(err)
	}
	if savedInner["extraInner"].(float64) != 42 {
		t.Fatalf("extraInner changed: %v", savedInner["extraInner"])
	}
	acc1 := savedInner["accounts"].(map[string]any)["acc-1"].(map[string]any)
	if acc1["untouched-account"] != "keep-me" {
		t.Fatalf("untouched-account lost: %v", acc1)
	}
	gotAccess, err := unseal(store, acc1["cursor-access-token"].(string))
	if err != nil || gotAccess != "new-access" {
		t.Fatalf("unexpected access token: %q, err=%v", gotAccess, err)
	}

	// 8 concurrent writebacks verifying atomic replacement without temp-file collisions.
	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sCopy, lErr := loadSession(cfg)
			if lErr != nil {
				errCh <- lErr
				return
			}
			tok := makeTestJWT(time.Now().Add(time.Hour).Unix(), fmt.Sprintf("u%d@example.com", idx))
			if wErr := writeSessionTokens(context.Background(), sCopy, tok, fmt.Sprintf("ref-%d", idx)); wErr != nil {
				errCh <- wErr
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for cErr := range errCh {
		t.Fatalf("concurrent writeSessionTokens failed: %v", cErr)
	}

	// When the desktop app switches active accounts, writeback updates only the original account (acc-1) and leaves the new active account (acc-2) intact.
	acc2Access, _ := seal(store, "acc2-access-untouched")
	acc2Refresh, _ := seal(store, "acc2-refresh-untouched")
	sessAcc1, err := loadSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	{
		curBytes, rErr := os.ReadFile(secretsPath)
		if rErr != nil {
			t.Fatal(rErr)
		}
		var curOuter map[string]any
		_ = json.Unmarshal(curBytes, &curOuter)
		var curInner map[string]any
		_ = json.Unmarshal([]byte(curOuter["cursor-accounts"].(string)), &curInner)
		curInner["active"] = "acc-2"
		curAccounts := curInner["accounts"].(map[string]any)
		curAccounts["acc-2"] = map[string]any{
			"cursor-access-token":  acc2Access,
			"cursor-refresh-token": acc2Refresh,
		}
		ib, _ := json.Marshal(curInner)
		curOuter["cursor-accounts"] = string(ib)
		ob, _ := json.Marshal(curOuter)
		if wErr := os.WriteFile(secretsPath, ob, 0o600); wErr != nil {
			t.Fatal(wErr)
		}
	}
	if err := writeSessionTokens(context.Background(), sessAcc1, "acc1-after-switch", "acc1-ref-after-switch"); err != nil {
		t.Fatalf("writeSessionTokens for acc-1 after active switch failed: %v", err)
	}
	afterSwitchBytes, err := os.ReadFile(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	var afterSwitchOuter map[string]any
	_ = json.Unmarshal(afterSwitchBytes, &afterSwitchOuter)
	var afterSwitchInner map[string]any
	_ = json.Unmarshal([]byte(afterSwitchOuter["cursor-accounts"].(string)), &afterSwitchInner)
	if afterSwitchInner["active"] != "acc-2" {
		t.Fatalf("expected active account to remain acc-2, got %v", afterSwitchInner["active"])
	}
	afterAccounts := afterSwitchInner["accounts"].(map[string]any)
	gotAcc1After, err := unseal(store, afterAccounts["acc-1"].(map[string]any)["cursor-access-token"].(string))
	if err != nil || gotAcc1After != "acc1-after-switch" {
		t.Fatalf("expected acc-1 token updated, got %q err=%v", gotAcc1After, err)
	}
	gotAcc2After, err := unseal(store, afterAccounts["acc-2"].(map[string]any)["cursor-access-token"].(string))
	if err != nil || gotAcc2After != "acc2-access-untouched" {
		t.Fatalf("expected acc-2 token untouched, got %q err=%v", gotAcc2After, err)
	}

	// Writeback must fail without modifying or recreating the file if the account was removed, version became unsupported, file is corrupt/deleted, or a legacy session sees migrated multi-account data.
	guardCases := []struct {
		name      string
		accountID string
		setup     func(path string)
	}{
		{
			name:      "account_removed",
			accountID: "acc-1",
			setup: func(path string) {
				innerRemoved, _ := json.Marshal(map[string]any{
					"active": "acc-2",
					"accounts": map[string]any{
						"acc-2": map[string]any{"cursor-access-token": acc2Access},
					},
				})
				raw, _ := json.Marshal(map[string]any{"version": 1, "cursor-accounts": string(innerRemoved)})
				_ = os.WriteFile(path, raw, 0o600)
			},
		},
		{
			name:      "legacy_migrated_to_accounts",
			accountID: "",
			setup: func(path string) {
				innerMigrated, _ := json.Marshal(map[string]any{
					"active": "acc-2",
					"accounts": map[string]any{
						"acc-2": map[string]any{"cursor-access-token": acc2Access},
					},
				})
				raw, _ := json.Marshal(map[string]any{"version": 1, "cursor-accounts": string(innerMigrated)})
				_ = os.WriteFile(path, raw, 0o600)
			},
		},
		{
			name:      "unsupported_version",
			accountID: "acc-1",
			setup: func(path string) {
				_ = os.WriteFile(path, []byte(`{"version":2,"future":"keep"}`), 0o600)
			},
		},
		{
			name:      "corrupt_json",
			accountID: "acc-1",
			setup: func(path string) {
				_ = os.WriteFile(path, []byte(`{not-json`), 0o600)
			},
		},
		{
			name:      "deleted_file",
			accountID: "acc-1",
			setup: func(path string) {
				_ = os.Remove(path)
			},
		},
	}
	for _, gc := range guardCases {
		guardDir := t.TempDir()
		guardPath := filepath.Join(guardDir, "sand-secrets.json")
		gc.setup(guardPath)
		beforeBytes, beforeErr := os.ReadFile(guardPath)
		guardSess := &Session{SecretsPath: guardPath, AccountID: gc.accountID, Secrets: store}
		if wErr := writeSessionTokens(context.Background(), guardSess, "should-not-write", "ref"); wErr == nil {
			t.Fatalf("expected writeSessionTokens(%s) to fail", gc.name)
		}
		afterBytes, afterErr := os.ReadFile(guardPath)
		if (beforeErr == nil) != (afterErr == nil) || !bytes.Equal(beforeBytes, afterBytes) {
			t.Fatalf("writeSessionTokens(%s) altered disk state: beforeErr=%v afterErr=%v", gc.name, beforeErr, afterErr)
		}
	}

	// When atomic rename is blocked, cancellation stops backoff immediately and normal calls retry with exponential backoff before failing, leaving no temp files and preserving the original file.
	beforeLockBytes, err := os.ReadFile(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	var renameAttempts atomic.Int32
	origRename := renameSecretsFileFn
	renameSecretsFileFn = func(_, _ string) error {
		renameAttempts.Add(1)
		return errors.New("file locked")
	}
	t.Cleanup(func() { renameSecretsFileFn = origRename })

	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if err := writeSessionTokens(canceledCtx, sessAcc1, "canceled-tok", "canceled-ref"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled when rename fails and ctx is canceled, got %v", err)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "sand-secrets.*.tmp")); len(matches) != 0 {
		t.Fatalf("expected no temp file leaked on canceled rename, got %v", matches)
	}

	renameAttempts.Store(0)
	if err := writeSessionTokens(context.Background(), sessAcc1, "exhausted-tok", "exhausted-ref"); err == nil {
		t.Fatal("expected writeSessionTokens to fail after exhausting rename retries")
	}
	if gotAttempts := int(renameAttempts.Load()); gotAttempts < 2 {
		t.Fatalf("expected multiple rename attempts on failure, got %d", gotAttempts)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "sand-secrets.*.tmp")); len(matches) != 0 {
		t.Fatalf("expected no temp file leaked after exhausting rename retries, got %v", matches)
	}
	afterLockBytes, err := os.ReadFile(secretsPath)
	if err != nil || !bytes.Equal(beforeLockBytes, afterLockBytes) {
		t.Fatalf("expected sand-secrets.json untouched after failed rename, err=%v", err)
	}

	// If the file upgrades to an unsupported version while rename is retrying, re-reading on retry must abort instead of overwriting the newer format with a stale snapshot.
	retryVerDir := t.TempDir()
	retryVerPath := filepath.Join(retryVerDir, "sand-secrets.json")
	if err := os.WriteFile(retryVerPath, beforeLockBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	retryVerSess := &Session{SecretsPath: retryVerPath, AccountID: "acc-1", Secrets: store}
	retryCalls := 0
	renameSecretsFileFn = func(oldPath, newPath string) error {
		retryCalls++
		if retryCalls == 1 {
			_ = os.WriteFile(newPath, []byte(`{"version":2,"future":"keep"}`), 0o600)
			return errors.New("transient lock")
		}
		return os.Rename(oldPath, newPath)
	}
	if err := writeSessionTokens(context.Background(), retryVerSess, "stale-retry", "ref"); err == nil {
		t.Fatal("expected writeSessionTokens to abort on retry after disk upgraded to version 2")
	}
	gotRetryVer, err := os.ReadFile(retryVerPath)
	if err != nil || string(gotRetryVer) != `{"version":2,"future":"keep"}` {
		t.Fatalf("expected version 2 file preserved after retry abort, got %q err=%v", string(gotRetryVer), err)
	}
	renameSecretsFileFn = origRename
}

func TestSessionRotationRescueDPoPAndMidWait401(t *testing.T) {
	store := installTestSecretStore(t)
	expiredJWT := makeTestJWT(time.Now().Add(-10*time.Minute).Unix(), "personal@example.com")
	freshJWT := makeTestJWT(time.Now().Add(2*time.Hour).Unix(), "personal@example.com")
	oldAccess, _ := seal(store, expiredJWT)
	oldRefresh, _ := seal(store, "ref-old")
	machine, _ := seal(store, "machine-personal")

	// 1. Reload local credentials: update in place for the same account; reject or clear fields on account switch, downgrade to legacy tokens, team switch, or removed refresh token; never send Authorization to /oauth/token.
	switchedJWT := makeTestJWT(time.Now().Add(2*time.Hour).Unix(), "other@example.com")
	switchedAccess, _ := seal(store, switchedJWT)
	switchedProfile, _ := seal(store, `{"email":"other@example.com"}`)
	aliceProfile, _ := seal(store, `{"email":"alice@example.com"}`)
	staleTeamSealed, _ := seal(store, "team-stale")

	var (
		sawTeamHeader          atomic.Bool
		sawAuthOnOAuth         atomic.Bool
		sawTeamOnOAuth         atomic.Bool
		activeRescueSecrets    string
		activeRescueDiskUpdate func(path string)
	)
	rescueSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, exists := r.Header["X-Cursor-Team-Id"]; exists {
			if r.URL.Path == "/oauth/token" {
				sawTeamOnOAuth.Store(true)
			} else {
				sawTeamHeader.Store(true)
			}
		}
		if r.URL.Path == "/oauth/token" {
			if r.Header.Get("Authorization") != "" {
				sawAuthOnOAuth.Store(true)
			}
			if activeRescueDiskUpdate != nil {
				activeRescueDiskUpdate(activeRescueSecrets)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"shouldLogout":true}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer rescueSrv.Close()

	for _, tc := range []struct {
		name           string
		setup          func() string
		onOAuth        func(path string)
		wantCode       int
		wantErr        bool
		mustContain    string
		mustNotContain string
	}{
		{
			name: "personal_rotation_rescue",
			setup: func() string {
				return writeTestAppDataSecrets(t, map[string]any{"cursor-machine-id": machine}, map[string]map[string]string{
					"acc-personal": {"cursor-access-token": oldAccess, "cursor-refresh-token": oldRefresh},
				}, "acc-personal")
			},
			onOAuth: func(path string) {
				newAccess, _ := seal(store, freshJWT)
				newRefresh, _ := seal(store, "ref-new")
				inner, _ := json.Marshal(map[string]any{
					"active": "acc-personal",
					"accounts": map[string]any{
						"acc-personal": map[string]any{"cursor-access-token": newAccess, "cursor-refresh-token": newRefresh},
					},
				})
				outer, _ := json.Marshal(map[string]any{"version": 1, "cursor-machine-id": machine, "cursor-accounts": string(inner)})
				_ = os.WriteFile(path, outer, 0o600)
			},
			wantCode:    0,
			mustContain: `"expiresAt": "`,
		},
		{
			name: "account_switch_refused",
			setup: func() string {
				return writeTestAppDataSecrets(t, map[string]any{"cursor-machine-id": machine}, map[string]map[string]string{
					"acc-a": {"cursor-access-token": oldAccess, "cursor-refresh-token": oldRefresh},
				}, "acc-a")
			},
			onOAuth: func(path string) {
				inner, _ := json.Marshal(map[string]any{
					"active": "acc-b",
					"accounts": map[string]any{
						"acc-a": map[string]any{"cursor-access-token": oldAccess, "cursor-refresh-token": oldRefresh},
						"acc-b": map[string]any{"cursor-access-token": switchedAccess, "cursor-account-profile": switchedProfile},
					},
				})
				outer, _ := json.Marshal(map[string]any{"version": 1, "cursor-machine-id": machine, "cursor-accounts": string(inner)})
				_ = os.WriteFile(path, outer, 0o600)
			},
			wantCode:       1,
			wantErr:        true,
			mustNotContain: "other@example.com",
		},
		{
			name: "legacy_to_multiaccount_refused",
			setup: func() string {
				return writeTestAppDataSecrets(t, map[string]any{
					"version": 1, "cursor-machine-id": machine,
					"cursor-access-token": oldAccess, "cursor-refresh-token": oldRefresh, "cursor-account-profile": aliceProfile,
				}, nil, "")
			},
			onOAuth: func(path string) {
				inner, _ := json.Marshal(map[string]any{
					"active": "acc-b",
					"accounts": map[string]any{
						"acc-b": map[string]any{"cursor-access-token": switchedAccess, "cursor-account-profile": switchedProfile},
					},
				})
				outer, _ := json.Marshal(map[string]any{"version": 1, "cursor-machine-id": machine, "cursor-accounts": string(inner)})
				_ = os.WriteFile(path, outer, 0o600)
			},
			wantCode:       1,
			wantErr:        true,
			mustNotContain: "other@example.com",
		},
		{
			name: "legacy_email_swap_refused",
			setup: func() string {
				return writeTestAppDataSecrets(t, map[string]any{
					"version": 1, "cursor-machine-id": machine,
					"cursor-access-token": oldAccess, "cursor-refresh-token": oldRefresh, "cursor-account-profile": aliceProfile,
				}, nil, "")
			},
			onOAuth: func(path string) {
				outer, _ := json.Marshal(map[string]any{
					"version": 1, "cursor-machine-id": machine,
					"cursor-access-token": switchedAccess, "cursor-account-profile": switchedProfile,
				})
				_ = os.WriteFile(path, outer, 0o600)
			},
			wantCode:       1,
			wantErr:        true,
			mustNotContain: "other@example.com",
		},
		{
			name: "same_account_clears_removed_team",
			setup: func() string {
				return writeTestAppDataSecrets(t, map[string]any{"cursor-machine-id": machine}, map[string]map[string]string{
					"acc-clear-team": {"cursor-access-token": oldAccess, "cursor-refresh-token": oldRefresh, "cursor-selected-team-id": staleTeamSealed},
				}, "acc-clear-team")
			},
			onOAuth: func(path string) {
				newAcc, _ := seal(store, freshJWT)
				inner, _ := json.Marshal(map[string]any{
					"active":   "acc-clear-team",
					"accounts": map[string]any{"acc-clear-team": map[string]any{"cursor-access-token": newAcc, "cursor-refresh-token": oldRefresh}},
				})
				outer, _ := json.Marshal(map[string]any{"version": 1, "cursor-machine-id": machine, "cursor-accounts": string(inner)})
				_ = os.WriteFile(path, outer, 0o600)
			},
			wantCode:    0,
			mustContain: `"teamId": ""`,
		},
	} {
		dir := tc.setup()
		activeRescueSecrets = filepath.Join(dir, "sand-secrets.json")
		activeRescueDiskUpdate = tc.onOAuth
		cfgPath := filepath.Join(t.TempDir(), tc.name+".toml")
		_ = os.WriteFile(cfgPath, []byte(fmt.Sprintf("app_data_dir = %q\nbackend_url = %q\n\n[proxy]\nmode = \"direct\"\n", dir, rescueSrv.URL)), 0o600)
		code, out, _, err := runCLICaptured(t, context.Background(), []string{"--config", cfgPath, "whoami", "--json"})
		if (err != nil) != tc.wantErr || code != tc.wantCode {
			t.Fatalf("%s: got code=%d err=%v (want code=%d err=%v) out=%s", tc.name, code, err, tc.wantCode, tc.wantErr, out)
		}
		if tc.mustContain != "" && !strings.Contains(out, tc.mustContain) {
			t.Fatalf("%s: expected %q in out:\n%s", tc.name, tc.mustContain, out)
		}
		if tc.mustNotContain != "" && strings.Contains(out, tc.mustNotContain) {
			t.Fatalf("%s: leaked %q in out:\n%s", tc.name, tc.mustNotContain, out)
		}
	}
	if sawTeamHeader.Load() || sawAuthOnOAuth.Load() || sawTeamOnOAuth.Load() {
		t.Fatalf("unexpected auth/team headers: whoamiTeam=%v oauthAuth=%v oauthTeam=%v", sawTeamHeader.Load(), sawAuthOnOAuth.Load(), sawTeamOnOAuth.Load())
	}

	// 1b. Clearing cursor-refresh-token on disk clears the in-memory RefreshToken on reload instead of reusing the stale token.
	clearRefAppData := writeTestAppDataSecrets(t, map[string]any{"cursor-machine-id": machine}, map[string]map[string]string{
		"acc-clear-ref": {"cursor-access-token": oldAccess, "cursor-refresh-token": oldRefresh},
	}, "acc-clear-ref")
	clearRefSess, err := loadSession(Config{AppDataDir: clearRefAppData})
	if err != nil {
		t.Fatal(err)
	}
	freshNoRefAccess, _ := seal(store, freshJWT)
	writeTestAppDataSecretsToPath(t, filepath.Join(clearRefAppData, "sand-secrets.json"), map[string]any{"version": 1, "cursor-machine-id": machine}, map[string]map[string]string{
		"acc-clear-ref": {"cursor-access-token": freshNoRefAccess},
	}, "acc-clear-ref")
	if !tryReloadFreshSessionFromDisk(Config{}, clearRefSess, true) || clearRefSess.RefreshToken != "" || clearRefSess.RefreshScope != "" {
		t.Fatalf("expected disk reload without refresh token to clear stale RefreshToken, got %+v", clearRefSess)
	}

	// 2. Reject plaintext refresh for expired dpop:v1: tokens without modifying the file on disk.
	dpopSealed, _ := seal(store, "dpop:v1:protected")
	dpopAppData := writeTestAppDataSecrets(t, map[string]any{
		"cursor-machine-id": machine,
	}, map[string]map[string]string{
		"acc-dpop": {
			"cursor-access-token":  oldAccess,
			"cursor-refresh-token": dpopSealed,
		},
	}, "acc-dpop")
	dpopSecretsPath := filepath.Join(dpopAppData, "sand-secrets.json")
	beforeDPoPBytes, _ := os.ReadFile(dpopSecretsPath)
	dpopCfgPath := filepath.Join(t.TempDir(), "dpop.toml")
	_ = os.WriteFile(dpopCfgPath, []byte(fmt.Sprintf("app_data_dir = %q\nbackend_url = %q\n\n[proxy]\nmode = \"direct\"\n", dpopAppData, rescueSrv.URL)), 0o600)

	if code, _, _, err := runCLICaptured(t, context.Background(), []string{"--config", dpopCfgPath, "whoami"}); err == nil || code != 1 || !strings.Contains(err.Error(), "DPoP") {
		t.Fatalf("expected DPoP refusal with exit 1, got code=%d err=%v", code, err)
	}
	afterDPoPBytes, _ := os.ReadFile(dpopSecretsPath)
	if !bytes.Equal(beforeDPoPBytes, afterDPoPBytes) {
		t.Fatal("dpop:v1: check must not overwrite sand-secrets.json on disk")
	}

	// 2b. When a non-expired AccessToken gets 401, /oauth/token returns shouldLogout, and disk has no newer token, do not retry with the same invalid token.
	unexpiredRevokedJWT := makeTestJWT(time.Now().Add(time.Hour).Unix(), "mid@example.com")
	revokedAccess, _ := seal(store, unexpiredRevokedJWT)
	var shouldLogoutRPCCalls atomic.Int32
	shouldLogoutSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/oauth/token" {
			_, _ = w.Write([]byte(`{"shouldLogout":true}`))
			return
		}
		shouldLogoutRPCCalls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"unauthenticated","message":"revoked"}`))
	}))
	defer shouldLogoutSrv.Close()
	shouldLogoutAppData := writeTestAppDataSecrets(t, map[string]any{
		"cursor-machine-id": machine,
	}, map[string]map[string]string{
		"acc-logout": {
			"cursor-access-token":  revokedAccess,
			"cursor-refresh-token": oldRefresh,
		},
	}, "acc-logout")
	shouldLogoutCfgPath := filepath.Join(t.TempDir(), "should-logout.toml")
	_ = os.WriteFile(shouldLogoutCfgPath, []byte(fmt.Sprintf("app_data_dir = %q\nbackend_url = %q\n\n[proxy]\nmode = \"direct\"\n", shouldLogoutAppData, shouldLogoutSrv.URL)), 0o600)
	if code, _, _, err := runCLICaptured(t, context.Background(), []string{"--config", shouldLogoutCfgPath, "call", "--backend", "GetGrokBotRuntimeCapabilities"}); err == nil || code != 1 || !isAuthError(err) {
		t.Fatalf("expected 401 + shouldLogout without disk update to fail with authError, got code=%d err=%v", code, err)
	}
	if shouldLogoutRPCCalls.Load() != 1 {
		t.Fatalf("expected 1 backend RPC call without retrying rejected token, got %d", shouldLogoutRPCCalls.Load())
	}

	// 3. Refresh once on mid-wait HTTP 401 and resume WatchGrokBotTranscripts (verified via the wait command).
	var oauthCalls atomic.Int32
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			oauthCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  freshJWT,
				"refresh_token": "refresh-rotated",
			})
			return
		}
		if r.URL.Path == "/"+connectService+"/EnsureSandBox" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"runState":2}`))
			return
		}
		if r.URL.Path == "/"+connectService+"/ListGrokBotAgents" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"agents":[{"id":"s-auth","agentId":"bot-auth","name":"AuthBot","kind":"AGENT","harness":"temporal"}]}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+freshJWT {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"unauthenticated","message":"expired"}`))
			return
		}
		switch r.URL.Path {
		case "/" + connectService + "/ListGrokBotAgentStatuses":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"statuses":[{"agentId":"bot-auth","isRunning":false}]}`))
		case "/" + connectService + "/ListGrokBotTranscriptEntries":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"generation":1,"entries":[{"seq":"1","entryId":"u1","body":%q},{"seq":"2","entryId":"s1","body":%q}]}`,
				b64JSON(t, map[string]any{"id": "u1", "kind": "message", "clientNonce": "n-auth", "content": "hi"}),
				b64JSON(t, map[string]any{"id": "s1", "kind": "send-message", "message": map[string]any{"type": "text", "content": "AUTH_RECOVERED"}}),
			)
		case "/" + connectService + "/WatchGrokBotTranscripts":
			w.Header().Set("Content-Type", "application/connect+json")
			flusher := w.(http.Flusher)
			writeConnectFrame(t, w, flusher, map[string]any{"connected": map[string]any{"streamId": "a1"}}, false)
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer authSrv.Close()

	midAppData := writeTestAppDataSecrets(t, map[string]any{
		"cursor-machine-id": machine,
	}, map[string]map[string]string{
		"acc-mid": {
			"cursor-access-token":  revokedAccess,
			"cursor-refresh-token": oldRefresh,
		},
	}, "acc-mid")
	midCfgPath := filepath.Join(t.TempDir(), "mid.toml")
	_ = os.WriteFile(midCfgPath, []byte(fmt.Sprintf("app_data_dir = %q\nbackend_url = %q\n\n[proxy]\nmode = \"direct\"\n", midAppData, authSrv.URL)), 0o600)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, midOut, _, wErr := runCLICaptured(t, ctx, []string{"--config", midCfgPath, "wait", "--agent", "AuthBot", "--nonce", "n-auth", "--timeout", "5", "--json"})
	var midJSON map[string]any
	if wErr == nil {
		_ = json.Unmarshal([]byte(midOut), &midJSON)
	}
	if wErr != nil || code != 0 || strVal(midJSON["state"]) != "done" || oauthCalls.Load() != 1 || !strings.Contains(midOut, "AUTH_RECOVERED") {
		t.Fatalf("expected 401 auto-refresh once and done via CLI wait, got code=%d err=%v oauth=%d out=%s", code, wErr, oauthCalls.Load(), midOut)
	}

	// 4. Concurrent backend requests hitting 401 serialize into a single reload/refresh (including TeamID/MachineID) with no data race.
	teamInitSealed, _ := seal(store, "team-before")
	teamRotSealed, _ := seal(store, "team-after")
	machRotSealed, _ := seal(store, "mach-after")
	concAppData := writeTestAppDataSecrets(t, map[string]any{
		"cursor-machine-id": machine,
	}, map[string]map[string]string{
		"acc-conc": {
			"cursor-access-token":     revokedAccess,
			"cursor-refresh-token":    oldRefresh,
			"cursor-selected-team-id": teamInitSealed,
		},
	}, "acc-conc")
	var concOAuthCalls atomic.Int32
	concSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			concOAuthCalls.Add(1)
			newAcc, _ := seal(store, freshJWT)
			newRef, _ := seal(store, "ref-conc-rot")
			secretsFile := filepath.Join(concAppData, "sand-secrets.json")
			raw, _ := os.ReadFile(secretsFile)
			var outer map[string]any
			_ = json.Unmarshal(raw, &outer)
			var inner map[string]any
			_ = json.Unmarshal([]byte(outer["cursor-accounts"].(string)), &inner)
			acc := inner["accounts"].(map[string]any)["acc-conc"].(map[string]any)
			acc["cursor-access-token"] = newAcc
			acc["cursor-refresh-token"] = newRef
			acc["cursor-selected-team-id"] = teamRotSealed
			ib, _ := json.Marshal(inner)
			outer["cursor-accounts"] = string(ib)
			outer["cursor-machine-id"] = machRotSealed
			ob, _ := json.Marshal(outer)
			_ = os.WriteFile(secretsFile, ob, 0o600)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"shouldLogout":true}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+freshJWT || r.Header.Get("x-cursor-team-id") != "team-after" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"unauthenticated","message":"rotated"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"agents":[]}`))
	}))
	defer concSrv.Close()

	concCfg := Config{AppDataDir: concAppData, BackendURL: concSrv.URL, Proxy: ProxyConfig{Mode: "direct"}}
	concSess, err := loadSession(concCfg)
	if err != nil {
		t.Fatal(err)
	}
	concClient := newHTTPClient(concCfg.Proxy, PlaneBackend)
	const concWorkers = 8
	var concWG sync.WaitGroup
	concErrs := make([]error, concWorkers)
	concWG.Add(concWorkers)
	for i := range concWorkers {
		go func(idx int) {
			defer concWG.Done()
			_, concErrs[idx] = backendCall(context.Background(), concCfg, concClient, concSess, "ListGrokBotAgents", map[string]any{})
		}(i)
	}
	concWG.Wait()
	for i, cErr := range concErrs {
		if cErr != nil {
			t.Fatalf("concurrent backendCall worker %d failed after 401 reload: %v", i, cErr)
		}
	}
	if concOAuthCalls.Load() != 1 {
		t.Fatalf("expected single serialized refresh on concurrent 401, got %d", concOAuthCalls.Load())
	}
	if _, _, gotMachine := concSess.authSnapshot(); gotMachine != "mach-after" {
		t.Fatalf("expected MachineID updated to mach-after, got %q", gotMachine)
	}

	// 5. A large --timeout must not expand the refresh lead window and trigger startup refreshes on valid tokens (DPoP or standard).
	var (
		longTimeoutOAuthCalls atomic.Int32
		longTimeoutAgentCalls atomic.Int32
	)
	longTimeoutSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth/token":
			longTimeoutOAuthCalls.Add(1)
			_, _ = w.Write([]byte(`{"access_token":"unexpected","refresh_token":"unexpected"}`))
		case "/" + connectService + "/ListGrokBotAgents":
			longTimeoutAgentCalls.Add(1)
			_, _ = w.Write([]byte(`{"agents":[]}`))
		case "/" + connectService + "/EnsureSandBox":
			_, _ = w.Write([]byte(`{"runState":2}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer longTimeoutSrv.Close()

	jwt45, _ := seal(store, makeTestJWT(time.Now().Add(45*time.Minute).Unix(), "cli@example.com"))
	jwt59, _ := seal(store, makeTestJWT(time.Now().Add(59*time.Minute).Unix(), "cli@example.com"))
	ordRefSealed, _ := seal(store, "ref-ordinary-long-timeout")
	for _, tc := range []struct {
		name      string
		accessSec string
		refSec    string
	}{
		{name: "dpop_45m", accessSec: jwt45, refSec: dpopSealed},
		{name: "ordinary_59m", accessSec: jwt59, refSec: ordRefSealed},
	} {
		dir := writeTestAppDataSecrets(t, map[string]any{"cursor-machine-id": machine}, map[string]map[string]string{
			"acc-long": {
				"cursor-access-token":  tc.accessSec,
				"cursor-refresh-token": tc.refSec,
			},
		}, "acc-long")
		cfgPath := filepath.Join(t.TempDir(), tc.name+".toml")
		_ = os.WriteFile(cfgPath, []byte(fmt.Sprintf("app_data_dir = %q\nbackend_url = %q\n\n[proxy]\nmode = \"direct\"\n", dir, longTimeoutSrv.URL)), 0o600)
		// Return an empty list so the command exits immediately after ListGrokBotAgents; only checking that startup skips refresh.
		runCtx, runCancel := context.WithTimeout(context.Background(), 5*time.Second)
		code, _, _, err := runCLICaptured(t, runCtx, []string{"--config", cfgPath, "wait", "--agent", "Alpha", "--timeout", "3600"})
		runCancel()
		if err == nil || code != 1 || strings.Contains(err.Error(), "DPoP") {
			t.Fatalf("expected empty-agent wait to fail with code=1 without DPoP refresh (%s), got code=%d err=%v", tc.name, code, err)
		}
	}
	if longTimeoutOAuthCalls.Load() != 0 || longTimeoutAgentCalls.Load() != 2 {
		t.Fatalf("expected 0 /oauth/token calls and 2 ListGrokBotAgents calls on healthy JWT with --timeout 3600, got oauth=%d list=%d",
			longTimeoutOAuthCalls.Load(), longTimeoutAgentCalls.Load())
	}
}

func TestCredentialIsolationBoxHealthAndPresignedHeaders(t *testing.T) {
	const (
		gwSecretTok   = "gw-secret-token-xyz"
		netSecretTok  = "net-secret-token-xyz"
		portSecretTok = "port-secret-token-xyz"
	)

	var (
		healthy           atomic.Bool
		lastBackendClient atomic.Value
		healthAuthHdr     string
		healthGwHdr       string
		gatewayAPIAuthHdr string
		presignedBlobAuth string
		presignedPutAuth  string
	)
	healthy.Store(true)

	var srv *httptest.Server
	var env *testCLIEnv
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/"+connectService+"/") {
			lastBackendClient.Store(r.Header.Get("x-cursor-client-version"))
		}
		switch r.URL.Path {
		case "/" + connectService + "/EnsureSandBox":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"gatewayUrl":       srv.URL,
				"gatewayToken":     gwSecretTok,
				"networkToken":     netSecretTok,
				"gatewayPortToken": portSecretTok,
				"runState":         1,
				"cluster":          "us-east-1",
				"podId":            "pod-42",
			})
		case "/health":
			healthAuthHdr = r.Header.Get("Authorization")
			healthGwHdr = r.Header.Get("x-sand-gateway-token")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": healthy.Load()})
		case "/api/readAttachmentText":
			gatewayAPIAuthHdr = r.Header.Get("Authorization")
			if r.Header.Get("x-anyrun-network-token") != netSecretTok || r.Header.Get("x-anyrun-port-token") != portSecretTok {
				t.Errorf("missing gateway network/port tokens: %+v", r.Header)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"text":"ok"}`))
		case "/" + connectService + "/ListGrokBotAgents":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"agents":[{"id":"s1","agentId":"bot-1","name":"Alpha","kind":"AGENT","harness":"temporal"}]}`))
		case "/" + connectService + "/ListGrokBotAgentStatuses":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"statuses":[]}`))
		case "/" + connectService + "/ListGrokBotTranscriptEntries":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"generation":1,"entries":[{"seq":"1","entryId":"e1","entryKind":"send-message","blobHash":"h1"}]}`))
		case "/" + connectService + "/PresignSandBoxStoreReads":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"instructions":[{"relPath":"blobs/h1","url":"%s/s3-blob/h1"}]}`, srv.URL)
		case "/s3-blob/h1":
			presignedBlobAuth = r.Header.Get("Authorization")
			if r.Header.Get("x-cursor-checksum") != "" {
				t.Errorf("presigned blob GET leaked backend header: %+v", r.Header)
			}
			_, _ = w.Write([]byte(`{"id":"e1","kind":"send-message","message":{"type":"text","content":"blob-msg"}}`))
		case "/" + connectService + "/BeginGrokBotAttachmentUpload":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mode":        "GROK_BOT_ATTACHMENT_UPLOAD_MODE_SINGLE_PUT",
				"uploadToken": "tok-iso",
				"put":         map[string]any{"url": srv.URL + "/s3-put/tok-iso"},
			})
		case "/s3-put/tok-iso":
			presignedPutAuth = r.Header.Get("Authorization")
			if r.Header.Get("x-cursor-checksum") != "" {
				t.Errorf("presigned PUT leaked backend header: %+v", r.Header)
			}
			w.WriteHeader(http.StatusOK)
		case "/" + connectService + "/CompleteGrokBotAttachmentUpload":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"alias":"/store/tok-iso","fileName":"note.txt"}`))
		case "/" + connectService + "/SendGrokBotUserMessage":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"delivery":"ACCEPTED_TEMPORAL","dispatched":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	env = newTestCLIEnv(t, srv.URL)

	// 1. whoami does not leak any tokens.
	code, whoOut, whoStderr, err := env.run(context.Background(), "whoami", "--json")
	if err != nil || code != 0 || !strings.Contains(whoOut, "cli@example.com") {
		t.Fatalf("whoami --json failed: code=%d err=%v out=%s", code, err, whoOut)
	}
	if strings.Contains(whoOut+whoStderr, env.AccessToken) || strings.Contains(whoOut+whoStderr, env.RefreshToken) {
		t.Fatal("whoami leaked access or refresh token")
	}
	if code, txtWho, _, err := env.run(context.Background(), "whoami"); err != nil || code != 0 || !strings.Contains(txtWho, "team-1") {
		t.Fatalf("whoami text failed: code=%d err=%v out=%s", code, err, txtWho)
	}

	// 2. box prints redacted host info and never outputs raw GatewayToken or NetworkToken.
	code, boxJSON, _, err := env.runJSON(context.Background(), "box")
	if err != nil || code != 0 {
		t.Fatalf("box --json failed: code=%d err=%v", code, err)
	}
	if !boolVal(boxJSON["hasGatewayToken"]) || !boolVal(boxJSON["hasNetworkToken"]) || strVal(boxJSON["cluster"]) != "us-east-1" {
		t.Fatalf("unexpected box --json output: %+v", boxJSON)
	}
	code, boxText, _, err := env.run(context.Background(), "box")
	if err != nil || code != 0 {
		t.Fatalf("box text failed: code=%d err=%v", code, err)
	}
	rawBoxJSON, _ := json.Marshal(boxJSON)
	for _, tok := range []string{gwSecretTok, netSecretTok, portSecretTok, env.AccessToken} {
		if strings.Contains(string(rawBoxJSON), tok) || strings.Contains(boxText, tok) {
			t.Fatalf("box output leaked secret token %q", tok)
		}
	}

	// 3. /health omits Authorization; gateway /api/* sends only GatewayToken and never the user AccessToken.
	if code, _, _, err := env.run(context.Background(), "health"); err != nil || code != 0 {
		t.Fatalf("expected healthy gateway to exit 0, got code=%d err=%v", code, err)
	}
	if healthAuthHdr != "" || healthGwHdr != "" {
		t.Fatalf("/health must omit auth headers, got Authorization=%q x-sand-gateway-token=%q", healthAuthHdr, healthGwHdr)
	}
	healthy.Store(false)
	if code, _, _, err := env.run(context.Background(), "health", "--json"); err != nil || code != 1 {
		t.Fatalf("expected unhealthy gateway to return exit code 1, got code=%d err=%v", code, err)
	}

	if code, _, _, err := env.run(context.Background(), "call", "readAttachmentText", "--body", `{"path":"/tmp/a"}`); err != nil || code != 0 {
		t.Fatalf("gateway call failed: code=%d err=%v", code, err)
	}
	if gatewayAPIAuthHdr != "Bearer "+gwSecretTok || strings.Contains(gatewayAPIAuthHdr, env.AccessToken) {
		t.Fatalf("gateway /api/* received unexpected Authorization header: %q", gatewayAPIAuthHdr)
	}

	// 4. Presigned object storage GET and PUT requests must not send an Authorization header.
	if code, _, _, err := env.run(context.Background(), "tail", "--agent", "Alpha", "--json"); err != nil || code != 0 {
		t.Fatalf("tail failed: code=%d err=%v", code, err)
	}
	sampleFile := filepath.Join(t.TempDir(), "note.txt")
	_ = os.WriteFile(sampleFile, []byte("hello"), 0o600)
	if code, _, _, err := env.run(context.Background(), "send", "--agent", "Alpha", "--attach", sampleFile, "--json"); err != nil || code != 0 {
		t.Fatalf("send --attach failed: code=%d err=%v", code, err)
	}
	if presignedBlobAuth != "" || presignedPutAuth != "" {
		t.Fatalf("presigned S3 requests must not carry Authorization, got blob=%q put=%q", presignedBlobAuth, presignedPutAuth)
	}

	// 5. Client version defaults to defaultClientVersion and prefers appVersion from desktop-status.json when present.
	if gotVer, _ := lastBackendClient.Load().(string); gotVer != defaultClientVersion {
		t.Fatalf("expected fallback client version %q, got %q", defaultClientVersion, gotVer)
	}
	if err := os.WriteFile(filepath.Join(env.AppDataDir, "desktop-status.json"), []byte(`{"appVersion":"1.6.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _, err := env.run(context.Background(), "box", "--json"); err != nil || code != 0 {
		t.Fatalf("box after desktop-status.json failed: code=%d err=%v", code, err)
	}
	if gotVer, _ := lastBackendClient.Load().(string); gotVer != "1.6.1" {
		t.Fatalf("expected desktop-status.json appVersion override 1.6.1, got %q", gotVer)
	}
}

func TestPayloadAndStreamSizeBounds(t *testing.T) {
	// 1. HTTP response body size cap.
	if _, err := readBoundedBody(bytes.NewReader([]byte("0123456789")), 5); err == nil {
		t.Fatal("expected readBoundedBody to reject body exceeding limit")
	}
	if data, err := readBoundedBody(bytes.NewReader([]byte("01234")), 5); err != nil || string(data) != "01234" {
		t.Fatalf("expected exact-limit readBoundedBody to succeed, got %q err=%v", string(data), err)
	}

	// 2. Gateway SSE: handle >64 KiB single lines and :echo frames, reject >32 MiB unterminated events, and allow trailing CRLF after a max-size event.
	bigText := strings.Repeat("甲", 40_000)
	rawSSE := ":echo ping-123\r\n\r\n" +
		fmt.Sprintf("data: {\"channel\":\"transcript\",\"payload\":{\"agentId\":\"a1\",\"type\":\"appended\",\"entry\":{\"id\":\"e1\",\"seq\":2,\"kind\":\"send-message\",\"message\":{\"type\":\"text\",\"content\":%q}}}}\r\n\r\n", bigText)
	var echoes []string
	var events []GatewayEvent
	if err := consumeSSEStream(strings.NewReader(rawSSE), nil, func(f sseFrame) {
		if f.echo != "" {
			echoes = append(echoes, f.echo)
		}
		if f.event != nil {
			events = append(events, *f.event)
		}
	}); err != nil {
		t.Fatalf("consumeSSEStream failed on >64KB valid frame: %v", err)
	}
	if len(echoes) != 1 || echoes[0] != "ping-123" || len(events) != 1 || events[0].Channel != "transcript" {
		t.Fatalf("unexpected SSE frames: echoes=%v events=%v", echoes, events)
	}
	t.Cleanup(i18n.ResetDefault)
	if err := consumeSSEStream(&endlessZeroLineReader{}, nil, func(sseFrame) {}); !errors.Is(err, errSSEEventTooLarge) {
		t.Fatalf("expected errSSEEventTooLarge for unbounded SSE line, got %v", err)
	} else {
		for _, lc := range []struct {
			lang string
			want string
		}{
			{lang: "en", want: "gateway SSE event exceeds size limit"},
			{lang: "zh-CN", want: "网关事件流单条事件大小超过上限"},
			{lang: "ru", want: "SSE-событие шлюза превышает ограничение размера"},
		} {
			if _, cfgErr := i18n.Configure(i18n.ConfigureOptions{FlagLang: lc.lang}); cfgErr != nil {
				t.Fatal(cfgErr)
			}
			if gotMsg := err.Error(); !strings.Contains(gotMsg, lc.want) {
				t.Fatalf("errSSEEventTooLarge under %s = %q, want substring %q", lc.lang, gotMsg, lc.want)
			}
		}
		i18n.ResetDefault()
	}
	exactHeader := "data: {\"channel\":\"transcript\",\"payload\":{}}\r\n"
	var exactEvents []GatewayEvent
	if err := consumeSSEStream(newSSEPaddingReader(exactHeader, maxSSEEventBytes, "\r\n"), nil, func(f sseFrame) {
		if f.event != nil {
			exactEvents = append(exactEvents, *f.event)
		}
	}); err != nil || len(exactEvents) != 1 || exactEvents[0].Channel != "transcript" {
		t.Fatalf("expected exact maxSSEEventBytes event with terminating CRLF to succeed, got len=%d err=%v", len(exactEvents), err)
	}
	if err := consumeSSEStream(newSSEPaddingReader(exactHeader, maxSSEEventBytes, ":x\n"), nil, func(sseFrame) {}); !errors.Is(err, errSSEEventTooLarge) {
		t.Fatalf("expected non-empty line after maxSSEEventBytes event to return errSSEEventTooLarge, got %v", err)
	}

	// 3. Connect server stream: reject oversized frame headers and unknown flags, and parse end-stream error frames (including connectError details).
	var hugeHdr [5]byte
	binary.BigEndian.PutUint32(hugeHdr[1:5], maxConnectFrameLen+1)
	if err := consumeConnectJSONStream(bytes.NewReader(hugeHdr[:]), nil); err == nil {
		t.Fatal("expected Connect frame exceeding maxConnectFrameLen to fail")
	}

	badFlagFrame := []byte{0x04, 0, 0, 0, 2, '{', '}'}
	if err := consumeConnectJSONStream(bytes.NewReader(badFlagFrame), nil); err == nil {
		t.Fatal("expected unsupported Connect frame flags to fail")
	}

	// Reject gzip payloads that decompress past 32 MiB (~32 KiB compressed).
	var gzBomb bytes.Buffer
	gzw := gzip.NewWriter(&gzBomb)
	zeroChunk := make([]byte, 64*1024)
	for written := 0; written <= maxConnectFrameLen; written += len(zeroChunk) {
		_, _ = gzw.Write(zeroChunk)
	}
	_ = gzw.Close()
	bombFrame := make([]byte, 5+gzBomb.Len())
	bombFrame[0] = 0x01
	binary.BigEndian.PutUint32(bombFrame[1:5], uint32(gzBomb.Len()))
	copy(bombFrame[5:], gzBomb.Bytes())
	if err := consumeConnectJSONStream(bytes.NewReader(bombFrame), nil); err == nil {
		t.Fatal("expected gzip frame decompressing past maxConnectFrameLen to fail")
	}

	var endBuf bytes.Buffer
	writeConnectEndError(t, &endBuf, nil, map[string]any{
		"code":    "resource_exhausted",
		"message": "rate limited",
		"details": []any{
			map[string]any{"debug": map[string]any{"details": map[string]any{"detail": "quota exceeded"}}},
		},
	})
	i18n.ResetDefault()
	endErr := consumeConnectJSONStream(&endBuf, nil)
	if endErr == nil || !strings.Contains(endErr.Error(), "resource_exhausted: rate limited: quota exceeded") || strings.Contains(endErr.Error(), "：") {
		t.Fatalf("expected Connect end-stream error details with English colon separator, got %v", endErr)
	}
}

func TestObservabilityPrecedenceAndLogRedaction(t *testing.T) {
	origBuildMode := buildMode
	t.Cleanup(func() {
		buildMode = origBuildMode
		resetDefaultObserver()
	})
	t.Setenv("GROKBOT_DEBUG", "")
	t.Setenv("GROKBOT_LOG_LEVEL", "")
	t.Setenv("GROKBOT_LOG_FORMAT", "")

	// 1. Log level precedence: --log-level > --debug > GROKBOT_LOG_LEVEL > GROKBOT_DEBUG > config.log_level > buildMode.
	buildMode = "release"
	if lvl, fmtVal, src, err := resolveObsSettings(parseArgs([]string{"agents"}), ""); err != nil || lvl != obsLevelWarn || fmtVal != obsFormatText || src != "build:release" {
		t.Fatalf("unexpected release defaults: %v %v %q %v", lvl, fmtVal, src, err)
	}
	buildMode = "debug"
	if lvl, _, src, err := resolveObsSettings(parseArgs([]string{"agents"}), ""); err != nil || lvl != obsLevelDebug || src != "build:debug" {
		t.Fatalf("unexpected debug defaults: %v %q %v", lvl, src, err)
	}
	t.Setenv("GROKBOT_DEBUG", "false")
	if lvl, _, src, err := resolveObsSettings(parseArgs([]string{"agents"}), ""); err != nil || lvl != obsLevelWarn || src != "env:GROKBOT_DEBUG" {
		t.Fatalf("expected GROKBOT_DEBUG=false to disable debug build level: %v %q %v", lvl, src, err)
	}
	t.Setenv("GROKBOT_DEBUG", "0")
	if lvl, _, _, err := resolveObsSettings(parseArgs([]string{"agents"}), "silent"); err != nil || lvl != obsLevelSilent {
		t.Fatalf("expected GROKBOT_DEBUG=0 to preserve silent level: %v %v", lvl, err)
	}
	t.Setenv("GROKBOT_DEBUG", "json")
	if lvl, fmtVal, _, err := resolveObsSettings(parseArgs([]string{"agents"}), "silent"); err != nil || lvl != obsLevelDebug || fmtVal != obsFormatJSON {
		t.Fatalf("expected GROKBOT_DEBUG=json to enable JSON debug: %v %v %v", lvl, fmtVal, err)
	}
	t.Setenv("GROKBOT_LOG_LEVEL", "silent")
	if lvl, _, src, err := resolveObsSettings(parseArgs([]string{"agents"}), "debug"); err != nil || lvl != obsLevelSilent || src != "env:GROKBOT_LOG_LEVEL" {
		t.Fatalf("expected GROKBOT_LOG_LEVEL override: %v %q %v", lvl, src, err)
	}
	if lvl, _, src, err := resolveObsSettings(parseArgs([]string{"agents", "--debug"}), "silent"); err != nil || lvl != obsLevelDebug || src != "--debug" {
		t.Fatalf("expected --debug override: %v %q %v", lvl, src, err)
	}
	if lvl, _, src, err := resolveObsSettings(parseArgs([]string{"agents", "--debug", "--log-level", "warn"}), "debug"); err != nil || lvl != obsLevelWarn || src != "--log-level" {
		t.Fatalf("expected --log-level highest precedence: %v %q %v", lvl, src, err)
	}
	t.Setenv("GROKBOT_LOG_FORMAT", "text")
	if _, fmtVal, _, err := resolveObsSettings(parseArgs([]string{"agents", "--json", "--debug"}), ""); err != nil || fmtVal != obsFormatText {
		t.Fatalf("expected GROKBOT_LOG_FORMAT=text override: %v %v", fmtVal, err)
	}
	t.Setenv("GROKBOT_DEBUG", "")
	t.Setenv("GROKBOT_LOG_LEVEL", "")
	t.Setenv("GROKBOT_LOG_FORMAT", "")
	buildMode = "release"

	// 2. warn / silent output boundaries and single elapsedMs key in JSONL logs.
	var stderrBuf bytes.Buffer
	setObsTestWriter(&stderrBuf)
	t.Cleanup(func() {
		setObsTestWriter(nil)
		resetDefaultObserver()
	})
	if _, err := configureObserver(parseArgs([]string{"wait"}), "", time.Now()); err != nil {
		t.Fatal(err)
	}
	obsDebug("backend", "skip-in-warn")
	obsDebugErr("backend", "skip-err-in-warn", errors.New("boom"))
	if stderrBuf.Len() != 0 {
		t.Fatalf("expected zero debug output in warn mode, got %q", stderrBuf.String())
	}

	stderrBuf.Reset()
	if _, lErr := i18n.Configure(i18n.ConfigureOptions{FlagLang: "zh-CN"}); lErr != nil {
		t.Fatal(lErr)
	}
	t.Cleanup(i18n.ResetDefault)
	_, _ = configureObserver(parseArgs([]string{"wait", "--json"}), "", time.Now())
	emitTurnDiagnosticSummary("bot-timeout", TurnResult{
		State: "timeout",
		Stats: TurnWatchStats{WatchMode: "backend-stream", WaitMs: 3500, StatusSyncs: 2, HasCursorGap: true},
	})
	i18n.ResetDefault()
	jsonDiag := strings.TrimSpace(stderrBuf.String())
	if !json.Valid([]byte(jsonDiag)) || !strings.Contains(jsonDiag, `"msg":"turn wait timed out"`) || strings.Count(jsonDiag, `"elapsedMs":`) != 1 || !strings.Contains(jsonDiag, `"waitMs":3500`) || !strings.Contains(jsonDiag, `"statusSyncs":2`) || !strings.Contains(jsonDiag, `"hasCursorGap":true`) {
		t.Fatalf("expected valid English JSONL with single elapsedMs, waitMs=3500, statusSyncs=2, and hasCursorGap=true, got %s", jsonDiag)
	}

	stderrBuf.Reset()
	_, _ = configureObserver(parseArgs([]string{"wait", "--log-level", "silent"}), "", time.Now())
	emitTurnDiagnosticSummary("bot-timeout", TurnResult{State: "timeout"})
	if stderrBuf.Len() != 0 {
		t.Fatalf("expected zero output in silent mode, got %q", stderrBuf.String())
	}

	// 3. Redaction of presigned URLs, IPv6 literal URLs, Unicode case-folding text, and --debug --json logs.
	if got := sanitizeURLForLog("https://user:top-secret@storage.example.com/blobs/abc123?X-Amz-Signature=deadbeef&token=secret-tok#frag"); got != "https://storage.example.com/blobs/abc123" {
		t.Fatalf("unexpected sanitized URL: %q", got)
	}
	ipv6Sanitized := sanitizeTextURLs(`Put "https://[2001:db8::1]:8443/blobs/k1?X-Amz-Signature=deadbeef-ipv6-sig&token=ipv6-tok": EOF`)
	if strings.Contains(ipv6Sanitized, "deadbeef-ipv6-sig") || strings.Contains(ipv6Sanitized, "ipv6-tok") || !strings.Contains(ipv6Sanitized, "https://[2001:db8::1]:8443/blobs/k1") {
		t.Fatalf("unexpected IPv6 URL sanitization: %q", ipv6Sanitized)
	}
	uniExpanded := sanitizeTextURLs(strings.Repeat("Ⱥ", 35) + "HTTPS://u:pw-uni@example.com/p?token=uni-tok")
	if strings.Contains(uniExpanded, "pw-uni") || strings.Contains(uniExpanded, "uni-tok") || !strings.Contains(uniExpanded, "https://example.com/p") {
		t.Fatalf("unexpected Unicode-expanded URL sanitization: %q", uniExpanded)
	}
	uniShrunk := sanitizeTextURLs(strings.Repeat("K", 15) + " http://u:pw-k@example.com/p?k=tok-k")
	if strings.Contains(uniShrunk, "pw-k") || strings.Contains(uniShrunk, "tok-k") || !strings.Contains(uniShrunk, "http://example.com/p") {
		t.Fatalf("unexpected Unicode-shrunk URL sanitization: %q", uniShrunk)
	}
	nonHTTPSanitized := sanitizeTextURLs("proxy socks://su:spw@127.0.0.1:1080?k=1 and ftp://fu:fpw@example.com/f?sig=2")
	for _, secret := range []string{"su", "spw", "fu", "fpw", "sig=2"} {
		if strings.Contains(nonHTTPSanitized, secret) {
			t.Fatalf("non-HTTP URL sanitization leaked %q: %q", secret, nonHTTPSanitized)
		}
	}
	wrappedSpaceErr := fmt.Errorf("upload failed: %w", &url.Error{Op: "Put", URL: "https://example.com/blobs/k1?a=1 2&X-Amz-Signature=wrapped-space-sig", Err: errors.New("EOF")})
	joinedNilInnerErr := errors.Join(errors.New("head"), &url.Error{Op: "Put", URL: "https://example.com/blobs/k2?a=1 2&X-Amz-Signature=nil-inner-sig", Err: nil})
	if got := sanitizeErrText(wrappedSpaceErr); strings.Contains(got, "wrapped-space-sig") || !strings.HasPrefix(got, "upload failed: ") {
		t.Fatalf("wrapped *url.Error sanitization failed: %q", got)
	}
	if got := sanitizeErrText(joinedNilInnerErr); strings.Contains(got, "nil-inner-sig") {
		t.Fatalf("joined nil-Err *url.Error sanitization failed: %q", got)
	}
	stderrBuf.Reset()
	_, _ = configureObserver(parseArgs([]string{"send", "--debug", "--json"}), "", time.Now())
	closedSrv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()
	putErr := putPresignedPart(context.Background(), &http.Client{Timeout: time.Second}, map[string]any{
		"url": strings.Replace(closedURL, "http://", "http://u:pw-secret@", 1) + "/blobs/k1?X-Amz-Signature=deadbeef-amz-sig&token=q-tok-secret",
	}, []byte("abc"))
	if putErr == nil {
		t.Fatal("expected putPresignedPart to closed server to fail")
	}
	for _, secret := range []string{"deadbeef-amz-sig", "q-tok-secret", "pw-secret"} {
		if strings.Contains(putErr.Error(), secret) || strings.Contains(stderrBuf.String(), secret) {
			t.Fatalf("presigned PUT error or debug log leaked secret %q", secret)
		}
	}
	spacePutErr := putPresignedPart(context.Background(), &http.Client{Timeout: time.Second}, map[string]any{
		"url": closedURL + "/blobs/k1?part=1 2&X-Amz-Signature=deadbeef-space-sig",
	}, []byte("abc"))
	if spacePutErr == nil || strings.Contains(spacePutErr.Error(), "deadbeef-space-sig") || strings.Contains(stderrBuf.String(), "deadbeef-space-sig") {
		t.Fatalf("expected presigned PUT URL with space in query to fail without leaking signature, got %v", spacePutErr)
	}

	// Stream connect errors and wrapped proxy errors must not leak credentials or query parameters in returned errors or debug logs.
	stderrBuf.Reset()
	streamSess := &Session{AccessToken: "tok-s", MachineID: "m-s"}
	_, bStreamErr := openBackendWatchStream(
		context.Background(),
		Config{BackendURL: strings.Replace(closedURL, "http://", "http://u:bstream-pw@", 1) + "?tok=bstream-q"},
		&http.Client{Timeout: time.Second},
		streamSess,
		[]string{"bot-1"},
	)
	if bStreamErr == nil || strings.Contains(bStreamErr.Error(), "bstream-pw") || strings.Contains(bStreamErr.Error(), "bstream-q") {
		t.Fatalf("openBackendWatchStream error leaked credentials: %v", bStreamErr)
	}
	_, gwStreamErr := openGatewayEventStream(
		context.Background(),
		&http.Client{Timeout: time.Second},
		&http.Client{Timeout: time.Second},
		&BoxInfo{GatewayURL: strings.Replace(closedURL, "http://", "http://u:gwstream-pw@", 1), GatewayToken: "gw-t"},
	)
	if gwStreamErr == nil || strings.Contains(gwStreamErr.Error(), "gwstream-pw") {
		t.Fatalf("openGatewayEventStream error leaked credentials: %v", gwStreamErr)
	}
	for _, secret := range []string{"bstream-pw", "bstream-q", "gwstream-pw"} {
		if strings.Contains(stderrBuf.String(), secret) {
			t.Fatalf("stream debug log leaked %q:\n%s", secret, stderrBuf.String())
		}
	}
	canceledStreamCtx, cancelStream := context.WithCancel(context.Background())
	cancelStream()
	if _, cErr := openBackendWatchStream(canceledStreamCtx, Config{BackendURL: closedURL + "?tok=cancel-q"}, &http.Client{Timeout: time.Second}, streamSess, []string{"bot-1"}); !errors.Is(cErr, context.Canceled) || strings.Contains(cErr.Error(), "cancel-q") {
		t.Fatalf("expected sanitized stream error to preserve context.Canceled, got %v", cErr)
	}
	if _, gErr := openGatewayEventStream(canceledStreamCtx, &http.Client{Timeout: time.Second}, &http.Client{Timeout: time.Second}, &BoxInfo{GatewayURL: closedURL + "?tok=cancel-gw"}); !errors.Is(gErr, context.Canceled) || strings.Contains(gErr.Error(), "cancel-gw") {
		t.Fatalf("expected sanitized gateway stream error to preserve context.Canceled, got %v", gErr)
	}

	t.Setenv("HTTP_PROXY", "http://u:nested-proxy-pw@127.0.0.1:badport")
	nestedProxyClient := newHTTPClient(ProxyConfig{Mode: "env"}, PlaneBackend)
	_, _, nestedErr := doBackendJSONCall(context.Background(), Config{BackendURL: closedURL + "?tok=nested-target-tok"}, nestedProxyClient, streamSess, "ListGrokBotAgents", map[string]any{}, time.Second, "")
	t.Setenv("HTTP_PROXY", "")
	if nestedErr == nil || strings.Contains(nestedErr.Error(), "nested-proxy-pw") || strings.Contains(nestedErr.Error(), "nested-target-tok") || strings.Contains(stderrBuf.String(), "nested-proxy-pw") {
		t.Fatalf("nested proxy *url.Error leaked secret: err=%v log=%s", nestedErr, stderrBuf.String())
	}

	var gotReqID string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/" + connectService + "/GetGrokBotRuntimeCapabilities":
			gotReqID = r.Header.Get("x-request-id")
			w.Header().Set("x-request-id", "srv-trace-42")
			_, _ = w.Write([]byte(`{"capabilities":{"temporalCreationEnabled":true}}`))
		case "/" + connectService + "/ListGrokBotAgents":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":"internal","message":"read https://u:srv-pw@s3.example.com/o?X-Amz-Signature=srv-sig-leak","details":[{"debug":{"details":{"detail":"put https://s3.example.com/d?token=srv-detail-tok"}}}]}`))
		case "/" + connectService + "/EnsureSandBox":
			_, _ = fmt.Fprintf(w, `{"gatewayUrl":%q,"gatewayToken":"gw-t","runState":1}`, srv.URL)
		case "/api/getHostStatus":
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream https://gwuser:gw-pw@s3.example.com/g?X-Amz-Signature=gw-sig-leak failed"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	env := newTestCLIEnv(t, srv.URL)
	code, _, rawStderr, runErr := env.run(context.Background(), "call", "--backend", "GetGrokBotRuntimeCapabilities", "--debug", "--json")
	if runErr != nil || code != 0 || gotReqID == "" {
		t.Fatalf("expected --debug --json call to succeed with x-request-id, got code=%d err=%v reqId=%q", code, runErr, gotReqID)
	}
	if strings.Contains(rawStderr, env.AccessToken) || strings.Contains(rawStderr, env.RefreshToken) {
		t.Fatal("debug JSONL leaked access or refresh token")
	}
	sawBackendRPC := false
	for line := range strings.SplitSeq(strings.TrimSpace(rawStderr), "\n") {
		var obj map[string]any
		if uErr := json.Unmarshal([]byte(line), &obj); uErr != nil {
			t.Fatalf("expected valid JSONL line on stderr, got %q: %v", line, uErr)
		}
		if strVal(obj["component"]) == "backend" && strVal(obj["method"]) == "GetGrokBotRuntimeCapabilities" && strVal(obj["reqId"]) == "srv-trace-42" {
			sawBackendRPC = true
		}
	}
	if !sawBackendRPC {
		t.Fatalf("expected backend RPC completion record with srv-trace-42, got:\n%s", rawStderr)
	}

	if code, _, bErrStderr, bErr := env.run(context.Background(), "call", "--backend", "ListGrokBotAgents", "--debug"); bErr == nil || code != 1 {
		t.Fatalf("expected backend 500 to fail with exit 1, got code=%d err=%v", code, bErr)
	} else {
		combined := bErr.Error() + "\n" + bErrStderr
		for _, secret := range []string{"srv-pw", "srv-sig-leak", "srv-detail-tok"} {
			if strings.Contains(combined, secret) {
				t.Fatalf("backend error output leaked %q: %s", secret, combined)
			}
		}
		if !strings.Contains(bErr.Error(), "https://s3.example.com/o") {
			t.Fatalf("expected sanitized backend error URL preserved, got %v", bErr)
		}
	}

	if code, _, gwErrStderr, gwErr := env.run(context.Background(), "call", "getHostStatus"); gwErr == nil || code != 1 {
		t.Fatalf("expected gateway 502 to fail with exit 1, got code=%d err=%v", code, gwErr)
	} else {
		combined := gwErr.Error() + "\n" + gwErrStderr
		for _, secret := range []string{"gw-pw", "gw-sig-leak"} {
			if strings.Contains(combined, secret) {
				t.Fatalf("gateway error output leaked %q: %s", secret, combined)
			}
		}
		if !strings.Contains(gwErr.Error(), "https://s3.example.com/g") {
			t.Fatalf("expected sanitized gateway error URL preserved, got %v", gwErr)
		}
	}
}
