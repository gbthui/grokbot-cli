package platform

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	// Synthetic cross-implementation Safe Storage test vectors (plaintext is upstreamExpectedJSON, password "demo-password").
	upstreamDarwinV10Vector  = "djEwddBm+U69UF2IJtIUtedNqMB3bQt7HsRw7MLWRkw/IfnMK+c4czCXq82JKPNsdsP3Bp2fX8HoGPZFsa7k+JOmbIkBanQwl4yiy9v7iOA+mE4rtGqYbYD9jJc+/9YnhcGjvSxCxD8fKbJLbHifTwroGQ=="
	upstreamWindowsV10Vector = "djEwZGVtby1ub25jZTEyUN+Gpc6/+RfJzyx52epPxU9Qlzo9TQNAJD6QHtsCaTCTBxssiBtRPJzcylXxQTjOJdPlxMjVIjlxWhW7WfcfxPjJiVIr8J3dZZA7J1dF9uSYG6iDLXHAotC+0gDB7k81WdJmrbloEC+sslxz+AeU6VW3B5E5yYepIfkEdw=="
	upstreamExpectedJSON     = `{"baseUrl":"https://box.example","token":"gateway-token","headers":{"x-anyrun-network-token":"route-token"}}`
)

func encryptCBCForTest(t *testing.T, prefix, password string, iterations int, plaintext []byte) string {
	t.Helper()
	key, err := deriveOSCryptKey(password, iterations)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := encryptAES128CBC(key, plaintext)
	if err != nil {
		t.Fatal(err)
	}
	out := append([]byte(prefix), ct...)
	return base64.StdEncoding.EncodeToString(out)
}

func TestAppDataDirResolution(t *testing.T) {
	if got, err := windowsAppDataDir(`C:\Users\alice\AppData\Roaming`, `C:\Users\alice`); err != nil || got != filepath.Join(`C:\Users\alice\AppData\Roaming`, "Grok Bot") {
		t.Fatalf("windowsAppDataDir(APPDATA) = %q, %v", got, err)
	}
	if got, err := windowsAppDataDir("   ", `C:\Users\alice`); err != nil || got != filepath.Join(`C:\Users\alice`, "AppData", "Roaming", "Grok Bot") {
		t.Fatalf("windowsAppDataDir(home fallback) = %q, %v", got, err)
	}
	if _, err := windowsAppDataDir("", ""); err == nil {
		t.Fatal("expected error when both APPDATA and home are empty")
	}

	if got, err := darwinAppDataDir("/Users/alice"); err != nil || got != filepath.Join("/Users/alice", "Library", "Application Support", "Grok Bot") {
		t.Fatalf("darwinAppDataDir = %q, %v", got, err)
	}
	if _, err := darwinAppDataDir("  "); err == nil {
		t.Fatal("expected error when darwin home is empty")
	}

	if got, err := linuxAppDataDir("/srv/xdg", "/home/alice"); err != nil || got != filepath.Join("/srv/xdg", "Grok Bot") {
		t.Fatalf("linuxAppDataDir(XDG) = %q, %v", got, err)
	}
	if got, err := linuxAppDataDir("", "/home/alice"); err != nil || got != filepath.Join("/home/alice", ".config", "Grok Bot") {
		t.Fatalf("linuxAppDataDir(home fallback) = %q, %v", got, err)
	}
	if _, err := linuxAppDataDir("", ""); err == nil {
		t.Fatal("expected error when both XDG_CONFIG_HOME and home are empty")
	}

	// Check DefaultAppDataDir on the current host OS.
	tmp := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("APPDATA", tmp)
		if got, err := DefaultAppDataDir(); err != nil || got != filepath.Join(tmp, "Grok Bot") {
			t.Fatalf("DefaultAppDataDir(windows APPDATA) = %q, %v", got, err)
		}
		t.Setenv("APPDATA", "")
		t.Setenv("USERPROFILE", tmp)
		if got, err := DefaultAppDataDir(); err != nil || got != filepath.Join(tmp, "AppData", "Roaming", "Grok Bot") {
			t.Fatalf("DefaultAppDataDir(windows fallback) = %q, %v", got, err)
		}
	case "linux":
		t.Setenv("XDG_CONFIG_HOME", tmp)
		if got, err := DefaultAppDataDir(); err != nil || got != filepath.Join(tmp, "Grok Bot") {
			t.Fatalf("DefaultAppDataDir(linux XDG) = %q, %v", got, err)
		}
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", tmp)
		if got, err := DefaultAppDataDir(); err != nil || got != filepath.Join(tmp, ".config", "Grok Bot") {
			t.Fatalf("DefaultAppDataDir(linux HOME) = %q, %v", got, err)
		}
	case "darwin":
		t.Setenv("HOME", tmp)
		if got, err := DefaultAppDataDir(); err != nil || got != filepath.Join(tmp, "Library", "Application Support", "Grok Bot") {
			t.Fatalf("DefaultAppDataDir(darwin HOME) = %q, %v", got, err)
		}
	}
}

