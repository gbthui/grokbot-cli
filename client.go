package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"grokbot/internal/i18n"
)

const (
	connectService              = "aiserver.v1.GrokBotService"
	defaultClientVersion        = "1.6.0"
	maxHTTPBodyBytes      int64 = 64 * 1024 * 1024
	maxConnectFrameLen          = 32 * 1024 * 1024
	backendWatchInitStall       = 60 * time.Second
	backendWatchLiveStall       = 35 * time.Second
)

func readBoundedBody(r io.Reader, limitBytes int64) ([]byte, error) {
	if limitBytes <= 0 {
		limitBytes = maxHTTPBodyBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, limitBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limitBytes {
		return nil, i18n.Errn("err_response_too_large", limitBytes, i18n.Vars{"Limit": limitBytes})
	}
	return data, nil
}

var unsafeCommands = map[string]bool{
	"resetForeverBox":                true,
	"clearBoxStoreNow":               true,
	"deleteAgent":                    true,
	"deleteAgents":                   true,
	"updateHostNow":                  true,
	"updateForeverBox":               true,
	"setHostSettings":                true,
	"connectChannel":                 true,
	"disconnectChannel":              true,
	"refreshChannel":                 true,
	"submitSecret":                   true,
	"storeSecret":                    true,
	"setBoxSecrets":                  true,
	"carryBoxSecretsToBot":           true,
	"revealBoxCardSecrets":           true,
	"getCloudAgentAppSecrets":        true,
	"getAutomationWebhookCredential": true,
	"requestWebAuthnCeremony":        true,
}

var unsafeReadBackendMethods = map[string]bool{
	"ListGrokBotUserFormVaultEntries": true,
	"ListSandSetupManifests":          true,
}

func isSafeReadOnlyBackendMethod(method string) bool {
	if strings.HasPrefix(method, "Admin") || strings.HasSuffix(method, "Internal") || unsafeReadBackendMethods[method] {
		return false
	}
	for _, prefix := range []string{"Get", "List", "Read", "Search", "Browse", "Has"} {
		if strings.HasPrefix(method, prefix) {
			return true
		}
	}
	return method == "ResolveGrokBotAttachmentReads" || method == "ResolveGrokBotAgentFileReads"
}

type BoxInfo struct {
	GatewayURL       string `json:"gatewayUrl"`
	GatewayToken     string `json:"gatewayToken"`
	NetworkToken     string `json:"networkToken"`
	GatewayPortToken string `json:"gatewayPortToken"`
	RunState         any    `json:"runState"`
	Cluster          string `json:"cluster"`
	PodID            string `json:"podId"`
}

type PublicBoxInfo struct {
	Host            string `json:"host"`
	RunState        any    `json:"runState"`
	Cluster         string `json:"cluster"`
	PodID           string `json:"podId"`
	HasGatewayToken bool   `json:"hasGatewayToken"`
	HasNetworkToken bool   `json:"hasNetworkToken"`
}

func clientVersion(appDataDir string) string {
	raw, err := os.ReadFile(filepath.Join(appDataDir, "desktop-status.json"))
	if err == nil {
		var status struct {
			AppVersion string `json:"appVersion"`
		}
		if json.Unmarshal(raw, &status) == nil && strings.TrimSpace(status.AppVersion) != "" {
			return strings.TrimSpace(status.AppVersion)
		}
	}
	return defaultClientVersion
}

// cursorChecksum matches the desktop app's obfuscated timestamp algorithm byte-for-byte.
func cursorChecksum(machineID string) string {
	t := int32(time.Now().UnixMilli() / 1_000_000)
	b := [6]byte{
		byte((t >> 8) & 0xff),
		byte(t & 0xff),
		byte((t >> 24) & 0xff),
		byte((t >> 16) & 0xff),
		byte((t >> 8) & 0xff),
		byte(t & 0xff),
	}
	state := byte(165)
	for i := range len(b) {
		mixed := byte((int(b[i]^state) + (i % 256)) & 0xff)
		b[i] = mixed
		state = mixed
	}
	return base64.RawURLEncoding.EncodeToString(b[:]) + machineID
}

func applyBackendClientHeaders(h http.Header, appDataDir, machineID string) {
	version := clientVersion(appDataDir)
	h.Set("User-Agent", fmt.Sprintf("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Sand/%s Safari/537.36", version))
	h.Set("x-cursor-client-type", "sand")
	h.Set("x-cursor-client-version", version)
	h.Set("x-sand-box-namespace", "prod")
	h.Set("x-cursor-client-os", "win32")
	h.Set("x-cursor-client-source", "sand-desktop")
	h.Set("x-cursor-checksum", cursorChecksum(machineID))
	h.Set("x-ghost-mode", "true")
}

func applyBackendHeadersWithToken(h http.Header, appDataDir, token, teamID, machineID string) {
	applyBackendClientHeaders(h, appDataDir, machineID)
	h.Set("Authorization", "Bearer "+token)
	if teamID != "" {
		h.Set("x-cursor-team-id", teamID)
	}
}

func extractWireRefusal(resp map[string]any) (string, bool) {
	if resp == nil {
		return "", false
	}
	raw, ok := resp["refusal"]
	if !ok || raw == nil {
		return "", false
	}
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		upper := strings.ToUpper(s)
		if s == "" || upper == "UNSPECIFIED" || strings.HasSuffix(upper, "_UNSPECIFIED") {
			return "", false
		}
		return sanitizeTextURLs(s), true
	case map[string]any:
		if len(v) == 0 {
			return "", false
		}
		for _, key := range []string{"message", "detail", "reason", "description", "code"} {
			if s := strings.TrimSpace(strVal(v[key])); s != "" {
				upper := strings.ToUpper(s)
				if upper != "UNSPECIFIED" && !strings.HasSuffix(upper, "_UNSPECIFIED") {
					return sanitizeTextURLs(s), true
				}
			}
		}
		if codeNum := intVal(v["code"]); codeNum != 0 {
			return i18n.Tf("err_error_code", i18n.Vars{"Code": codeNum}), true
		}
		return i18n.T("err_server_refused"), true
	default:
		if codeNum := intVal(v); codeNum != 0 {
			return i18n.Tf("err_error_code", i18n.Vars{"Code": codeNum}), true
		}
	}
	return "", false
}

