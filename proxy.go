package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"grokbot/internal/i18n"
	"grokbot/internal/platform"
)

const (
	localAutoProxyProbeTimeout = 150 * time.Millisecond
	localAutoProxyCacheTTL     = 5 * time.Second
)

var (
	readSystemProxySettingsFn = platform.ReadSystemProxySettings
	localAutoProxyAddrs       = []string{
		"127.0.0.1:7890",
		"127.0.0.1:7897",
		"127.0.0.1:10809",
		"127.0.0.1:10808",
	}
	localAutoProxyMu    sync.Mutex
	localAutoProxyCache struct {
		key       string
		addr      string
		checkedAt time.Time
	}
)

type TrafficPlane string

const (
	PlaneBackend TrafficPlane = "backend"
	PlaneGateway TrafficPlane = "gateway"
)

type SystemProxySettings = platform.SystemProxySettings

type ProxyDecision struct {
	Plane  TrafficPlane `json:"plane"`
	Target string       `json:"target"`
	Proxy  string       `json:"proxy"`
	Source string       `json:"source"`
}

func parseProxyServerURL(raw string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, i18n.Err("err_proxy_empty")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, i18n.Err("err_proxy_invalid_format")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, i18n.Errf("err_proxy_unsupported_scheme", i18n.Vars{"Scheme": strconv.Quote(u.Scheme)})
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, i18n.Err("err_proxy_missing_host")
	}
	u.Scheme = scheme
	return u, nil
}

func resolveStaticProxyURL(rawURL, source string, target *url.URL, noProxy string) (*url.URL, string, error) {
	if shouldBypassProxy(target.Host, noProxy) {
		return nil, "no_proxy", nil
	}
	u, err := parseProxyServerURL(rawURL)
	if err != nil {
		return nil, "", err
	}
	return u, source, nil
}

func resolveProxyForURL(cfg ProxyConfig, plane TrafficPlane, target *url.URL) (*url.URL, string, error) {
	if target == nil {
		return nil, "direct", nil
	}

	override := cfg.Backend
	overrideName := "proxy.backend"
	if plane == PlaneGateway {
		override = cfg.Gateway
		overrideName = "proxy.gateway"
	}

	if override != "" {
		switch override {
		case "direct":
			return nil, overrideName + " (direct)", nil
		case "env":
			return resolveEnvProxy(target, cfg.NoProxy)
		case "system":
			return resolveSystemProxy(target, cfg.NoProxy)
		default:
			return resolveStaticProxyURL(override, overrideName, target, cfg.NoProxy)
		}
	}

	switch cfg.Mode {
	case "direct":
		return nil, "mode=direct", nil
	case "fixed":
		if strings.TrimSpace(cfg.URL) == "" {
			return nil, "mode=fixed (no url)", nil
		}
		return resolveStaticProxyURL(cfg.URL, "proxy.url", target, cfg.NoProxy)
	case "env":
		return resolveEnvProxy(target, cfg.NoProxy)
	case "system":
		return resolveSystemProxy(target, cfg.NoProxy)
	default: // "auto"
		if cfg.URL != "" {
			return resolveStaticProxyURL(cfg.URL, "proxy.url", target, cfg.NoProxy)
		}
		if u, src, err := resolveEnvProxy(target, cfg.NoProxy); err != nil || u != nil || src == "no_proxy" {
			return u, src, err
		}
		sysURL, sysSrc, sysErr := resolveSystemProxy(target, cfg.NoProxy)
		if sysErr != nil || sysURL != nil || sysSrc != "direct (system proxy off)" {
			return sysURL, sysSrc, sysErr
		}
		if u, src, err := resolveLocalAutoProxy(target, cfg.NoProxy); err != nil || u != nil || src == "no_proxy" {
			return u, src, err
		}
		return nil, sysSrc, nil
	}
}

func firstEnv(names ...string) (string, string) {
	for _, name := range names {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v, name
		}
	}
	return "", ""
}

