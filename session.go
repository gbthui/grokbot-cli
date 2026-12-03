package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"grokbot/internal/i18n"
	"grokbot/internal/platform"
)

const (
	authClientID              = "KbZUR41cY7W6zRSdpSUJ7I7mLYBKOCmB"
	defaultTokenRefreshLeeway = 5 * time.Minute
	secretsRenameMaxAttempts  = 6
	secretsRenameInitBackoff  = 20 * time.Millisecond
	secretsRenameMaxBackoff   = 200 * time.Millisecond
)

var (
	openSecretStoreFn   = platform.OpenSecretStore
	renameSecretsFileFn = os.Rename
	secretsWriteMu      sync.Mutex
)

type authError struct {
	err error
}

func (e *authError) Error() string { return e.err.Error() }
func (e *authError) Unwrap() error { return e.err }

func isAuthError(err error) bool {
	var target *authError
	return errors.As(err, &target)
}

type Session struct {
	mu           sync.Mutex
	AppDataDir   string
	SecretsPath  string
	AccountID    string
	Secrets      platform.SecretStore
	AccessToken  string
	RefreshToken string
	AccessScope  string
	RefreshScope string
	TeamID       string
	MachineID    string
	Email        string
}

func (s *Session) authSnapshot() (token, teamID, machineID string) {
	if s == nil {
		return "", "", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.AccessToken, s.TeamID, s.MachineID
}

func isHexString(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func splitScopedCiphertext(sealed string) (scope string, payload string, err error) {
	if strings.HasPrefix(sealed, "plaintext:v1:") {
		return "", "", i18n.Err("err_secrets_plaintext")
	}
	const scopedPrefix = "scoped:v1:"
	if !strings.HasPrefix(sealed, scopedPrefix) {
		return "", sealed, nil
	}
	rest := sealed[len(scopedPrefix):]
	sep := strings.IndexByte(rest, ':')
	if sep != 64 || !isHexString(rest[:sep]) || sep+1 >= len(rest) {
		return "", "", i18n.Err("err_secrets_invalid_scope")
	}
	return rest[:sep], rest[sep+1:], nil
}

func unwrapScopedCiphertext(sealed string) (string, error) {
	_, payload, err := splitScopedCiphertext(sealed)
	return payload, err
}

func wrapScopedCiphertext(scope, ciphertextBase64 string) string {
	if len(scope) == 64 && isHexString(scope) {
		return "scoped:v1:" + scope + ":" + ciphertextBase64
	}
	return ciphertextBase64
}

func rawScopePrefix(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil || s == "" {
		return ""
	}
	scope, _, err := splitScopedCiphertext(s)
	if err != nil {
		return ""
	}
	return scope
}

func unseal(store platform.SecretStore, sealed string) (string, error) {
	if store == nil {
		return "", i18n.Err("err_secrets_missing_decryptor")
	}
	payload, err := unwrapScopedCiphertext(sealed)
	if err != nil {
		return "", err
	}
	plain, err := store.Decrypt(payload)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(plain, "\x00sand-local-exec-file-key:v1\x00") {
		return "", i18n.Err("err_secrets_unsupported_file_key")
	}
	return plain, nil
}

func seal(store platform.SecretStore, plain string) (string, error) {
	if store == nil {
		return "", i18n.Err("err_secrets_missing_encryptor")
	}
	return store.Encrypt(plain)
}

func unsealJSONString(store platform.SecretStore, raw json.RawMessage) (string, error) {
	var sealed string
	if err := json.Unmarshal(raw, &sealed); err != nil || sealed == "" {
		return "", i18n.Err("err_secrets_missing_field")
	}
	return unseal(store, sealed)
}

func secretField(src map[string]json.RawMessage, key string) json.RawMessage {
	if src == nil {
		return nil
	}
	if raw, ok := src[key]; ok && len(raw) > 0 && string(bytes.TrimSpace(raw)) != "null" {
		return raw
	}
	return nil
}

func unsealOptionalField(store platform.SecretStore, src map[string]json.RawMessage, key string) (string, error) {
	raw := secretField(src, key)
	if len(raw) == 0 {
		return "", nil
	}
	var sealed string
	if err := json.Unmarshal(raw, &sealed); err != nil || sealed == "" {
		return "", nil
	}
	return unseal(store, sealed)
}

func validateSecretsVersion(secretsRaw map[string]json.RawMessage) error {
	rawVer, ok := secretsRaw["version"]
	if !ok {
		return nil
	}
	var ver float64
	if err := json.Unmarshal(rawVer, &ver); err != nil || ver != 1 {
		return i18n.Err("err_secrets_unsupported_version")
	}
	return nil
}

func parseAccountsRecord(secretsRaw map[string]json.RawMessage) (present bool, accountsRaw map[string]json.RawMessage, activeID string, accountsMap map[string]map[string]json.RawMessage, err error) {
	rawAccounts, ok := secretsRaw["cursor-accounts"]
	if !ok {
		return false, nil, "", nil, nil
	}
	trimmed := bytes.TrimSpace(rawAccounts)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return false, nil, "", nil, nil
	}
	var accountsJSONStr string
	if err := json.Unmarshal(trimmed, &accountsJSONStr); err != nil || strings.TrimSpace(accountsJSONStr) == "" {
		return true, nil, "", nil, i18n.Err("err_secrets_parse_accounts")
	}
	if err := json.Unmarshal([]byte(accountsJSONStr), &accountsRaw); err != nil || accountsRaw == nil {
		return true, nil, "", nil, i18n.Err("err_secrets_parse_accounts")
	}
	if rawActive := bytes.TrimSpace(accountsRaw["active"]); len(rawActive) > 0 && string(rawActive) != "null" {
		if err := json.Unmarshal(rawActive, &activeID); err != nil {
			return true, nil, "", nil, i18n.Err("err_secrets_parse_accounts")
		}
	}
	if rawMap := bytes.TrimSpace(accountsRaw["accounts"]); len(rawMap) > 0 && string(rawMap) != "null" {
		if err := json.Unmarshal(rawMap, &accountsMap); err != nil {
			return true, nil, "", nil, i18n.Err("err_secrets_parse_accounts")
		}
	}
	return true, accountsRaw, activeID, accountsMap, nil
}

func loadSession(cfg Config) (*Session, error) {
	appData, err := resolveAppDataDir(cfg)
	if err != nil {
		return nil, err
	}
	secretsPath := filepath.Join(appData, "sand-secrets.json")
	rawBytes, err := os.ReadFile(secretsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, i18n.Err("err_secrets_not_found")
		}
		return nil, i18n.Wrapf("err_secrets_read", i18n.Vars{"Err": err}, err)
	}

	var secretsRaw map[string]json.RawMessage
	if err := json.Unmarshal(rawBytes, &secretsRaw); err != nil || secretsRaw == nil {
		return nil, i18n.Err("err_secrets_invalid_format")
	}
	if err := validateSecretsVersion(secretsRaw); err != nil {
		return nil, err
	}

	hasAccounts, _, activeID, accountsMap, err := parseAccountsRecord(secretsRaw)
	if err != nil {
		return nil, err
	}

	accountSource := secretsRaw
	if hasAccounts {
		if activeID == "" || accountsMap == nil || accountsMap[activeID] == nil {
			return nil, i18n.Err("err_secrets_no_active_account")
		}
		accountSource = accountsMap[activeID]
	}

	rawAccess := secretField(accountSource, "cursor-access-token")
	if len(rawAccess) == 0 {
		return nil, i18n.Err("err_secrets_no_active_account")
	}

	store, err := openSecretStoreFn(appData)
	if err != nil {
		return nil, err
	}

	accessToken, err := unsealJSONString(store, rawAccess)
	if err != nil {
		return nil, err
	}
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" {
		return nil, i18n.Err("err_secrets_no_active_account")
	}
	rawRefresh := secretField(accountSource, "cursor-refresh-token")
	refreshToken, err := unsealOptionalField(store, accountSource, "cursor-refresh-token")
	if err != nil {
		return nil, err
	}
	teamID, err := unsealOptionalField(store, accountSource, "cursor-selected-team-id")
	if err != nil {
		return nil, err
	}
	machineID, err := unsealOptionalField(store, secretsRaw, "cursor-machine-id")
	if err != nil {
		return nil, err
	}

	sess := &Session{
		AppDataDir:   appData,
		SecretsPath:  secretsPath,
		AccountID:    activeID,
		Secrets:      store,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		AccessScope:  rawScopePrefix(rawAccess),
		RefreshScope: rawScopePrefix(rawRefresh),
		TeamID:       strings.TrimSpace(teamID),
		MachineID:    strings.TrimSpace(machineID),
	}

	if profileStr, pErr := unsealOptionalField(store, accountSource, "cursor-account-profile"); pErr == nil && profileStr != "" {
		var profile struct {
			Email string `json:"email"`
		}
		if json.Unmarshal([]byte(profileStr), &profile) == nil {
			sess.Email = profile.Email
		}
	}
	return sess, nil
}