func connectError(body map[string]any, status int) string {
	if body != nil {
		msg := ""
		if m, ok := body["message"].(string); ok {
			msg = m
		} else if raw, err := json.Marshal(body); err == nil {
			msg = string(raw)
		}
		code := fmt.Sprintf("HTTP %d", status)
		if c, ok := body["code"].(string); ok && c != "" {
			code = c
		}
		detail := ""
		if details, ok := body["details"].([]any); ok {
			for _, item := range details {
				m, _ := item.(map[string]any)
				dbg, _ := m["debug"].(map[string]any)
				inner, _ := dbg["details"].(map[string]any)
				if d, ok := inner["detail"].(string); ok && strings.TrimSpace(d) != "" {
					detail = strings.TrimSpace(d)
					break
				}
			}
		}
		if detail != "" {
			return sanitizeTextURLs(i18n.Tf("err_colon_prefix", i18n.Vars{"Prefix": fmt.Sprintf("%s: %s", code, msg)}) + detail)
		}
		return sanitizeTextURLs(fmt.Sprintf("%s: %s", code, msg))
	}
	return fmt.Sprintf("HTTP %d", status)
}

func doBackendJSONCall(ctx context.Context, cfg Config, client *http.Client, sess *Session, method string, payload any, timeout time.Duration, errPrefix string, extraAttrs ...slog.Attr) (map[string]any, []byte, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	endpoint := fmt.Sprintf("%s/%s/%s", cfg.BackendURL, connectService, method)

	for attempt := range 2 {
		started := time.Now()
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		token, teamID, machineID := sess.authSnapshot()
		req, rErr := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if rErr != nil {
			cancel()
			return nil, nil, wrapSanitizedErr("", rErr)
		}
		applyBackendHeadersWithToken(req.Header, sess.AppDataDir, token, teamID, machineID)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("connect-protocol-version", "1")
		req.Header.Set("Accept", "application/json")
		reqID, _ := randomUUID()
		if reqID != "" {
			req.Header.Set("x-request-id", reqID)
		}

		resp, doErr := client.Do(req)
		if doErr != nil {
			cancel()
			attrs := append([]slog.Attr{
				slog.String("method", method),
				slog.Int("reqBytes", len(bodyBytes)),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
				slog.String("reqId", reqID),
			}, extraAttrs...)
			obsDebugErr("backend", "backend request failed", doErr, attrs...)
			if errPrefix != "" {
				return nil, nil, wrapSanitizedErr(i18n.Tf("err_colon_prefix", i18n.Vars{"Prefix": errPrefix}), doErr)
			}
			return nil, nil, wrapSanitizedErr(i18n.Tf("err_request_failed_prefix", i18n.Vars{"Target": method}), doErr)
		}
		respBytes, readErr := readBoundedBody(resp.Body, maxHTTPBodyBytes)
		resp.Body.Close()
		cancel()
		if readErr != nil {
			obsDebugErr("backend", "failed to read backend response", readErr,
				slog.String("method", method),
				slog.Int("status", resp.StatusCode),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
				slog.String("reqId", reqID),
			)
			if errPrefix != "" {
				return nil, nil, wrapSanitizedErr(i18n.Tf("err_prefix_read_response", i18n.Vars{"Prefix": errPrefix}), readErr)
			}
			return nil, nil, wrapSanitizedErr(i18n.Tf("err_read_response_prefix", i18n.Vars{"Target": method}), readErr)
		}
		if obsDebugEnabled() {
			traceID := firstNonEmpty(resp.Header.Get("x-request-id"), resp.Header.Get("x-cursor-request-id"), reqID)
			attrs := append([]slog.Attr{
				slog.String("method", method),
				slog.Int("status", resp.StatusCode),
				slog.Int("reqBytes", len(bodyBytes)),
				slog.Int("respBytes", len(respBytes)),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
				slog.String("reqId", traceID),
			}, extraAttrs...)
			obsDebug("backend", "backend request completed", attrs...)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			obsDebug("auth", "backend returned HTTP 401, refreshing token to retry", slog.String("method", method))
			if refErr := refreshOnUnauthorized(ctx, cfg, client, sess, token); refErr != nil {
				return nil, nil, refErr
			}
			continue
		}
		var parsed map[string]any
		if len(respBytes) > 0 {
			_ = json.Unmarshal(respBytes, &parsed)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			var statusErr error
			if errPrefix != "" {
				statusErr = errors.New(i18n.Tf("err_colon_prefix", i18n.Vars{"Prefix": errPrefix}) + connectError(parsed, resp.StatusCode))
			} else {
				statusErr = i18n.Errf("err_target_failed_detail", i18n.Vars{"Target": method, "Detail": connectError(parsed, resp.StatusCode)})
			}
			if resp.StatusCode == http.StatusUnauthorized {
				return nil, nil, &authError{err: statusErr}
			}
			return nil, nil, statusErr
		}
		if parsed == nil {
			parsed = map[string]any{}
		}
		return parsed, respBytes, nil
	}
	return nil, nil, i18n.Errf("err_request_failed_simple", i18n.Vars{"Target": method})
}

