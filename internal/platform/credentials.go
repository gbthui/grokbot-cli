package platform

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"grokbot/internal/i18n"
)

const (
	grokBotAppDirName      = "Grok Bot"
	osCryptPrefixV10       = "v10"
	osCryptPrefixV11       = "v11"
	osCryptPBKDF2Salt      = "saltysalt"
	osCryptCBCKeyLen       = 16
	darwinPBKDF2Iterations = 1003
	linuxPBKDF2Iterations  = 1
	linuxBasicTextPassword = "peanuts"
	keyringCommandTimeout  = 30 * time.Second
)

var osCryptCBCIV = [aes.BlockSize]byte{
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
}

// SecretStore encrypts and decrypts Grok Bot local credentials via Chromium/Electron Safe Storage on the current OS.
type SecretStore interface {
	Decrypt(ciphertextBase64 string) (string, error)
	Encrypt(plaintext string) (string, error)
}

func windowsAppDataDir(appData, home string) (string, error) {
	if root := strings.TrimSpace(appData); root != "" {
		return filepath.Join(root, grokBotAppDirName), nil
	}
	if h := strings.TrimSpace(home); h != "" {
		return filepath.Join(h, "AppData", "Roaming", grokBotAppDirName), nil
	}
	return "", i18n.Err("err_platform_windows_appdata")
}

func darwinAppDataDir(home string) (string, error) {
	if h := strings.TrimSpace(home); h != "" {
		return filepath.Join(h, "Library", "Application Support", grokBotAppDirName), nil
	}
	return "", i18n.Err("err_platform_darwin_appdata")
}

func linuxAppDataDir(xdgConfigHome, home string) (string, error) {
	if root := strings.TrimSpace(xdgConfigHome); root != "" {
		return filepath.Join(root, grokBotAppDirName), nil
	}
	if h := strings.TrimSpace(home); h != "" {
		return filepath.Join(h, ".config", grokBotAppDirName), nil
	}
	return "", i18n.Err("err_platform_linux_appdata")
}

type windowsSecretStore struct {
	gcm cipher.AEAD
}

func openWindowsSecretStore(appDataDir string, unprotect func([]byte) ([]byte, error)) (*windowsSecretStore, error) {
	if unprotect == nil {
		return nil, i18n.Err("err_platform_missing_dpapi")
	}
	rawState, err := os.ReadFile(filepath.Join(appDataDir, "Local State"))
	if err != nil {
		return nil, i18n.Wrapf("err_platform_read_local_state", i18n.Vars{"Err": err}, err)
	}
	var parsed struct {
		OSCrypt struct {
			EncryptedKey string `json:"encrypted_key"`
		} `json:"os_crypt"`
	}
	if err := json.Unmarshal(rawState, &parsed); err != nil || parsed.OSCrypt.EncryptedKey == "" {
		return nil, i18n.Err("err_platform_missing_encrypted_key")
	}
	wrapped, err := base64.StdEncoding.DecodeString(parsed.OSCrypt.EncryptedKey)
	if err != nil {
		return nil, i18n.Err("err_platform_bad_key_base64")
	}
	if len(wrapped) <= 5 || string(wrapped[:5]) != "DPAPI" {
		return nil, i18n.Err("err_platform_unsupported_key_format")
	}
	key, err := unprotect(wrapped[5:])
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, i18n.Err("err_platform_key_length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &windowsSecretStore{gcm: gcm}, nil
}

func (s *windowsSecretStore) Decrypt(ciphertextBase64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(ciphertextBase64)
	if err != nil {
		return "", i18n.Err("err_platform_cred_base64")
	}
	if len(raw) < 3+12+16 || string(raw[:3]) != osCryptPrefixV10 {
		return "", i18n.Err("err_platform_cred_v10")
	}
	nonce := raw[3:15]
	plain, err := s.gcm.Open(nil, nonce, raw[15:], nil)
	if err != nil {
		return "", i18n.Err("err_platform_cred_gcm")
	}
	return string(plain), nil
}

func (s *windowsSecretStore) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertextWithTag := s.gcm.Seal(nil, nonce, []byte(plaintext), nil)
	out := make([]byte, 0, 3+len(nonce)+len(ciphertextWithTag))
	out = append(out, osCryptPrefixV10...)
	out = append(out, nonce...)
	out = append(out, ciphertextWithTag...)
	return base64.StdEncoding.EncodeToString(out), nil
}

// osCryptCBCStore implements Chromium/Electron Safe Storage on macOS and Linux (PBKDF2-SHA1 + AES-128-CBC + PKCS#7).
// macOS uses the Keychain password with 1003 PBKDF2 iterations (v10 prefix).
// Linux uses 1 PBKDF2 iteration: v10 uses the fixed basic_text password "peanuts" without keyring access, and v11 uses the Secret Service password.
type osCryptCBCStore struct {
	iterations     int
	allowV11       bool
	linuxBasicText bool
	readKeyring    func() (string, error)

	mu           sync.Mutex
	basicTextKey []byte
	keyringKey   []byte
	sealPrefix   string
}

func newDarwinSecretStore(readKeyring func() (string, error)) *osCryptCBCStore {
	return &osCryptCBCStore{
		iterations:  darwinPBKDF2Iterations,
		readKeyring: readKeyring,
		sealPrefix:  osCryptPrefixV10,
	}
}

func newLinuxSecretStore(readKeyring func() (string, error)) *osCryptCBCStore {
	return &osCryptCBCStore{
		iterations:     linuxPBKDF2Iterations,
		allowV11:       true,
		linuxBasicText: true,
		readKeyring:    readKeyring,
	}
}