func mergeSessionTokensOnDisk(sess *Session, sealedAccess, sealedRefresh string) ([]byte, error) {
	// Merge against the latest file on disk to avoid overwriting concurrent desktop app changes or corrupting newer formats.
	latestBytes, err := os.ReadFile(sess.SecretsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, i18n.Err("err_secrets_writeback_missing")
		}
		return nil, i18n.Wrapf("err_secrets_writeback_read", i18n.Vars{"Err": err}, err)
	}
	var secretsRaw map[string]json.RawMessage
	if err := json.Unmarshal(latestBytes, &secretsRaw); err != nil || secretsRaw == nil {
		return nil, i18n.Err("err_secrets_writeback_format")
	}
	if err := validateSecretsVersion(secretsRaw); err != nil {
		return nil, err
	}
	hasAccounts, accountsRaw, latestActive, accountsMap, err := parseAccountsRecord(secretsRaw)
	if err != nil {
		return nil, err
	}

	marshalScoped := func(scope, sealed string) json.RawMessage {
		raw, _ := json.Marshal(wrapScopedCiphertext(scope, sealed))
		return raw
	}
	writeScopedTokens := func(dst map[string]json.RawMessage) {
		accScope := firstNonEmpty(rawScopePrefix(dst["cursor-access-token"]), sess.AccessScope)
		dst["cursor-access-token"] = marshalScoped(accScope, sealedAccess)
		if sealedRefresh != "" {
			refScope := firstNonEmpty(rawScopePrefix(dst["cursor-refresh-token"]), sess.RefreshScope, accScope)
			dst["cursor-refresh-token"] = marshalScoped(refScope, sealedRefresh)
		}
	}

	if sess.AccountID != "" {
		if !hasAccounts || accountsMap == nil || accountsMap[sess.AccountID] == nil {
			return nil, i18n.Err("err_secrets_writeback_account_removed")
		}
		account := accountsMap[sess.AccountID]
		writeScopedTokens(account)
		rawAccountsMap, mErr := json.Marshal(accountsMap)
		if mErr != nil {
			return nil, mErr
		}
		accountsRaw["accounts"] = rawAccountsMap
		innerBytes, mErr := json.Marshal(accountsRaw)
		if mErr != nil {
			return nil, mErr
		}
		innerQuoted, mErr := json.Marshal(string(innerBytes))
		if mErr != nil {
			return nil, mErr
		}
		secretsRaw["cursor-accounts"] = innerQuoted
		if latestActive == sess.AccountID {
			delete(secretsRaw, "cursor-access-token")
			if sealedRefresh != "" {
				delete(secretsRaw, "cursor-refresh-token")
			}
		}
	} else {
		if hasAccounts {
			return nil, i18n.Err("err_secrets_writeback_multi_account")
		}
		writeScopedTokens(secretsRaw)
	}

	return json.Marshal(secretsRaw)
}