func backendCall(ctx context.Context, cfg Config, client *http.Client, sess *Session, method string, payload any) (map[string]any, error) {
	parsed, _, err := doBackendJSONCall(ctx, cfg, client, sess, method, payload, 30*time.Second, "")
	return parsed, err
}

func isHibernatedRunState(v any) bool {
	if intVal(v) == 2 {
		return true
	}
	s := strings.ToUpper(strings.TrimSpace(strVal(v)))
	return strings.Contains(s, "HIBERNATED") || strings.Contains(s, "ASLEEP")
}

func ensureBoxWithWake(ctx context.Context, cfg Config, client *http.Client, sess *Session, wake bool) (*BoxInfo, error) {
	timeout := 90 * time.Second
	if !wake {
		timeout = 20 * time.Second
	}
	parsed, respBytes, err := doBackendJSONCall(ctx, cfg, client, sess, "EnsureSandBox", map[string]any{
		"wake":              wake,
		"supportsAsleepBox": true,
	}, timeout, i18n.T("err_connect_host_prefix"), slog.Bool("wake", wake))
	if err != nil {
		return nil, err
	}
	if strVal(parsed["message"]) != "" && strVal(parsed["code"]) != "" {
		return nil, i18n.Errf("err_host_connect_detail", i18n.Vars{"Detail": connectError(parsed, http.StatusOK)})
	}

	var box BoxInfo
	if err := json.Unmarshal(respBytes, &box); err != nil {
		if !wake {
			return nil, nil
		}
		return nil, i18n.Err("err_missing_gateway_url")
	}
	if !wake && (isHibernatedRunState(box.RunState) || strings.TrimSpace(box.GatewayURL) == "") {
		return nil, nil
	}
	if strings.TrimSpace(box.GatewayURL) == "" {
		return nil, i18n.Err("err_missing_gateway_url")
	}
	return &box, nil
}