func deriveOSCryptKey(password string, iterations int) ([]byte, error) {
	return pbkdf2.Key(sha1.New, password, []byte(osCryptPBKDF2Salt), iterations, osCryptCBCKeyLen)
}

func (s *osCryptCBCStore) keyForPrefix(prefix string) ([]byte, error) {
	if s.linuxBasicText && prefix == osCryptPrefixV10 {
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.basicTextKey) == 0 {
			key, err := deriveOSCryptKey(linuxBasicTextPassword, s.iterations)
			if err != nil {
				return nil, err
			}
			s.basicTextKey = key
		}
		return s.basicTextKey, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.keyringKey) > 0 {
		return s.keyringKey, nil
	}
	if s.readKeyring == nil {
		return nil, i18n.Err("err_platform_missing_keyring_reader")
	}
	password, err := s.readKeyring()
	if err != nil {
		return nil, err
	}
	if password == "" {
		return nil, i18n.Err("err_platform_keyring_empty")
	}
	key, err := deriveOSCryptKey(password, s.iterations)
	if err != nil {
		return nil, err
	}
	s.keyringKey = key
	return s.keyringKey, nil
}

func (s *osCryptCBCStore) Decrypt(ciphertextBase64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(ciphertextBase64)
	if err != nil {
		return "", i18n.Err("err_platform_cred_base64")
	}
	if len(raw) < 3+aes.BlockSize {
		return "", i18n.Err("err_platform_cred_format")
	}
	prefix := string(raw[:3])
	validPrefix := prefix == osCryptPrefixV10 || (s.allowV11 && prefix == osCryptPrefixV11)
	if !validPrefix {
		return "", i18n.Err("err_platform_cred_format")
	}
	ciphertext := raw[3:]
	if len(ciphertext)%aes.BlockSize != 0 {
		return "", i18n.Err("err_platform_cred_length")
	}
	key, err := s.keyForPrefix(prefix)
	if err != nil {
		return "", err
	}
	plain, err := decryptAES128CBC(key, ciphertext)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(plain) {
		return "", i18n.Err("err_platform_cred_cbc_utf8")
	}
	if s.allowV11 {
		s.mu.Lock()
		if prefix == osCryptPrefixV11 || s.sealPrefix == "" {
			s.sealPrefix = prefix
		}
		s.mu.Unlock()
	}
	return string(plain), nil
}

func (s *osCryptCBCStore) Encrypt(plaintext string) (string, error) {
	prefix := osCryptPrefixV10
	if s.allowV11 {
		s.mu.Lock()
		if s.sealPrefix != "" {
			prefix = s.sealPrefix
		} else {
			prefix = osCryptPrefixV11
		}
		s.mu.Unlock()
	}
	key, err := s.keyForPrefix(prefix)
	if err != nil {
		return "", err
	}
	ciphertext, err := encryptAES128CBC(key, []byte(plaintext))
	if err != nil {
		return "", err
	}
	out := make([]byte, 0, len(prefix)+len(ciphertext))
	out = append(out, prefix...)
	out = append(out, ciphertext...)
	return base64.StdEncoding.EncodeToString(out), nil
}

func decryptAES128CBC(key, ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, i18n.Err("err_platform_cred_length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ciphertext))
	iv := osCryptCBCIV
	cipher.NewCBCDecrypter(block, iv[:]).CryptBlocks(plain, ciphertext)
	return unpadPKCS7(plain, aes.BlockSize)
}

func encryptAES128CBC(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	padded := padPKCS7(plaintext, aes.BlockSize)
	ciphertext := make([]byte, len(padded))
	iv := osCryptCBCIV
	cipher.NewCBCEncrypter(block, iv[:]).CryptBlocks(ciphertext, padded)
	return ciphertext, nil
}

func padPKCS7(src []byte, blockSize int) []byte {
	padLen := blockSize - (len(src) % blockSize)
	out := make([]byte, len(src)+padLen)
	copy(out, src)
	for i := len(src); i < len(out); i++ {
		out[i] = byte(padLen)
	}
	return out
}

func unpadPKCS7(src []byte, blockSize int) ([]byte, error) {
	if len(src) == 0 || len(src)%blockSize != 0 {
		return nil, i18n.Err("err_platform_cred_cbc")
	}
	padLen := int(src[len(src)-1])
	if padLen < 1 || padLen > blockSize || padLen > len(src) {
		return nil, i18n.Err("err_platform_cred_cbc")
	}
	var bad byte
	for i := len(src) - padLen; i < len(src); i++ {
		bad |= src[i] ^ byte(padLen)
	}
	if bad != 0 {
		return nil, i18n.Err("err_platform_cred_cbc")
	}
	return src[:len(src)-padLen], nil
}

func runKeyringPasswordCommand(timeout time.Duration, name string, args []string, sourceLabel string) (string, error) {
	if timeout <= 0 {
		timeout = keyringCommandTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", i18n.Errf("err_platform_keyring_timeout", i18n.Vars{"Source": sourceLabel})
		}
		if errors.Is(err, exec.ErrNotFound) {
			return "", i18n.Errf("err_platform_keyring_missing_tool", i18n.Vars{"Tool": name, "Source": sourceLabel})
		}
		return "", i18n.Errf("err_platform_keyring_read", i18n.Vars{"Source": sourceLabel})
	}
	password := strings.TrimRight(string(out), "\r\n")
	if password == "" {
		return "", i18n.Errf("err_platform_keyring_not_found", i18n.Vars{"Source": sourceLabel})
	}
	return password, nil
}