func writeSessionTokens(ctx context.Context, sess *Session, accessToken, refreshToken string) error {
	secretsWriteMu.Lock()
	defer secretsWriteMu.Unlock()

	if sess == nil || strings.TrimSpace(sess.SecretsPath) == "" {
		return i18n.Err("err_secrets_missing_path")
	}

	sealedAccess, err := seal(sess.Secrets, accessToken)
	if err != nil {
		return err
	}

	var sealedRefresh string
	if refreshToken != "" {
		var rErr error
		sealedRefresh, rErr = seal(sess.Secrets, refreshToken)
		if rErr != nil {
			return rErr
		}
	}

	var renameErr error
	backoff := secretsRenameInitBackoff
	for attempt := range secretsRenameMaxAttempts {
		outerBytes, mErr := mergeSessionTokensOnDisk(sess, sealedAccess, sealedRefresh)
		if mErr != nil {
			return mErr
		}

		dir := filepath.Dir(sess.SecretsPath)
		tmpFile, cErr := os.CreateTemp(dir, "sand-secrets.*.tmp")
		if cErr != nil {
			return cErr
		}
		tempPath := tmpFile.Name()
		_ = tmpFile.Chmod(0o600)
		if _, wErr := tmpFile.Write(outerBytes); wErr != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tempPath)
			return wErr
		}
		if closeErr := tmpFile.Close(); closeErr != nil {
			_ = os.Remove(tempPath)
			return closeErr
		}

		renameErr = renameSecretsFileFn(tempPath, sess.SecretsPath)
		if renameErr == nil {
			return nil
		}
		_ = os.Remove(tempPath)
		if attempt+1 < secretsRenameMaxAttempts {
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return fmt.Errorf("%w: %w", ctx.Err(), renameErr)
			case <-timer.C:
			}
			backoff = min(backoff*2, secretsRenameMaxBackoff)
		}
	}
	return renameErr
}