func joinGatewayURL(baseStr, pathname string) (string, error) {
	u, err := url.Parse(baseStr)
	if err != nil {
		return "", wrapSanitizedErr("", err)
	}
	u.Path = strings.TrimRight(u.Path, "/") + pathname
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func applyGatewayAuthHeaders(h http.Header, box *BoxInfo, withAuth bool) {
	if withAuth && box.GatewayToken != "" {
		h.Set("Authorization", "Bearer "+box.GatewayToken)
		h.Set("x-sand-gateway-token", box.GatewayToken)
	}
	if box.NetworkToken != "" {
		h.Set("x-anyrun-network-token", box.NetworkToken)
	}
	if box.GatewayPortToken != "" {
		h.Set("x-anyrun-port-token", box.GatewayPortToken)
	}
}

func gatewayRequest(ctx context.Context, client *http.Client, box *BoxInfo, method, pathname string, payload any, hasPayload bool) (any, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	targetURL, err := joinGatewayURL(box.GatewayURL, pathname)
	if err != nil {
		return nil, err
	}

	var bodyReader io.Reader
	var reqBytes int
	if hasPayload {
		b, mErr := json.Marshal(payload)
		if mErr != nil {
			return nil, mErr
		}
		reqBytes = len(b)
		bodyReader = bytes.NewReader(b)
	}

	started := time.Now()
	req, err := http.NewRequestWithContext(reqCtx, method, targetURL, bodyReader)
	if err != nil {
		return nil, wrapSanitizedErr("", err)
	}
	req.Header.Set("Accept", "application/json")
	applyGatewayAuthHeaders(req.Header, box, pathname != "/health")
	if hasPayload {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		if obsDebugEnabled() {
			obsDebugErr("gateway", "gateway request failed", err,
				slog.String("method", method),
				slog.String("path", pathname),
				slog.String("url", sanitizeURLForLog(targetURL)),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
			)
		}
		return nil, wrapSanitizedErr(i18n.Tf("err_request_failed_prefix", i18n.Vars{"Target": pathname}), err)
	}
	defer resp.Body.Close()

	respBytes, readErr := readBoundedBody(resp.Body, maxHTTPBodyBytes)
	if readErr != nil {
		return nil, wrapSanitizedErr(i18n.Tf("err_read_response_prefix", i18n.Vars{"Target": pathname}), readErr)
	}
	obsDebug("gateway", "gateway request completed",
		slog.String("method", method),
		slog.String("path", pathname),
		slog.Int("status", resp.StatusCode),
		slog.Int("reqBytes", reqBytes),
		slog.Int("respBytes", len(respBytes)),
		slog.Int64("durationMs", time.Since(started).Milliseconds()),
	)
	var parsed any
	if len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			parsed = string(respBytes)
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var detail string
		switch v := parsed.(type) {
		case string:
			detail = truncateRunes(sanitizeTextURLs(strings.TrimSpace(v)), 400)
		case map[string]any:
			detail = connectError(v, resp.StatusCode)
		default:
			detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, i18n.Errf("err_target_failed_detail", i18n.Vars{"Target": pathname, "Detail": detail})
	}
	return parsed, nil
}

func gatewayCall(ctx context.Context, client *http.Client, box *BoxInfo, command string, payload any, allowUnsafe bool) (any, error) {
	if unsafeCommands[command] && !allowUnsafe {
		return nil, i18n.Errf("err_call_unsafe_gateway", i18n.Vars{"Name": command})
	}
	if payload == nil {
		payload = map[string]any{}
	}
	return gatewayRequest(ctx, client, box, http.MethodPost, "/api/"+command, payload, true)
}

func publicBox(box *BoxInfo) PublicBoxInfo {
	host := box.GatewayURL
	if u, err := url.Parse(box.GatewayURL); err == nil && u.Host != "" {
		host = u.Host
	} else if err != nil {
		host = i18n.T("box_invalid_host")
	}
	return PublicBoxInfo{
		Host:            host,
		RunState:        box.RunState,
		Cluster:         box.Cluster,
		PodID:           box.PodID,
		HasGatewayToken: box.GatewayToken != "",
		HasNetworkToken: box.NetworkToken != "",
	}
}

// classifySendDelivery inspects GrokBotUserMessageDelivery for an immediate result:
// ACCEPTED_BOX, ACCEPTED_TEMPORAL, DELIVERED_*, and DUPLICATE skip GetGrokBotSendStatus polling;
// UNSPECIFIED (0 or omitted) triggers status polling, and unrecognized non-zero values map to "unknown".
func classifySendDelivery(sendResult map[string]any) string {
	if _, refused := extractWireRefusal(sendResult); refused {
		return "refused"
	}
	if dispatched, ok := sendResult["dispatched"].(bool); ok && !dispatched {
		return "refused"
	}
	rawVal, hasDelivery := sendResult["delivery"]
	if !hasDelivery || rawVal == nil {
		return "unspecified"
	}
	if code, ok := parseInt64(rawVal); ok {
		switch code {
		case 0:
			return "unspecified"
		case 1, 2, 3:
			return "accepted"
		case 4:
			return "refused"
		default:
			return "unknown"
		}
	}
	trimmed := strings.TrimSpace(strVal(rawVal))
	if trimmed == "" {
		return "unspecified"
	}
	raw := strings.ToUpper(trimmed)
	if raw == "UNSPECIFIED" || strings.HasSuffix(raw, "_UNSPECIFIED") {
		return "unspecified"
	}
	switch {
	case strings.Contains(raw, "REFUSED"),
		strings.Contains(raw, "REJECTED"),
		strings.Contains(raw, "FORBIDDEN"),
		strings.Contains(raw, "INVALID_TARGET"),
		strings.Contains(raw, "TARGET_NOT_FOUND"):
		return "refused"
	case strings.Contains(raw, "ACCEPTED"),
		strings.Contains(raw, "DELIVERED"),
		strings.Contains(raw, "DUPLICATE"):
		return "accepted"
	default:
		return "unknown"
	}
}

func sendStatusName(status any) string {
	if status == nil {
		return "unknown"
	}
	if code, ok := parseInt64(status); ok {
		switch code {
		case 1:
			return "missing"
		case 2:
			return "accepted"
		case 3:
			return "rejected"
		case 4:
			return "pending"
		default:
			return "unknown"
		}
	}
	trimmed := strings.TrimSpace(strVal(status))
	if trimmed == "" {
		return "unknown"
	}
	name := strings.ToUpper(trimmed)
	switch {
	case strings.Contains(name, "REJECTED"):
		return "rejected"
	case strings.Contains(name, "ACCEPTED"):
		return "accepted"
	case strings.Contains(name, "PENDING"):
		return "pending"
	case strings.Contains(name, "NOT_FOUND"):
		return "missing"
	default:
		return "unknown"
	}
}

// waitForAcceptance is called only when SendGrokBotUserMessage does not return a definite delivery status.
// It polls with the desktop app's 1s -> 2s -> 4s exponential backoff (factor 2, 20s total cap).
func waitForAcceptance(ctx context.Context, cfg Config, client *http.Client, sess *Session, agentID, messageID string) (string, map[string]any, error) {
	started := time.Now()
	backoff := 1 * time.Second
	const maxBackoff = 4 * time.Second
	var last map[string]any
	for time.Since(started) < 20*time.Second {
		res, err := backendCall(ctx, cfg, client, sess, "GetGrokBotSendStatus", map[string]any{
			"agentId":   agentID,
			"messageId": messageID,
		})
		if err != nil {
			return "", nil, err
		}
		last = res
		name := sendStatusName(last["status"])
		if name == "accepted" || name == "rejected" || name == "unknown" {
			return name, last, nil
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return sendStatusName(last["status"]), last, ctx.Err()
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
	var statusVal any
	if last != nil {
		statusVal = last["status"]
	}
	return sendStatusName(statusVal), last, nil
}

// classifyAgentMessageDelivery parses SendGrokBotAgentMessageResponse.delivery (enum names and numeric values 1..8).
func classifyAgentMessageDelivery(sendResult map[string]any) (string, string) {
	if sendResult == nil {
		return "unspecified", "UNSPECIFIED"
	}
	rawVal := sendResult["delivery"]
	switch intVal(rawVal) {
	case 1:
		return "delivered", "DELIVERED_TEMPORAL"
	case 2:
		return "delivered", "DELIVERED_BOX"
	case 3:
		return "delivered", "DUPLICATE"
	case 4:
		return "refused", "TARGET_NOT_FOUND"
	case 5:
		return "refused", "FORBIDDEN"
	case 6:
		return "refused", "BOX_UNREACHABLE"
	case 7:
		return "refused", "TEMPORAL_UNAVAILABLE"
	case 8:
		return "refused", "INVALID_TARGET"
	}
	raw := strings.ToUpper(strings.TrimSpace(fmt.Sprint(rawVal)))
	raw = strings.TrimPrefix(raw, "GROK_BOT_AGENT_MESSAGE_DELIVERY_")
	switch {
	case strings.Contains(raw, "DELIVERED"), strings.Contains(raw, "DUPLICATE"):
		return "delivered", raw
	case strings.Contains(raw, "NOT_FOUND"),
		strings.Contains(raw, "FORBIDDEN"),
		strings.Contains(raw, "UNREACHABLE"),
		strings.Contains(raw, "UNAVAILABLE"),
		strings.Contains(raw, "INVALID_TARGET"),
		strings.Contains(raw, "REFUSED"):
		return "refused", raw
	default:
		if raw == "" || raw == "<NIL>" {
			raw = "UNSPECIFIED"
		}
		return "unspecified", raw
	}
}

func newBackendStreamHTTPClient(cfg ProxyConfig) *http.Client {
	return newPlaneHTTPClient(cfg, PlaneBackend, sseConnectTimeout)
}

type watchCursor struct {
	Generation      int
	AfterUpdatedSeq uint64
}

type backendWatchStream struct {
	frames   <-chan map[string]any
	cancel   context.CancelFunc
	closeErr error
	// openedAt is set on connect; closedAt is written by the reader goroutine before closing frames; sawProgress is only accessed by the wait loop.
	openedAt    time.Time
	closedAt    time.Time
	sawProgress bool
}

func (s *backendWatchStream) Close() {
	if s != nil && s.cancel != nil {
		s.cancel()
	}
}

type activityReader struct {
	r          io.Reader
	onActivity func()
}

func (a *activityReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if n > 0 && a.onActivity != nil {
		a.onActivity()
	}
	return n, err
}

func encodeConnectEnvelope(payload any) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	frame := make([]byte, 5+len(raw))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(raw)))
	copy(frame[5:], raw)
	return frame, nil
}