func resolveEnvProxy(target *url.URL, extraNoProxy string) (*url.URL, string, error) {
	envNoProxy, _ := firstEnv("NO_PROXY", "no_proxy")
	combinedNoProxy := joinBypassLists(extraNoProxy, envNoProxy)

	var raw, key string
	if strings.EqualFold(target.Scheme, "https") {
		raw, key = firstEnv("HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "HTTP_PROXY", "http_proxy")
	} else {
		raw, key = firstEnv("HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy")
	}
	if raw == "" {
		return nil, "direct (env empty)", nil
	}
	if shouldBypassProxy(target.Host, combinedNoProxy) {
		return nil, "no_proxy", nil
	}
	u, err := parseProxyServerURL(raw)
	if err != nil {
		return nil, "", i18n.Wrapf("err_proxy_env_invalid", i18n.Vars{"Var": key, "Err": err}, err)
	}
	return u, "env:" + key, nil
}

func resolveSystemProxy(target *url.URL, extraNoProxy string) (*url.URL, string, error) {
	sys := readSystemProxySettingsFn()
	return resolveFromSystemSettings(sys, target, extraNoProxy)
}

func resolveLocalAutoProxy(target *url.URL, extraNoProxy string) (*url.URL, string, error) {
	envNoProxy, _ := firstEnv("NO_PROXY", "no_proxy")
	combinedNoProxy := joinBypassLists(extraNoProxy, envNoProxy)
	if shouldBypassProxy(target.Host, combinedNoProxy) {
		return nil, "no_proxy", nil
	}
	found := probeLocalAutoProxy(localAutoProxyAddrs)
	if found == "" {
		return nil, "", nil
	}
	u, err := parseProxyServerURL(found)
	if err != nil {
		return nil, "", err
	}
	return u, "local-auto", nil
}

func probeLocalAutoProxy(rawAddrs []string) string {
	addrs := make([]string, 0, len(rawAddrs))
	for _, raw := range rawAddrs {
		if a := strings.TrimSpace(raw); a != "" {
			addrs = append(addrs, a)
		}
	}
	if len(addrs) == 0 {
		return ""
	}
	cacheKey := strings.Join(addrs, ",")
	now := time.Now()
	localAutoProxyMu.Lock()
	if localAutoProxyCache.key == cacheKey && now.Sub(localAutoProxyCache.checkedAt) < localAutoProxyCacheTTL {
		found := localAutoProxyCache.addr
		localAutoProxyMu.Unlock()
		return found
	}
	localAutoProxyMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), localAutoProxyProbeTimeout)
	defer cancel()

	results := make([]chan bool, len(addrs))
	for i, addr := range addrs {
		ch := make(chan bool, 1)
		results[i] = ch
		go func(targetAddr string, out chan<- bool) {
			var d net.Dialer
			conn, err := d.DialContext(ctx, "tcp", targetAddr)
			if err == nil {
				_ = conn.Close()
				out <- true
				return
			}
			out <- false
		}(addr, ch)
	}

	found := ""
	for i, addr := range addrs {
		if <-results[i] {
			found = addr
			break
		}
	}
	cancel()

	if obsDebugEnabled() {
		obsDebug("proxy", "probed local auto proxies",
			slog.String("candidates", cacheKey),
			slog.String("selected", found),
		)
	}

	localAutoProxyMu.Lock()
	localAutoProxyCache.key = cacheKey
	localAutoProxyCache.addr = found
	localAutoProxyCache.checkedAt = time.Now()
	localAutoProxyMu.Unlock()
	return found
}

func resolveFromSystemSettings(sys SystemProxySettings, target *url.URL, extraNoProxy string) (*url.URL, string, error) {
	if !sys.Enabled || strings.TrimSpace(sys.Server) == "" {
		return nil, "direct (system proxy off)", nil
	}
	combinedBypass := joinBypassLists(extraNoProxy, sys.Override)
	if shouldBypassProxy(target.Host, combinedBypass) {
		return nil, "no_proxy", nil
	}
	chosen := pickWinInetProxyServer(sys.Server, target.Scheme)
	if chosen == "" {
		return nil, "direct (no matching scheme)", nil
	}
	u, err := parseProxyServerURL(chosen)
	if err != nil {
		return nil, "", i18n.Wrapf("err_proxy_windows_invalid", i18n.Vars{"Err": err}, err)
	}
	return u, "windows-system", nil
}

func pickWinInetProxyServer(server string, scheme string) string {
	trimmed := strings.TrimSpace(server)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "=") {
		return trimmed
	}
	perScheme := map[string]string{}
	for _, part := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == ';' || r == ' ' }) {
		eq := strings.IndexByte(part, '=')
		if eq <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(part[:eq]))
		v := strings.TrimSpace(part[eq+1:])
		if v != "" {
			perScheme[k] = v
		}
	}
	want := strings.ToLower(scheme)
	if v := perScheme[want]; v != "" {
		return v
	}
	if want == "https" {
		if v := perScheme["http"]; v != "" {
			return v
		}
	}
	if v := perScheme["socks"]; v != "" {
		if strings.HasPrefix(strings.ToLower(v), "socks://") {
			return "socks5://" + v[len("socks://"):]
		}
		if !strings.Contains(v, "://") {
			return "socks5://" + v
		}
		return v
	}
	return ""
}

func joinBypassLists(a, b string) string {
	switch {
	case strings.TrimSpace(a) == "":
		return strings.TrimSpace(b)
	case strings.TrimSpace(b) == "":
		return strings.TrimSpace(a)
	default:
		return a + "," + b
	}
}

func splitZoneHost(s string) (base string, zone string) {
	if b, z, ok := strings.Cut(s, "%"); ok {
		return b, z
	}
	return s, ""
}