func jwtPayload(token string) ([]byte, bool) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil, false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		// Accept padded base64url as well.
		decoded, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil, false
		}
	}
	return decoded, true
}

func jwtExpSeconds(token string) (int64, bool) {
	decoded, ok := jwtPayload(token)
	if !ok {
		return 0, false
	}
	var payload struct {
		Exp *float64 `json:"exp"`
	}
	if err := json.Unmarshal(decoded, &payload); err != nil || payload.Exp == nil {
		return 0, false
	}
	return int64(*payload.Exp), true
}

func jwtSubject(token string) string {
	decoded, ok := jwtPayload(token)
	if !ok {
		return ""
	}
	var payload struct {
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return ""
	}
	return strings.TrimSpace(payload.Sub)
}

func isTokenFresh(token string, leeway time.Duration) bool {
	exp, ok := jwtExpSeconds(token)
	if !ok {
		return true
	}
	return exp*1000 > time.Now().UnixMilli()+leeway.Milliseconds()
}

func tryReloadFreshSessionFromDisk(cfg Config, prev *Session, requireNewAccess bool) bool {
	if prev == nil || prev.AppDataDir == "" {
		return false
	}
	cfgCopy := cfg
	cfgCopy.AppDataDir = prev.AppDataDir
	fresh, err := loadSession(cfgCopy)
	if err != nil || fresh == nil || fresh.AccessToken == "" {
		return false
	}
	if fresh.AccountID != prev.AccountID {
		return false
	}
	if prev.AccountID == "" {
		prevSub := jwtSubject(prev.AccessToken)
		freshSub := jwtSubject(fresh.AccessToken)
		if prevSub != "" && freshSub != "" && prevSub != freshSub {
			return false
		}
		if prev.Email != "" && fresh.Email != "" && !strings.EqualFold(prev.Email, fresh.Email) {
			return false
		}
	}
	if !isTokenFresh(fresh.AccessToken, 60*time.Second) {
		return false
	}
	if requireNewAccess && fresh.AccessToken == prev.AccessToken {
		return false
	}
	reloadedNew := fresh.AccessToken != prev.AccessToken || fresh.TeamID != prev.TeamID
	prev.AccountID = fresh.AccountID
	prev.Secrets = fresh.Secrets
	prev.AccessToken = fresh.AccessToken
	prev.AccessScope = fresh.AccessScope
	prev.RefreshToken = fresh.RefreshToken
	prev.RefreshScope = fresh.RefreshScope
	prev.TeamID = fresh.TeamID
	if fresh.MachineID != "" {
		prev.MachineID = fresh.MachineID
	}
	if fresh.Email != "" {
		prev.Email = fresh.Email
	}
	if reloadedNew {
		obsDebug("auth", "reloaded fresher credentials from local desktop storage")
	}
	return true
}