// consumeConnectJSONStream parses a Connect v1 server-streaming (application/connect+json) stream with 5-byte frame headers.
func consumeConnectJSONStream(r io.Reader, onFrame func(map[string]any)) error {
	var hdr [5]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		flags := hdr[0]
		length := binary.BigEndian.Uint32(hdr[1:5])
		if length > maxConnectFrameLen {
			return i18n.Err("err_stream_frame_too_large")
		}
		if flags&^0x03 != 0 {
			return i18n.Errf("err_stream_unsupported_flags", i18n.Vars{"Flags": fmt.Sprintf("%02x", flags)})
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(r, buf); err != nil {
			return err
		}
		if flags&0x01 != 0 {
			gz, err := gzip.NewReader(bytes.NewReader(buf))
			if err != nil {
				return i18n.Wrapf("err_stream_decompress", i18n.Vars{"Err": err}, err)
			}
			unpacked, readErr := readBoundedBody(gz, int64(maxConnectFrameLen))
			closeErr := gz.Close()
			if readErr != nil {
				return i18n.Wrapf("err_stream_decompress_read", i18n.Vars{"Err": readErr}, readErr)
			}
			if closeErr != nil {
				return i18n.Wrapf("err_stream_decompress_verify", i18n.Vars{"Err": closeErr}, closeErr)
			}
			buf = unpacked
		}
		if flags&0x02 != 0 {
			var end map[string]any
			if json.Unmarshal(buf, &end) == nil {
				if errObj, ok := end["error"].(map[string]any); ok && len(errObj) > 0 {
					return errors.New(connectError(errObj, http.StatusOK))
				}
			}
			return nil
		}
		if len(buf) == 0 {
			continue
		}
		var msg map[string]any
		if err := json.Unmarshal(buf, &msg); err != nil {
			return i18n.Wrapf("err_stream_json_parse", i18n.Vars{"Err": err}, err)
		}
		if msg != nil && onFrame != nil {
			onFrame(msg)
		}
	}
}