func shouldBypassProxy(targetHostPort string, bypassList string) bool {
	if strings.TrimSpace(bypassList) == "" {
		return false
	}
	host := targetHostPort
	port := ""
	if h, p, err := net.SplitHostPort(targetHostPort); err == nil {
		host = h
		port = p
	}
	host = strings.TrimSuffix(strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]"), ".")
	if host == "" {
		return false
	}
	targetBaseHost, targetZone := splitZoneHost(host)
	targetIP := net.ParseIP(targetBaseHost)

	tokens := strings.FieldsFunc(bypassList, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
	for _, raw := range tokens {
		rule := strings.ToLower(strings.TrimSpace(raw))
		if rule == "" {
			continue
		}
		if rule == "*" {
			return true
		}
		if rule == "<local>" {
			if targetIP == nil && !strings.Contains(host, ".") {
				return true
			}
			continue
		}

		ruleHost := rule
		rulePort := ""
		if !strings.Contains(rule, "/") {
			if h, p, err := net.SplitHostPort(rule); err == nil {
				ruleHost = strings.Trim(h, "[]")
				rulePort = p
			} else {
				ruleHost = strings.Trim(rule, "[]")
			}
		}
		if rulePort != "" && port != "" && rulePort != port {
			continue
		}
		if rulePort != "" && port == "" {
			continue
		}
		ruleHost = strings.TrimSuffix(ruleHost, ".")

		if strings.Contains(ruleHost, "/") {
			if targetIP != nil {
				if _, cidr, err := net.ParseCIDR(ruleHost); err == nil && cidr.Contains(targetIP) {
					return true
				}
			}
			continue
		}

		if strings.Contains(ruleHost, "*") {
			if wildcardMatch(ruleHost, host) {
				return true
			}
			continue
		}

		if targetIP != nil {
			ruleBase, ruleZone := splitZoneHost(ruleHost)
			if ruleIP := net.ParseIP(ruleBase); ruleIP != nil && targetIP.Equal(ruleIP) {
				if targetZone == "" || ruleZone == "" || targetZone == ruleZone {
					return true
				}
			}
			continue
		}

		if strings.HasPrefix(ruleHost, ".") {
			suffix := ruleHost[1:]
			if host == suffix || strings.HasSuffix(host, ruleHost) {
				return true
			}
			continue
		}
		if host == ruleHost || strings.HasSuffix(host, "."+ruleHost) {
			return true
		}
	}
	return false
}

func wildcardMatch(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for i := 1; i < len(parts)-1; i++ {
		idx := strings.Index(s, parts[i])
		if idx < 0 {
			return false
		}
		s = s[idx+len(parts[i]):]
	}
	last := parts[len(parts)-1]
	return strings.HasSuffix(s, last)
}

func newPlaneHTTPClient(cfg ProxyConfig, plane TrafficPlane, streamConnectTimeout time.Duration) *http.Client {
	dialTimeout := 20 * time.Second
	tlsTimeout := 20 * time.Second
	var headerTimeout time.Duration
	if streamConnectTimeout > 0 {
		dialTimeout = streamConnectTimeout
		tlsTimeout = streamConnectTimeout
		headerTimeout = streamConnectTimeout
	}

	base := http.DefaultTransport.(*http.Transport).Clone()
	base.MaxIdleConnsPerHost = 16
	base.Proxy = func(req *http.Request) (*url.URL, error) {
		u, _, err := resolveProxyForURL(cfg, plane, req.URL)
		return u, err
	}
	base.DialContext = (&net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
	}).DialContext
	base.TLSHandshakeTimeout = tlsTimeout
	base.ResponseHeaderTimeout = headerTimeout
	return &http.Client{
		Transport: base,
	}
}

func newHTTPClient(cfg ProxyConfig, plane TrafficPlane) *http.Client {
	return newPlaneHTTPClient(cfg, plane, 0)
}

func describePlaneProxy(cfg Config, plane TrafficPlane, sampleTarget string) ProxyDecision {
	safeTarget := sanitizeURLForLog(sampleTarget)
	u, err := url.Parse(sampleTarget)
	if err != nil {
		return ProxyDecision{Plane: plane, Target: safeTarget, Proxy: "invalid-target", Source: sanitizeErrText(err)}
	}
	proxyURL, source, err := resolveProxyForURL(cfg.Proxy, plane, u)
	if err != nil {
		return ProxyDecision{Plane: plane, Target: safeTarget, Proxy: "error", Source: sanitizeErrText(err)}
	}
	proxyStr := "direct"
	if proxyURL != nil {
		proxyStr = sanitizeURLForLog(proxyURL.String())
	}
	return ProxyDecision{
		Plane:  plane,
		Target: safeTarget,
		Proxy:  proxyStr,
		Source: source,
	}
}