func ensureFreshSession(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session) error {
	if sess == nil {
		return i18n.Err("err_session_missing")
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if isTokenFresh(sess.AccessToken, defaultTokenRefreshLeeway) {
		return nil
	}
	obsDebug("auth", "access token expiring soon, refreshing", slog.Int64("leewaySec", int64(defaultTokenRefreshLeeway.Seconds())))
	if err := refreshSessionLocked(ctx, cfg, backendClient, sess, false); err != nil {
		return &authError{err: err}
	}
	return nil
}

func refreshOnUnauthorized(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, failedToken string) error {
	if sess == nil {
		return &authError{err: i18n.Err("err_session_expired")}
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.AccessToken != "" && sess.AccessToken != failedToken {
		return nil
	}
	if err := refreshSessionLocked(ctx, cfg, backendClient, sess, true); err != nil {
		return &authError{err: err}
	}
	return nil
}

func refreshSessionLocked(ctx context.Context, cfg Config, backendClient *http.Client, sess *Session, requireNewAccess bool) error {
	if strings.HasPrefix(sess.RefreshToken, "dpop:v1:") {
		if tryReloadFreshSessionFromDisk(cfg, sess, requireNewAccess) {
			return nil
		}
		return i18n.Err("err_session_dpop")
	}
	if strings.TrimSpace(sess.RefreshToken) == "" {
		if tryReloadFreshSessionFromDisk(cfg, sess, requireNewAccess) {
			return nil
		}
		return i18n.Err("err_session_no_refresh_token")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	payloadBytes, _ := json.Marshal(map[string]string{
		"client_id":     authClientID,
		"grant_type":    "refresh_token",
		"refresh_token": sess.RefreshToken,
	})
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.BackendURL+"/oauth/token", bytes.NewReader(payloadBytes))
	if err != nil {
		return wrapSanitizedErr("", err)
	}
	applyBackendClientHeaders(req.Header, sess.AppDataDir, sess.MachineID)
	req.Header.Set("Content-Type", "application/json")

	started := time.Now()
	resp, err := backendClient.Do(req)
	if err != nil {
		obsDebugErr("auth", "token refresh request failed", err, slog.Int64("durationMs", time.Since(started).Milliseconds()))
		return wrapSanitizedErr(i18n.T("err_refresh_request_prefix"), err)
	}
	defer resp.Body.Close()

	bodyBytes, readErr := readBoundedBody(resp.Body, maxHTTPBodyBytes)
	if readErr != nil {
		return wrapSanitizedErr(i18n.T("err_refresh_read_prefix"), readErr)
	}
	obsDebug("auth", "token refresh request completed",
		slog.Int("status", resp.StatusCode),
		slog.Int("respBytes", len(bodyBytes)),
		slog.Int64("durationMs", time.Since(started).Milliseconds()),
	)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if tryReloadFreshSessionFromDisk(cfg, sess, requireNewAccess) {
			return nil
		}
		return i18n.Errf("err_refresh_http_failed", i18n.Vars{"Status": resp.StatusCode})
	}

	var body struct {
		AccessToken      string `json:"access_token"`
		AccessTokenCamel string `json:"accessToken"`
		RefreshToken     string `json:"refresh_token"`
		RefreshCamel     string `json:"refreshToken"`
		ShouldLogout     bool   `json:"shouldLogout"`
	}
	if err := json.Unmarshal(bodyBytes, &body); err != nil {
		if tryReloadFreshSessionFromDisk(cfg, sess, requireNewAccess) {
			return nil
		}
		return i18n.Err("err_refresh_invalid_response")
	}
	if body.ShouldLogout {
		if tryReloadFreshSessionFromDisk(cfg, sess, true) {
			return nil
		}
		return i18n.Err("err_refresh_revoked")
	}
	accessToken := firstNonEmpty(body.AccessToken, body.AccessTokenCamel)
	refreshToken := firstNonEmpty(body.RefreshToken, body.RefreshCamel)
	if accessToken == "" {
		if tryReloadFreshSessionFromDisk(cfg, sess, requireNewAccess) {
			return nil
		}
		return i18n.Err("err_refresh_missing_access")
	}

	sess.AccessToken = accessToken
	if refreshToken != "" {
		sess.RefreshToken = refreshToken
	}
	// The server already rotated the tokens; use WithoutCancel so an outer command timeout does not skip persisting them.
	if err := writeSessionTokens(context.WithoutCancel(ctx), sess, sess.AccessToken, sess.RefreshToken); err != nil {
		obsWarn("auth", "failed to write refreshed tokens to local store; effective for this command only", obsErr(err))
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