func TestWindowsSecretStore(t *testing.T) {
	winKey := []byte("demo-safe-storage-key-32-bytes!!")
	writeLocalState := func(t *testing.T, content []byte) string {
		t.Helper()
		dir := t.TempDir()
		if content != nil {
			if err := os.WriteFile(filepath.Join(dir, "Local State"), content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	validState, _ := json.Marshal(map[string]any{
		"os_crypt": map[string]any{
			"encrypted_key": base64.StdEncoding.EncodeToString([]byte("DPAPIdemo-dpapi-blob")),
		},
	})
	dir := writeLocalState(t, validState)

	var seenBlob []byte
	store, err := openWindowsSecretStore(dir, func(blob []byte) ([]byte, error) {
		seenBlob = append([]byte(nil), blob...)
		return winKey, nil
	})
	if err != nil {
		t.Fatalf("openWindowsSecretStore failed: %v", err)
	}
	if string(seenBlob) != "demo-dpapi-blob" {
		t.Fatalf("unprotect received %q, want %q", string(seenBlob), "demo-dpapi-blob")
	}

	got, err := store.Decrypt(upstreamWindowsV10Vector)
	if err != nil || got != upstreamExpectedJSON {
		t.Fatalf("Decrypt(upstream Windows vector) = %q, err=%v", got, err)
	}

	// Encrypt/Decrypt round-trip (empty string, UTF-8, random nonce).
	for _, plain := range []string{"", "short", "eyJhbGciOiJIUzI1NiJ9.中文令牌.sig"} {
		c1, err := store.Encrypt(plain)
		if err != nil {
			t.Fatalf("Encrypt(%q) failed: %v", plain, err)
		}
		c2, err := store.Encrypt(plain)
		if err != nil {
			t.Fatalf("second Encrypt(%q) failed: %v", plain, err)
		}
		if c1 == c2 {
			t.Fatalf("expected distinct random nonces for %q", plain)
		}
		if dec, err := store.Decrypt(c1); err != nil || dec != plain {
			t.Fatalf("Decrypt(%q) = %q, err=%v", plain, dec, err)
		}
	}

	// Reject tampered auth tag, invalid format, and truncated payloads.
	tampered, _ := base64.StdEncoding.DecodeString(upstreamWindowsV10Vector)
	tampered[len(tampered)-1] ^= 0x01
	for _, bad := range []string{
		"!!!not-base64!!!",
		base64.StdEncoding.EncodeToString([]byte("v10short")),
		base64.StdEncoding.EncodeToString(append([]byte("v11"), make([]byte, 28)...)),
		base64.StdEncoding.EncodeToString(tampered),
	} {
		if _, err := store.Decrypt(bad); err == nil {
			t.Fatalf("expected Windows Decrypt to reject %q", bad)
		}
	}

	// Invalid Local State and DPAPI failure cases.
	badCases := []struct {
		name      string
		content   []byte
		unprotect func([]byte) ([]byte, error)
	}{
		{name: "nil_unprotect", content: validState, unprotect: nil},
		{name: "missing_file", content: nil, unprotect: func([]byte) ([]byte, error) { return winKey, nil }},
		{name: "invalid_json", content: []byte("{"), unprotect: func([]byte) ([]byte, error) { return winKey, nil }},
		{name: "missing_key", content: []byte(`{"os_crypt":{}}`), unprotect: func([]byte) ([]byte, error) { return winKey, nil }},
		{name: "bad_base64", content: []byte(`{"os_crypt":{"encrypted_key":"!!!"}}`), unprotect: func([]byte) ([]byte, error) { return winKey, nil }},
		{name: "non_dpapi_prefix", content: []byte(`{"os_crypt":{"encrypted_key":"` + base64.StdEncoding.EncodeToString([]byte("v10-other")) + `"}}`), unprotect: func([]byte) ([]byte, error) { return winKey, nil }},
		{name: "dpapi_only_empty_blob", content: []byte(`{"os_crypt":{"encrypted_key":"` + base64.StdEncoding.EncodeToString([]byte("DPAPI")) + `"}}`), unprotect: func([]byte) ([]byte, error) { return winKey, nil }},
		{name: "dpapi_error", content: validState, unprotect: func([]byte) ([]byte, error) { return nil, errors.New("dpapi denied") }},
		{name: "short_key", content: validState, unprotect: func([]byte) ([]byte, error) { return []byte("too-short"), nil }},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			d := writeLocalState(t, tc.content)
			if _, err := openWindowsSecretStore(d, tc.unprotect); err == nil {
				t.Fatalf("expected openWindowsSecretStore(%s) to fail", tc.name)
			}
		})
	}
}

func TestDarwinSecretStore(t *testing.T) {
	var reads atomic.Int32
	store := newDarwinSecretStore(func() (string, error) {
		reads.Add(1)
		return "demo-password", nil
	})

	// Reject invalid inputs and v11 prefix before touching Keychain.
	for _, bad := range []string{
		"!!!not-base64!!!",
		base64.StdEncoding.EncodeToString([]byte("v10short")),
		base64.StdEncoding.EncodeToString(append([]byte("v10"), make([]byte, 17)...)),
		encryptCBCForTest(t, "v11", "demo-password", darwinPBKDF2Iterations, []byte("wrong-prefix")),
		encryptCBCForTest(t, "v99", "demo-password", darwinPBKDF2Iterations, []byte("wrong-prefix")),
	} {
		if _, err := store.Decrypt(bad); err == nil {
			t.Fatalf("expected darwin Decrypt to reject %q", bad)
		}
	}
	if reads.Load() != 0 {
		t.Fatalf("expected 0 keychain reads for rejected formats, got %d", reads.Load())
	}

	// Upstream macOS v10 test vector.
	got, err := store.Decrypt(upstreamDarwinV10Vector)
	if err != nil || got != upstreamExpectedJSON {
		t.Fatalf("Decrypt(upstream darwin vector) = %q, err=%v", got, err)
	}

	// Round-trip (empty, 15/16/17 bytes, UTF-8) while reusing the cached key.
	for _, plain := range []string{"", "123456789012345", "1234567890123456", "12345678901234567", "令牌-UTF8-测试"} {
		enc, err := store.Encrypt(plain)
		if err != nil {
			t.Fatalf("Encrypt(%q) failed: %v", plain, err)
		}
		raw, _ := base64.StdEncoding.DecodeString(enc)
		if len(raw) < 3+16 || string(raw[:3]) != "v10" {
			t.Fatalf("expected darwin v10 prefix, got %q", string(raw[:min(3, len(raw))]))
		}
		dec, err := store.Decrypt(enc)
		if err != nil || dec != plain {
			t.Fatalf("Decrypt(%q) = %q, err=%v", plain, dec, err)
		}
	}
	if reads.Load() != 1 {
		t.Fatalf("expected single keychain lookup reused across calls, got %d", reads.Load())
	}

	// Reject wrong password, Keychain error, empty password, nil reader, and non-UTF-8 plaintext.
	wrongStore := newDarwinSecretStore(func() (string, error) { return "wrong-password", nil })
	if _, err := wrongStore.Decrypt(upstreamDarwinV10Vector); err == nil {
		t.Fatal("expected wrong darwin keychain password to fail")
	}
	errStore := newDarwinSecretStore(func() (string, error) { return "", errors.New("keychain locked") })
	if _, err := errStore.Decrypt(upstreamDarwinV10Vector); err == nil {
		t.Fatal("expected keychain error to propagate")
	}
	emptyStore := newDarwinSecretStore(func() (string, error) { return "", nil })
	if _, err := emptyStore.Encrypt("abc"); err == nil {
		t.Fatal("expected empty keychain password to fail")
	}
	nilStore := newDarwinSecretStore(nil)
	if _, err := nilStore.Encrypt("abc"); err == nil {
		t.Fatal("expected nil keychain reader to fail")
	}
	nonUTF8Cipher := encryptCBCForTest(t, "v10", "demo-password", darwinPBKDF2Iterations, []byte{0xff, 0xfe, 0xfd})
	if _, err := store.Decrypt(nonUTF8Cipher); err == nil {
		t.Fatal("expected invalid UTF-8 plaintext to be rejected")
	}

	// Concurrent encrypt/decrypt check for data races.
	concStore := newDarwinSecretStore(func() (string, error) { return "demo-password", nil })
	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, dErr := concStore.Decrypt(upstreamDarwinV10Vector); dErr != nil {
				errCh <- dErr
				return
			}
			msg := fmt.Sprintf("darwin-conc-%d", idx)
			enc, eErr := concStore.Encrypt(msg)
			if eErr != nil {
				errCh <- eErr
				return
			}
			if dec, dErr := concStore.Decrypt(enc); dErr != nil || dec != msg {
				errCh <- fmt.Errorf("got %q err=%v", dec, dErr)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for cErr := range errCh {
		t.Fatalf("concurrent darwin store failed: %v", cErr)
	}
}

func TestLinuxSecretStoreV10AndV11(t *testing.T) {
	// 1. Linux v10 (basic_text, "peanuts") decrypt and writeback must not touch the keyring.
	v10Cipher := encryptCBCForTest(t, "v10", "peanuts", linuxPBKDF2Iterations, []byte(upstreamExpectedJSON))
	v10Store := newLinuxSecretStore(func() (string, error) {
		t.Fatal("Linux v10 basic_text must not access Secret Service")
		return "", nil
	})
	got, err := v10Store.Decrypt(v10Cipher)
	if err != nil || got != upstreamExpectedJSON {
		t.Fatalf("Linux v10 Decrypt = %q, err=%v", got, err)
	}
	rewrittenV10, err := v10Store.Encrypt("refreshed-basic-text-token")
	if err != nil {
		t.Fatalf("Linux v10 Encrypt failed: %v", err)
	}
	rawV10, _ := base64.StdEncoding.DecodeString(rewrittenV10)
	if string(rawV10[:3]) != "v10" {
		t.Fatalf("expected Linux v10 store to preserve v10 prefix, got %q", string(rawV10[:3]))
	}
	if dec, err := v10Store.Decrypt(rewrittenV10); err != nil || dec != "refreshed-basic-text-token" {
		t.Fatalf("Linux v10 round-trip got %q, err=%v", dec, err)
	}

	// 2. Linux v11 (Secret Service) decrypt preserves v11 on writeback and rejects wrong passwords.
	v11Cipher := encryptCBCForTest(t, "v11", "keyring-password", linuxPBKDF2Iterations, []byte(upstreamExpectedJSON))
	var v11Reads atomic.Int32
	v11Store := newLinuxSecretStore(func() (string, error) {
		v11Reads.Add(1)
		return "keyring-password", nil
	})
	if gotV11, err := v11Store.Decrypt(v11Cipher); err != nil || gotV11 != upstreamExpectedJSON {
		t.Fatalf("Linux v11 Decrypt = %q, err=%v", gotV11, err)
	}
	// Keep using v11 for subsequent Encrypt calls even after decrypting a v10 entry.
	if gotMixed, err := v11Store.Decrypt(v10Cipher); err != nil || gotMixed != upstreamExpectedJSON {
		t.Fatalf("Linux mixed v10 Decrypt = %q, err=%v", gotMixed, err)
	}
	rewrittenV11, err := v11Store.Encrypt("refreshed-keyring-token")
	if err != nil {
		t.Fatalf("Linux v11 Encrypt failed: %v", err)
	}
	rawV11, _ := base64.StdEncoding.DecodeString(rewrittenV11)
	if string(rawV11[:3]) != "v11" {
		t.Fatalf("expected Linux v11 store not to downgrade to v10, got %q", string(rawV11[:3]))
	}
	if dec, err := v11Store.Decrypt(rewrittenV11); err != nil || dec != "refreshed-keyring-token" {
		t.Fatalf("Linux v11 round-trip got %q, err=%v", dec, err)
	}
	if v11Reads.Load() != 1 {
		t.Fatalf("expected single Secret Service lookup reused across calls, got %d", v11Reads.Load())
	}

	// 3. After decrypting v10, a failed v11 decrypt (wrong password) leaves subsequent Encrypt on v10;
	// a valid v11 decrypt upgrades it to v11.
	mixedWrongStore := newLinuxSecretStore(func() (string, error) { return "wrong-password", nil })
	if _, err := mixedWrongStore.Decrypt(v10Cipher); err != nil {
		t.Fatal(err)
	}
	if _, err := mixedWrongStore.Decrypt(v11Cipher); err == nil {
		t.Fatal("expected wrong Secret Service password to fail Linux v11 Decrypt")
	}
	stillV10, err := mixedWrongStore.Encrypt("stay-v10")
	if err != nil {
		t.Fatalf("Encrypt after failed v11 failed: %v", err)
	}
	rawStillV10, _ := base64.StdEncoding.DecodeString(stillV10)
	if string(rawStillV10[:3]) != "v10" {
		t.Fatalf("failed v11 must not switch sealPrefix away from v10, got %q", string(rawStillV10[:3]))
	}

	upgradeStore := newLinuxSecretStore(func() (string, error) { return "keyring-password", nil })
	if _, err := upgradeStore.Decrypt(v10Cipher); err != nil {
		t.Fatal(err)
	}
	if _, err := upgradeStore.Decrypt(v11Cipher); err != nil {
		t.Fatal(err)
	}
	upgraded, err := upgradeStore.Encrypt("upgraded-v11")
	if err != nil {
		t.Fatal(err)
	}
	rawUpgraded, _ := base64.StdEncoding.DecodeString(upgraded)
	if string(rawUpgraded[:3]) != "v11" {
		t.Fatalf("expected upgrade to v11 after valid v11 decrypt, got %q", string(rawUpgraded[:3]))
	}

	// 4. A fresh Linux store defaults to v11 on Encrypt; reject tampered padding and unknown prefixes.
	freshLinux := newLinuxSecretStore(func() (string, error) { return "keyring-password", nil })
	freshEnc, err := freshLinux.Encrypt("direct-v11")
	if err != nil {
		t.Fatal(err)
	}
	rawFresh, _ := base64.StdEncoding.DecodeString(freshEnc)
	if string(rawFresh[:3]) != "v11" {
		t.Fatalf("expected fresh Linux Encrypt to default to v11, got %q", string(rawFresh[:3]))
	}
	rawFresh[len(rawFresh)-1] ^= 0xff
	if _, err := freshLinux.Decrypt(base64.StdEncoding.EncodeToString(rawFresh)); err == nil {
		t.Fatal("expected tampered PKCS#7 padding to fail")
	}
	if _, err := freshLinux.Decrypt(encryptCBCForTest(t, "v12", "peanuts", linuxPBKDF2Iterations, []byte("bad"))); err == nil {
		t.Fatal("expected unsupported v12 prefix to fail")
	}

	// 5. Concurrent v10 / v11 decrypt and encrypt check for data races.
	concLinux := newLinuxSecretStore(func() (string, error) { return "keyring-password", nil })
	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			target := v11Cipher
			if idx%2 == 0 {
				target = v10Cipher
			}
			if _, dErr := concLinux.Decrypt(target); dErr != nil {
				errCh <- dErr
				return
			}
			msg := fmt.Sprintf("linux-conc-%d", idx)
			enc, eErr := concLinux.Encrypt(msg)
			if eErr != nil {
				errCh <- eErr
				return
			}
			if dec, dErr := concLinux.Decrypt(enc); dErr != nil || dec != msg {
				errCh <- fmt.Errorf("got %q err=%v", dec, dErr)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for cErr := range errCh {
		t.Fatalf("concurrent Linux store failed: %v", cErr)
	}
}

func TestKeyringCommandHelperProcess(t *testing.T) {
	mode := os.Getenv("GROKBOT_TEST_KEYRING_HELPER_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "ok":
		_, _ = fmt.Fprintln(os.Stderr, "libsecret warning: noisy stderr must be ignored")
		_, _ = fmt.Fprint(os.Stdout, "super-secret-pw\r\n")
		os.Exit(0)
	case "empty":
		_, _ = fmt.Fprint(os.Stdout, "\n")
		os.Exit(0)
	case "fail":
		_, _ = fmt.Fprintln(os.Stderr, "lookup failed")
		os.Exit(1)
	case "slow":
		<-time.After(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(2)
}

func TestRunKeyringPasswordCommand(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helperArgs := []string{"-test.run=^TestKeyringCommandHelperProcess$"}

	t.Setenv("GROKBOT_TEST_KEYRING_HELPER_MODE", "ok")
	pw, err := runKeyringPasswordCommand(5*time.Second, exe, helperArgs, "测试密钥环")
	if err != nil || pw != "super-secret-pw" {
		t.Fatalf("runKeyringPasswordCommand(ok) = %q, err=%v", pw, err)
	}

	t.Setenv("GROKBOT_TEST_KEYRING_HELPER_MODE", "empty")
	if _, err := runKeyringPasswordCommand(5*time.Second, exe, helperArgs, "测试密钥环"); err == nil {
		t.Fatal("expected empty stdout to fail")
	}

	t.Setenv("GROKBOT_TEST_KEYRING_HELPER_MODE", "fail")
	if _, err := runKeyringPasswordCommand(5*time.Second, exe, helperArgs, "测试密钥环"); err == nil || strings.Contains(err.Error(), "super-secret-pw") {
		t.Fatalf("expected non-zero exit error without secret leak, got %v", err)
	}

	t.Setenv("GROKBOT_TEST_KEYRING_HELPER_MODE", "slow")
	if _, err := runKeyringPasswordCommand(200*time.Millisecond, exe, helperArgs, "测试密钥环"); err == nil {
		t.Fatal("expected timeout error when helper exceeds deadline")
	}

	t.Setenv("GROKBOT_TEST_KEYRING_HELPER_MODE", "")
	if _, err := runKeyringPasswordCommand(0, filepath.Join(t.TempDir(), "missing-keyring-tool"), nil, "测试密钥环"); err == nil {
		t.Fatal("expected missing executable to fail")
	}

	// PKCS#7 edge cases (empty, unaligned length, zero padding, out-of-range padding, mismatched pad bytes).
	for _, badPad := range [][]byte{
		{},
		{1, 2, 3},
		bytes.Repeat([]byte{0x00}, 16),
		bytes.Repeat([]byte{0x11}, 16),
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x01, 0x02},
	} {
		if _, err := unpadPKCS7(badPad, 16); err == nil {
			t.Fatalf("expected unpadPKCS7 to reject %x", badPad)
		}
	}
}