func openBackendWatchStream(parentCtx context.Context, cfg Config, streamClient *http.Client, sess *Session, agentIDs []string) (*backendWatchStream, error) {
	return openBackendWatchStreamWithCursors(parentCtx, cfg, streamClient, sess, agentIDs, nil)
}

func buildBackendWatchEnvelope(cfg Config, sess *Session, agentIDs []string, cursorsByID map[string]watchCursor) ([]byte, int, error) {
	if sess == nil || strings.TrimSpace(cfg.BackendURL) == "" || len(agentIDs) == 0 {
		return nil, 0, i18n.Err("err_missing_backend_params")
	}
	cursors := make([]map[string]any, 0, len(agentIDs))
	seen := map[string]bool{}
	for _, id := range agentIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		gen := 0
		afterSeq := "0"
		if cur, ok := cursorsByID[id]; ok {
			gen = cur.Generation
			afterSeq = strconv.FormatUint(cur.AfterUpdatedSeq, 10)
		}
		cursors = append(cursors, map[string]any{
			"agentId":         id,
			"generation":      gen,
			"afterUpdatedSeq": afterSeq,
			"sessionId":       "",
		})
	}
	if len(cursors) == 0 {
		return nil, 0, i18n.Err("err_missing_watch_agent_ids")
	}
	bodyBytes, err := encodeConnectEnvelope(map[string]any{
		"cursors":               cursors,
		"includeUnlistedAgents": true,
		"inlineBodyMaxBytes":    1048576,
	})
	if err != nil {
		return nil, 0, err
	}
	return bodyBytes, len(cursors), nil
}

// openBackendWatchStreamWithCursors opens the WatchGrokBotTranscripts backend stream with resume cursors and an idle timeout.
func openBackendWatchStreamWithCursors(parentCtx context.Context, cfg Config, streamClient *http.Client, sess *Session, agentIDs []string, cursorsByID map[string]watchCursor) (*backendWatchStream, error) {
	bodyBytes, cursorCount, err := buildBackendWatchEnvelope(cfg, sess, agentIDs, cursorsByID)
	if err != nil {
		return nil, err
	}

	streamCtx, cancel := context.WithCancel(parentCtx)
	endpoint := fmt.Sprintf("%s/%s/WatchGrokBotTranscripts", strings.TrimRight(cfg.BackendURL, "/"), connectService)

	var resp *http.Response
	var streamReqID string
	for attempt := range 2 {
		started := time.Now()
		token, teamID, machineID := sess.authSnapshot()
		req, rErr := http.NewRequestWithContext(streamCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if rErr != nil {
			cancel()
			return nil, wrapSanitizedErr("", rErr)
		}
		applyBackendHeadersWithToken(req.Header, sess.AppDataDir, token, teamID, machineID)
		req.Header.Set("Content-Type", "application/connect+json")
		req.Header.Set("Accept", "application/connect+json")
		req.Header.Set("Connect-Accept-Encoding", "identity")
		req.Header.Set("connect-protocol-version", "1")
		if reqID, idErr := randomUUID(); idErr == nil {
			streamReqID = reqID
			req.Header.Set("x-request-id", reqID)
		}

		var doErr error
		resp, doErr = streamClient.Do(req)
		if doErr != nil {
			cancel()
			obsDebugErr("watch", "failed to connect to backend event stream", doErr,
				slog.Int("agents", cursorCount),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
				slog.String("reqId", streamReqID),
			)
			return nil, wrapSanitizedErr(i18n.Tf("err_connect_prefix", i18n.Vars{"Target": "WatchGrokBotTranscripts"}), doErr)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
			resp.Body.Close()
			obsDebug("auth", "backend event stream returned HTTP 401, refreshing token to reconnect", slog.String("reqId", streamReqID))
			if refErr := refreshOnUnauthorized(parentCtx, cfg, streamClient, sess, token); refErr != nil {
				cancel()
				return nil, refErr
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			resp.Body.Close()
			cancel()
			var parsed map[string]any
			_ = json.Unmarshal(respBytes, &parsed)
			connErr := i18n.Errf("err_connect_detail", i18n.Vars{"Target": "WatchGrokBotTranscripts", "Detail": connectError(parsed, resp.StatusCode)})
			obsDebugErr("watch", "backend event stream connection rejected", connErr,
				slog.Int("status", resp.StatusCode),
				slog.Int64("durationMs", time.Since(started).Milliseconds()),
				slog.String("reqId", streamReqID),
			)
			if resp.StatusCode == http.StatusUnauthorized {
				return nil, &authError{err: connErr}
			}
			return nil, connErr
		}
		if obsDebugEnabled() {
			traceID := firstNonEmpty(resp.Header.Get("x-request-id"), resp.Header.Get("x-cursor-request-id"), streamReqID)
			streamReqID = traceID
			obsDebug("watch", "backend event stream connected",
				slog.Int("agents", cursorCount),
				slog.Int64("connectMs", time.Since(started).Milliseconds()),
				slog.String("reqId", streamReqID),
			)
		}
		break
	}

	framesCh := make(chan map[string]any, 64)
	activityCh := make(chan struct{}, 1)
	liveCh := make(chan struct{}, 1)
	var stalled atomic.Bool
	stream := &backendWatchStream{
		frames:   framesCh,
		cancel:   cancel,
		openedAt: time.Now(),
	}

	// Idle watchdog: 60s timeout before the first heartbeat, then 35s.
	go func() {
		window := backendWatchInitStall
		timer := time.NewTimer(window)
		defer timer.Stop()
		for {
			select {
			case <-streamCtx.Done():
				return
			case <-liveCh:
				window = backendWatchLiveStall
				timer.Reset(window)
			case <-activityCh:
				timer.Reset(window)
			case <-timer.C:
				stalled.Store(true)
				obsDebug("watch", "backend event stream stalled, closing to reconnect",
					slog.Int64("windowMs", window.Milliseconds()),
					slog.String("reqId", streamReqID),
				)
				cancel()
				return
			}
		}
	}()

	go func() {
		defer close(framesCh)
		defer resp.Body.Close()
		defer cancel()

		var frameCount int64
		reader := &activityReader{
			r: resp.Body,
			onActivity: func() {
				select {
				case activityCh <- struct{}{}:
				default:
				}
			},
		}
		cErr := consumeConnectJSONStream(reader, func(frame map[string]any) {
			frameCount++
			_, hasHB := frame["heartbeat"]
			_, hasConn := frame["connected"]
			if hasHB || hasConn {
				select {
				case liveCh <- struct{}{}:
				default:
				}
			}
			select {
			case framesCh <- frame:
			case <-streamCtx.Done():
			}
		})
		var closeErr error
		if cErr != nil && streamCtx.Err() == nil {
			closeErr = cErr
		}
		obsDebugErr("watch", "backend event stream closed", closeErr,
			slog.Int64("frames", frameCount),
			slog.Bool("stalled", stalled.Load()),
			slog.String("reqId", streamReqID),
		)
		if stalled.Load() {
			stream.closeErr = i18n.Err("err_stream_stalled")
		} else if cErr != nil && streamCtx.Err() == nil {
			stream.closeErr = cErr
		}
		stream.closedAt = time.Now()
	}()

	return stream, nil
}

func randomUUID() (string, error) {
	var b [16]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
