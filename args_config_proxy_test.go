package main

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseArgsContracts(t *testing.T) {
	cases := []struct {
		name       string
		argv       []string
		wantErr    bool
		wantPos    []string
		checkExtra func(t *testing.T, p ParsedArgs)
	}{
		{
			name:    "flexible_order_and_inline_equals",
			argv:    []string{"send", "你好", "世界", "--wait", "--agent", "bot-1", "--timeout=60"},
			wantPos: []string{"send", "你好", "世界"},
			checkExtra: func(t *testing.T, p ParsedArgs) {
				if !p.HasBool("wait") {
					t.Fatal("expected --wait=true")
				}
				if a, ok := p.String("agent"); !ok || a != "bot-1" {
					t.Fatalf("unexpected --agent: %q (%v)", a, ok)
				}
				if sec, err := p.PositiveFloat("timeout", 180); err != nil || sec != 60 {
					t.Fatalf("unexpected --timeout: %v %v", sec, err)
				}
			},
		},
		{
			name:    "repeated_attach_preserves_commas_and_short_alias",
			argv:    []string{"send", "-a", "bot-old", "--attach", `C:\tmp\v1,v2.png`, "--attachment", "part2,comma.png", "--attach", "part3.png", "--agent", "bot-a", "--backend", "--json"},
			wantPos: []string{"send"},
			checkExtra: func(t *testing.T, p ParsedArgs) {
				got, ok := p.Values("attach", "attachment")
				want := []string{`C:\tmp\v1,v2.png`, "part2,comma.png", "part3.png"}
				if !ok || !reflect.DeepEqual(got, want) {
					t.Fatalf("got values %v (ok=%v), want %v", got, ok, want)
				}
				if a, ok := p.String("agent", "a"); !ok || a != "bot-a" {
					t.Fatalf("expected later --agent bot-a to override -a bot-old, got %q (%v)", a, ok)
				}
				if !p.HasBool("backend") || !p.HasBool("json") {
					t.Fatalf("expected --backend and --json: %+v", p.BoolFlags)
				}
			},
		},
		{
			name:    "short_alias_after_long_alias_overrides",
			argv:    []string{"send", "--agent", "bot-old", "-a", "bot-new", "hello"},
			wantPos: []string{"send", "hello"},
			checkExtra: func(t *testing.T, p ParsedArgs) {
				if a, ok := p.String("agent", "a"); !ok || a != "bot-new" {
					t.Fatalf("expected later -a bot-new to override --agent bot-old, got %q (%v)", a, ok)
				}
			},
		},
		{
			name:    "double_dash_preserves_dash_prefixed_prompt",
			argv:    []string{"send", "--agent", "bot-1", "--", "--not-a-flag", "-1"},
			wantPos: []string{"send", "--not-a-flag", "-1"},
		},
		{
			name:    "negative_numbers_stay_positional",
			argv:    []string{"reply", "-1"},
			wantPos: []string{"reply", "-1"},
		},
		{
			name:    "empty_description_permitted",
			argv:    []string{"create", "Alpha", "--description", ""},
			wantPos: []string{"create", "Alpha"},
			checkExtra: func(t *testing.T, p ParsedArgs) {
				if v, ok := p.String("description"); !ok || v != "" {
					t.Fatalf("expected empty --description, got %q (%v)", v, ok)
				}
			},
		},
		{
			name:    "empty_attach_retained_and_positive_int_limit",
			argv:    []string{"send", "--attach", "a.txt", "--attach=", "hi"},
			wantPos: []string{"send", "hi"},
			checkExtra: func(t *testing.T, p ParsedArgs) {
				got, ok := p.Values("attach", "attachment")
				want := []string{"a.txt", ""}
				if !ok || !reflect.DeepEqual(got, want) {
					t.Fatalf("expected Values to preserve empty string item, got %v (ok=%v)", got, ok)
				}
				if defVal, err := p.PositiveInt("limit", 20); err != nil || defVal != 20 {
					t.Fatalf("expected fallback PositiveInt 20, got %d err=%v", defVal, err)
				}
				for _, bad := range []string{"0", "-1", "0.5", "1e30", "abc"} {
					q := parseArgs([]string{"tail", "--limit", bad})
					if _, err := q.PositiveInt("limit", 20); err == nil {
						t.Fatalf("expected PositiveInt error for --limit %q", bad)
					}
				}
				okArgs := parseArgs([]string{"tail", "--limit", "15"})
				if v, err := okArgs.PositiveInt("limit", 20); err != nil || v != 15 {
					t.Fatalf("expected PositiveInt 15, got %d err=%v", v, err)
				}
			},
		},
		{
			name:    "negative_timeout_parses_then_fails_positive_float",
			argv:    []string{"send", "--timeout", "-5", "hello"},
			wantPos: []string{"send", "hello"},
			checkExtra: func(t *testing.T, p ParsedArgs) {
				if _, err := p.PositiveFloat("timeout", 180); err == nil {
					t.Fatal("expected PositiveFloat error for --timeout -5")
				}
			},
		},
		{
			name:    "missing_value_before_next_flag",
			argv:    []string{"allow", "--agent", "--wait"},
			wantErr: true,
		},
		{
			name:    "missing_trailing_value",
			argv:    []string{"tail", "--limit"},
			wantErr: true,
		},
		{
			name:    "invalid_explicit_bool_literal",
			argv:    []string{"agents", "--debug=banana"},
			wantErr: true,
		},
		{
			name:    "invalid_short_bool_literal_prefix",
			argv:    []string{"-h=banana"},
			wantErr: true,
			checkExtra: func(t *testing.T, p ParsedArgs) {
				if !strings.Contains(p.Err.Error(), "-h") || strings.Contains(p.Err.Error(), "--h") {
					t.Fatalf("expected -h flag error without --h, got %v", p.Err)
				}
			},
		},
		{
			name:    "unknown_long_flag_does_not_swallow_prompt",
			argv:    []string{"send", "--wat", "正文"},
			wantErr: true,
		},
		{
			name:    "unknown_equals_flag",
			argv:    []string{"send", "--unknown=1", "正文"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseArgs(tc.argv)
			if (got.Err != nil) != tc.wantErr {
				t.Fatalf("Err = %v, wantErr = %v", got.Err, tc.wantErr)
			}
			if tc.wantErr && tc.checkExtra != nil {
				tc.checkExtra(t, got)
			}
			if !tc.wantErr && tc.wantPos != nil && !reflect.DeepEqual(got.Positional, tc.wantPos) {
				t.Fatalf("Positional = %v, want %v", got.Positional, tc.wantPos)
			}
			if !tc.wantErr && tc.checkExtra != nil {
				tc.checkExtra(t, got)
			}
		})
	}
}

func TestConfigCommandsValidationAndRedaction(t *testing.T) {
	t.Setenv("GROKBOT_CONFIG", "")
	t.Setenv("GROKBOT_LANG", "")
	t.Setenv("GROKBOT_DEBUG", "")
	t.Setenv("GROKBOT_LOG_LEVEL", "")
	t.Setenv("GROKBOT_LOG_FORMAT", "")

	homeDir := t.TempDir()
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("APPDATA", filepath.Join(homeDir, "AppData", "Roaming"))

	// 1. config init writes to ~/.grokbot/config.toml (ignoring local grokbot.toml), refuses to overwrite without --force, and both the template and example configs load cleanly.
	exePath, exeErr := os.Executable()
	var createdSiblingCfg bool
	siblingCfgPath := ""
	if exeErr == nil {
		siblingCfgPath = filepath.Join(filepath.Dir(exePath), "grokbot.toml")
		if _, statErr := os.Stat(siblingCfgPath); os.IsNotExist(statErr) {
			if wErr := os.WriteFile(siblingCfgPath, []byte("[proxy]\nmode = \"direct\"\n"), 0o600); wErr == nil {
				createdSiblingCfg = true
				t.Cleanup(func() { _ = os.Remove(siblingCfgPath) })
			}
		}
	}
	code, initOut, _, err := runCLICaptured(t, context.Background(), []string{"config", "init", "--json"})
	if err != nil || code != 0 || !strings.Contains(initOut, `"created": true`) {
		t.Fatalf("config init failed: code=%d err=%v out=%s", code, err, initOut)
	}
	defaultCfgFile := filepath.Join(homeDir, ".grokbot", "config.toml")
	if _, statErr := os.Stat(defaultCfgFile); statErr != nil {
		t.Fatalf("expected config init to write %s (even when sibling grokbot.toml exists): %v", defaultCfgFile, statErr)
	}
	if createdSiblingCfg {
		_ = os.Remove(siblingCfgPath)
	}
	if code, _, _, err := runCLICaptured(t, context.Background(), []string{"--config", defaultCfgFile, "config", "init"}); err == nil || code != 1 {
		t.Fatalf("expected config init without --force on existing file to fail, got code=%d err=%v", code, err)
	}
	if code, _, _, err := runCLICaptured(t, context.Background(), []string{"--config", defaultCfgFile, "config", "init", "--force"}); err != nil || code != 0 {
		t.Fatalf("expected config init --force to succeed, got code=%d err=%v", code, err)
	}
	if _, err := loadConfig(defaultCfgFile, ""); err != nil {
		t.Fatalf("default config template failed loadConfig: %v", err)
	}
	for _, ex := range []string{"config.example.toml", "config.example.zh-CN.toml"} {
		if _, err := loadConfig(ex, ""); err != nil {
			t.Fatalf("%s failed loadConfig: %v", ex, err)
		}
	}
	planeModeCfg := filepath.Join(t.TempDir(), "plane-mode.toml")
	if err := os.WriteFile(planeModeCfg, []byte("log_level = \"OFF\"\n\n[proxy]\nbackend = \"ENV\"\ngateway = \"SYSTEM\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, planeJSON, _, err := runCLICaptured(t, context.Background(), []string{"--config", planeModeCfg, "config", "--json"}); err != nil || code != 0 || !strings.Contains(planeJSON, `"level": "silent"`) || !strings.Contains(planeJSON, `"backend": "env"`) || !strings.Contains(planeJSON, `"gateway": "system"`) {
		t.Fatalf("expected uppercase OFF/ENV/SYSTEM normalized in config --json: code=%d err=%v out=%s", code, err, planeJSON)
	}
	if code, _, _, err := runCLICaptured(t, context.Background(), []string{"config", "--log-level", "invalid"}); err == nil || code != 1 || !strings.Contains(err.Error(), "--log-level") {
		t.Fatalf("expected invalid --log-level to fail with exit 1, got code=%d err=%v", code, err)
	}

	// 2. config path and redacted config output (hides proxy credentials; supports GROKBOT_CONFIG and --proxy overrides).
	secretCfgPath := filepath.Join(t.TempDir(), "custom.toml")
	secretTOML := `
backend_url = "https://api2.cursor.sh/"
log_level = "warn"

[proxy]
mode = "fixed"
url = "http://proxyuser:super-secret-pw@127.0.0.1:10808"
backend = "socks5://buser:backend-pw@127.0.0.1:10809"
gateway = "direct"
no_proxy = "localhost,127.0.0.1"
`
	if err := os.WriteFile(secretCfgPath, []byte(secretTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GROKBOT_CONFIG", secretCfgPath)

	code, pathOut, _, err := runCLICaptured(t, context.Background(), []string{"config", "path"})
	if err != nil || code != 0 || strings.TrimSpace(pathOut) != secretCfgPath {
		t.Fatalf("unexpected config path output: code=%d err=%v out=%q", code, err, pathOut)
	}

	code, jsonOut, _, err := runCLICaptured(t, context.Background(), []string{"config", "--json"})
	if err != nil || code != 0 {
		t.Fatalf("config --json failed: code=%d err=%v", code, err)
	}
	for _, secret := range []string{"proxyuser", "super-secret-pw", "buser", "backend-pw"} {
		if strings.Contains(jsonOut, secret) {
			t.Fatalf("config --json leaked proxy credential %q:\n%s", secret, jsonOut)
		}
	}
	if !strings.Contains(jsonOut, `"gateway": "direct"`) {
		t.Fatalf("expected gateway direct in config --json:\n%s", jsonOut)
	}
	var cfgObj map[string]any
	if uErr := json.Unmarshal([]byte(jsonOut), &cfgObj); uErr != nil {
		t.Fatalf("config --json returned invalid JSON: %v\n%s", uErr, jsonOut)
	}
	langInfo, _ := cfgObj["language"].(map[string]any)
	if strVal(langInfo["locale"]) == "" || strVal(langInfo["source"]) == "" {
		t.Fatalf("expected language summary in config --json, got %+v", cfgObj["language"])
	}

	code, textOut, _, err := runCLICaptured(t, context.Background(), []string{"--proxy", "direct", "config"})
	if err != nil || code != 0 || !strings.Contains(textOut, "mode=direct") {
		t.Fatalf("expected --proxy direct override in config output: code=%d err=%v out=%q", code, err, textOut)
	}
	if code, _, _, err := runCLICaptured(t, context.Background(), []string{"--proxy", "http://127.0.0.1:18888", "config", "--json"}); err != nil || code != 0 {
		t.Fatalf("expected --proxy URL override to succeed: code=%d err=%v", code, err)
	}

	// 3. Reject invalid config values: unknown TOML keys, invalid log_level, fixed mode without url, and malformed proxy URLs without leaking credentials.
	badCases := []struct {
		name   string
		toml   string
		proxy  string
		secret string
	}{
		{name: "unknown_key", toml: "[proxy]\nunknown_key = 123\n"},
		{name: "bad_lang", toml: "lang = \"xx-YY\"\n"},
		{name: "bad_log_level", toml: "log_level = \"trace-everything\"\n"},
		{name: "bad_proxy_mode", toml: "[proxy]\nmode = \"carrier-pigeon\"\n"},
		{name: "fixed_without_url", toml: "[proxy]\nmode = \"fixed\"\nurl = \"\"\n"},
		{name: "bad_cli_proxy_scheme", toml: "", proxy: "ftp://u:ftp-cli-pw@127.0.0.1:21", secret: "ftp-cli-pw"},
		{name: "bad_cli_proxy_port", toml: "", proxy: "http://u:badport-cli-pw@127.0.0.1:badport", secret: "badport-cli-pw"},
		{name: "bad_cli_proxy_no_host", toml: "", proxy: "u:nohost-cli-pw@", secret: "nohost-cli-pw"},
		{name: "bad_toml_proxy_empty_host", toml: "[proxy]\nmode = \"fixed\"\nurl = \"http://u:emptyhost-toml-pw@:8080\"\n", secret: "emptyhost-toml-pw"},
		{name: "bad_toml_proxy_mistyped_colon", toml: "[proxy]\nbackend = \"puser:mistyped-colon-pw\"\n", secret: "mistyped-colon-pw"},
	}
	for _, bc := range badCases {
		t.Run(bc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "cfg.toml")
			if err := os.WriteFile(p, []byte(bc.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			argv := []string{"--config", p, "config", "--debug"}
			if bc.proxy != "" {
				argv = append(argv, "--proxy", bc.proxy)
			}
			code, out, errOut, err := runCLICaptured(t, context.Background(), argv)
			if err == nil || code != 1 {
				t.Fatalf("expected invalid config %s to fail with exit 1, got code=%d err=%v", bc.name, code, err)
			}
			if bc.secret != "" && (strings.Contains(err.Error(), bc.secret) || strings.Contains(out, bc.secret) || strings.Contains(errOut, bc.secret)) {
				t.Fatalf("invalid config %s leaked secret %q: err=%v stdout=%s stderr=%s", bc.name, bc.secret, err, out, errOut)
			}
		})
	}

	// 4. Malformed env proxies and backend_url with credentials must not leak secrets in config output or --debug logs.
	envProxyCfgPath := filepath.Join(t.TempDir(), "env-proxy.toml")
	if err := os.WriteFile(envProxyCfgPath, []byte("backend_url = \"https://buser:burl-secret@api2.cursor.sh?tok=burl-tok\"\n\n[proxy]\nmode = \"env\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, envProxy := range []struct {
		raw    string
		secret string
	}{
		{"http://u:env-badport-pw@127.0.0.1:badport", "env-badport-pw"},
		{"ftp://u:env-ftp-esc-pw@127.0.0.1:bad%zz", "env-ftp-esc-pw"},
		{"u:env-nohost-pw@", "env-nohost-pw"},
		{"u:env-colon-pw", "env-colon-pw"},
	} {
		t.Setenv("HTTPS_PROXY", envProxy.raw)
		code, cOut, cErrOut, cErr := runCLICaptured(t, context.Background(), []string{"--config", envProxyCfgPath, "config", "--debug", "--json"})
		if cErr != nil || code != 0 {
			t.Fatalf("config --debug --json with malformed HTTPS_PROXY failed: code=%d err=%v", code, cErr)
		}
		for _, secret := range []string{envProxy.secret, "burl-secret", "burl-tok"} {
			if strings.Contains(cOut, secret) || strings.Contains(cErrOut, secret) {
				t.Fatalf("config output or debug log leaked %q:\nstdout=%s\nstderr=%s", secret, cOut, cErrOut)
			}
		}
	}
	t.Setenv("HTTPS_PROXY", "")

	badTargetCfgPath := filepath.Join(t.TempDir(), "bad-target.toml")
	if err := os.WriteFile(badTargetCfgPath, []byte("backend_url = \"https://buser:bad-target-pw@api2.cursor.sh:badport\"\n\n[proxy]\nmode = \"direct\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, btOut, btErrOut, btErr := runCLICaptured(t, context.Background(), []string{"--config", badTargetCfgPath, "config", "--debug"})
	if btErr != nil || code != 0 || strings.Contains(btOut, "bad-target-pw") || strings.Contains(btErrOut, "bad-target-pw") {
		t.Fatalf("config with invalid backend_url failed or leaked secret: code=%d err=%v stdout=%s stderr=%s", code, btErr, btOut, btErrOut)
	}
	if red := redactedProxyConfig(ProxyConfig{URL: "u:unvalidated-pw@:8080"}); strings.Contains(red.URL, "unvalidated-pw") {
		t.Fatalf("redactedProxyConfig leaked invalid proxy secret: %+v", red)
	}

	// 5. Locale precedence (--lang > GROKBOT_LANG > config.toml > OS/default), auto bypass, invalid locale errors, localized config init templates, and best-effort config reading in help.
	checkConfigLang := func(t *testing.T, argv []string, wantLocale, wantSource string) {
		t.Helper()
		c, out, _, lErr := runCLICaptured(t, context.Background(), append(argv, "config", "--json"))
		if lErr != nil || c != 0 {
			t.Fatalf("config --json %v failed: code=%d err=%v", argv, c, lErr)
		}
		var obj map[string]any
		if uErr := json.Unmarshal([]byte(out), &obj); uErr != nil {
			t.Fatalf("invalid config --json: %v\n%s", uErr, out)
		}
		li, _ := obj["language"].(map[string]any)
		if gotLoc, gotSrc := strVal(li["locale"]), strVal(li["source"]); (wantLocale != "" && gotLoc != wantLocale) || (wantSource != "" && gotSrc != wantSource) {
			t.Fatalf("config --json %v language = (%q, %q), want (%q, %q)", argv, gotLoc, gotSrc, wantLocale, wantSource)
		}
	}

	frCfgPath := filepath.Join(t.TempDir(), "lang-fr.toml")
	if err := os.WriteFile(frCfgPath, []byte("lang = \"fr\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	autoCfgPath := filepath.Join(t.TempDir(), "lang-auto.toml")
	if err := os.WriteFile(autoCfgPath, []byte("lang = \"auto\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("LC_ALL", "C")
	t.Setenv("GROKBOT_LANG", "")
	t.Setenv("GROKBOT_CONFIG", "")
	checkConfigLang(t, []string{"--config", frCfgPath}, "fr", "config.lang")
	checkConfigLang(t, []string{"--config", autoCfgPath}, "en", "default")

	t.Setenv("GROKBOT_LANG", "ja")
	checkConfigLang(t, []string{"--config", frCfgPath}, "ja", "env:GROKBOT_LANG")
	checkConfigLang(t, []string{"--config", frCfgPath, "--lang", "zh-HK"}, "zh-TW", "--lang")
	checkConfigLang(t, []string{"--config", frCfgPath, "--lang", "ru"}, "ru", "--lang")
	checkConfigLang(t, []string{"--config", frCfgPath, "--lang", "auto"}, "en", "default")

	t.Setenv("GROKBOT_LANG", "auto")
	checkConfigLang(t, []string{"--config", frCfgPath}, "en", "default")
	t.Setenv("GROKBOT_LANG", "")

	if c, _, _, lErr := runCLICaptured(t, context.Background(), []string{"--lang", "xx-YY", "config"}); lErr == nil || c != 1 || !strings.Contains(lErr.Error(), "--lang") {
		t.Fatalf("expected invalid --lang xx-YY to fail mentioning --lang, got code=%d err=%v", c, lErr)
	}
	t.Setenv("GROKBOT_LANG", "xx-YY")
	if c, _, _, lErr := runCLICaptured(t, context.Background(), []string{"config"}); lErr == nil || c != 1 || !strings.Contains(lErr.Error(), "GROKBOT_LANG") {
		t.Fatalf("expected invalid GROKBOT_LANG to fail mentioning GROKBOT_LANG, got code=%d err=%v", c, lErr)
	}
	t.Setenv("GROKBOT_LANG", "")

	for _, initCase := range []struct {
		lang        string
		wantComment string
	}{
		{lang: "en", wantComment: "# Grok Bot CLI configuration file"},
		{lang: "zh-CN", wantComment: "# Grok Bot CLI 配置文件"},
		{lang: "zh-TW", wantComment: "# Grok Bot CLI 設定檔"},
		{lang: "ja", wantComment: "# Grok Bot CLI 設定ファイル"},
	} {
		initPath := filepath.Join(t.TempDir(), "init-"+initCase.lang+".toml")
		c, _, _, iErr := runCLICaptured(t, context.Background(), []string{"--config", initPath, "--lang", initCase.lang, "config", "init"})
		if iErr != nil || c != 0 {
			t.Fatalf("config init --lang %s failed: code=%d err=%v", initCase.lang, c, iErr)
		}
		raw, rErr := os.ReadFile(initPath)
		if rErr != nil || !strings.Contains(string(raw), initCase.wantComment) {
			t.Fatalf("config init --lang %s missing localized comment %q (err=%v):\n%s", initCase.lang, initCase.wantComment, rErr, string(raw))
		}
		if _, lErr := loadConfig(initPath, ""); lErr != nil {
			t.Fatalf("config init --lang %s produced unloadable TOML: %v", initCase.lang, lErr)
		}
	}

	// help reads lang from --config, skips config.toml when --lang auto is set, and still succeeds on a corrupt config file.
	if c, helpOut, _, hErr := runCLICaptured(t, context.Background(), []string{"--config", frCfgPath, "help"}); hErr != nil || c != 0 || !strings.Contains(helpOut, "Options globales") {
		t.Fatalf("expected help with French config to render French usage, got code=%d err=%v out=%s", c, hErr, helpOut)
	}
	if c, helpOut, _, hErr := runCLICaptured(t, context.Background(), []string{"--config", frCfgPath, "--lang", "auto", "help"}); hErr != nil || c != 0 || !strings.Contains(helpOut, "Global Options") {
		t.Fatalf("expected help with --lang auto and LC_ALL=C to render English fallback usage, got code=%d err=%v out=%s", c, hErr, helpOut)
	}
	badTOMLPath := filepath.Join(t.TempDir(), "corrupt.toml")
	_ = os.WriteFile(badTOMLPath, []byte("not = [valid\n"), 0o600)
	if c, helpOut, _, hErr := runCLICaptured(t, context.Background(), []string{"--config", badTOMLPath, "help"}); hErr != nil || c != 0 || !strings.Contains(helpOut, "Usage") {
		t.Fatalf("expected help with corrupt TOML config to still exit 0, got code=%d err=%v out=%s", c, hErr, helpOut)
	}
	badLangHelpCfg := filepath.Join(t.TempDir(), "bad-lang-help.toml")
	_ = os.WriteFile(badLangHelpCfg, []byte("lang = \"xx-YY\"\n"), 0o600)
	if c, helpOut, _, hErr := runCLICaptured(t, context.Background(), []string{"--config", badLangHelpCfg, "help"}); hErr != nil || c != 0 || !strings.Contains(helpOut, "Usage") {
		t.Fatalf("expected help with invalid config lang to best-effort fall back and exit 0, got code=%d err=%v out=%s", c, hErr, helpOut)
	}
	if c, _, _, fErr := runCLICaptured(t, context.Background(), []string{"--config", frCfgPath, "config", "init", "--force"}); fErr != nil || c != 0 {
		t.Fatalf("expected config init --force on existing French config to succeed, got code=%d err=%v", c, fErr)
	}
	if rawFrInit, rErr := os.ReadFile(frCfgPath); rErr != nil || !strings.Contains(string(rawFrInit), "# Fichier de configuration CLI Grok Bot") {
		t.Fatalf("expected config init --force to preserve French comments from existing config (err=%v):\n%s", rErr, string(rawFrInit))
	}
}

func TestProxyResolutionMatrix(t *testing.T) {
	backendURL, _ := url.Parse("https://api2.cursor.sh/aiserver.v1.GrokBotService/EnsureSandBox")
	gatewayURL, _ := url.Parse("https://box-123.cursor.sh/api/listAgents")
	httpTarget, _ := url.Parse("http://example.org/resource")
	localURL, _ := url.Parse("http://127.0.0.1:8080/health")

	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("http_proxy", "")
	t.Setenv("ALL_PROXY", "")
	t.Setenv("all_proxy", "")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	// 1. Separate backend/gateway overrides and fixed-proxy bypass rules.
	cfg := ProxyConfig{
		Mode:    "fixed",
		URL:     "127.0.0.1:10808",
		Backend: "none",
		Gateway: "socks5://127.0.0.1:10809",
		NoProxy: "localhost,127.0.0.1,::1",
	}
	if err := validateProxyConfig(&cfg); err != nil {
		t.Fatalf("validateProxyConfig failed: %v", err)
	}
	if p, src, err := resolveProxyForURL(cfg, PlaneBackend, backendURL); err != nil || p != nil || src != "proxy.backend (direct)" {
		t.Fatalf("backend expected direct override, got proxy=%v src=%q err=%v", p, src, err)
	}
	if p, src, err := resolveProxyForURL(cfg, PlaneGateway, gatewayURL); err != nil || p == nil || p.String() != "socks5://127.0.0.1:10809" || src != "proxy.gateway" {
		t.Fatalf("gateway expected socks5 override, got proxy=%v src=%q err=%v", p, src, err)
	}
	if p, src, err := resolveProxyForURL(ProxyConfig{Mode: "fixed", URL: "http://127.0.0.1:10808", NoProxy: "127.0.0.1"}, PlaneGateway, localURL); err != nil || p != nil || src != "no_proxy" {
		t.Fatalf("expected 127.0.0.1 bypass, got proxy=%v src=%q err=%v", p, src, err)
	}
	singleSideFixed := ProxyConfig{Mode: "fixed", Backend: "http://127.0.0.1:10808"}
	if err := validateProxyConfig(&singleSideFixed); err != nil {
		t.Fatalf("expected single-side fixed proxy config to pass validation: %v", err)
	}
	if p, src, err := resolveProxyForURL(singleSideFixed, PlaneBackend, backendURL); err != nil || p == nil || p.String() != "http://127.0.0.1:10808" || src != "proxy.backend" {
		t.Fatalf("expected single-side fixed backend proxy, got proxy=%v src=%q err=%v", p, src, err)
	}
	if p, src, err := resolveProxyForURL(singleSideFixed, PlaneGateway, gatewayURL); err != nil || p != nil || src != "mode=fixed (no url)" {
		t.Fatalf("expected single-side fixed without url to direct-connect gateway, got proxy=%v src=%q err=%v", p, src, err)
	}

	// 2. Environment proxy resolution (env and auto modes) and NO_PROXY merging.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:17890")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:17891")
	t.Setenv("NO_PROXY", ".corp.internal")
	envCfg := ProxyConfig{Mode: "env", NoProxy: "localhost"}
	if p, src, err := resolveProxyForURL(envCfg, PlaneBackend, backendURL); err != nil || p == nil || p.String() != "http://127.0.0.1:17890" || src != "env:HTTPS_PROXY" {
		t.Fatalf("expected env:HTTPS_PROXY, got proxy=%v src=%q err=%v", p, src, err)
	}
	if p, src, err := resolveProxyForURL(envCfg, PlaneBackend, httpTarget); err != nil || p == nil || p.String() != "http://127.0.0.1:17891" || src != "env:HTTP_PROXY" {
		t.Fatalf("expected env:HTTP_PROXY, got proxy=%v src=%q err=%v", p, src, err)
	}
	corpURL, _ := url.Parse("https://git.corp.internal/api")
	if p, src, err := resolveProxyForURL(ProxyConfig{Mode: "auto"}, PlaneBackend, corpURL); err != nil || p != nil || src != "no_proxy" {
		t.Fatalf("expected auto mode NO_PROXY bypass, got proxy=%v src=%q err=%v", p, src, err)
	}

	// 3. Table-driven checks for WinINet multi-protocol parsing and bypass rules.
	sys := SystemProxySettings{
		Enabled:  true,
		Server:   "http=127.0.0.1:10808;https=127.0.0.1:10809;socks=127.0.0.1:10810",
		Override: "localhost;127.*;<local>",
	}
	if got, src, err := resolveFromSystemSettings(sys, gatewayURL, ""); err != nil || got == nil || got.String() != "http://127.0.0.1:10809" || src != "windows-system" {
		t.Fatalf("unexpected WinINet https proxy: %v %q %v", got, src, err)
	}
	if got, _, err := resolveFromSystemSettings(SystemProxySettings{Enabled: true, Server: "socks=socks://127.0.0.1:10810"}, gatewayURL, ""); err != nil || got == nil || got.String() != "socks5://127.0.0.1:10810" {
		t.Fatalf("expected WinINet socks:// rewritten to socks5://, got %v err=%v", got, err)
	}
	intranetURL, _ := url.Parse("http://intranet-host/api")
	if got, src, err := resolveFromSystemSettings(sys, intranetURL, ""); err != nil || got != nil || src != "no_proxy" {
		t.Fatalf("expected <local> bypass, got %v %q %v", got, src, err)
	}
	for _, badSys := range []struct {
		server string
		secret string
	}{
		{"https=winuser:win-nohost-pw@:8080", "win-nohost-pw"},
		{"winuser:win-badport-pw@127.0.0.1:badport", "win-badport-pw"},
	} {
		if _, _, err := resolveFromSystemSettings(SystemProxySettings{Enabled: true, Server: badSys.server}, gatewayURL, ""); err == nil || strings.Contains(err.Error(), badSys.secret) {
			t.Fatalf("expected malformed WinINet proxy to fail without leaking %q, got %v", badSys.secret, err)
		}
	}

	bypassCases := []struct {
		target string
		rules  string
		want   bool
	}{
		{"sub.example.com.:443", "example.com.", true},
		{"example.com:443", ".example.com", true},
		{"[fe80::1%eth0]:80", "fe80::/10", true},
		{"fe80::1%eth0", "fe80::1%eth1", false},
		{"10.24.1.9:8443", "10.0.0.0/8", true},
		{"api.staging.internal:443", "*.staging.*", true},
		{"host.example.com:8080", "host.example.com:9090", false},
		{"anything.example.com", "*", true},
	}
	for _, bc := range bypassCases {
		if got := shouldBypassProxy(bc.target, bc.rules); got != bc.want {
			t.Fatalf("shouldBypassProxy(%q, %q) = %v, want %v", bc.target, bc.rules, got, bc.want)
		}
	}

	// 4. Local proxy port discovery in auto mode (candidate order, above direct, below explicit/env/system proxy, honoring no_proxy).
	origSysProxyFn := readSystemProxySettingsFn
	origLocalProxyAddrs := localAutoProxyAddrs
	t.Cleanup(func() {
		readSystemProxySettingsFn = origSysProxyFn
		localAutoProxyAddrs = origLocalProxyAddrs
	})
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("http_proxy", "")
	t.Setenv("ALL_PROXY", "")
	t.Setenv("all_proxy", "")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	startStubListener := func() net.Listener {
		t.Helper()
		l, lErr := net.Listen("tcp", "127.0.0.1:0")
		if lErr != nil {
			t.Fatalf("listen local auto proxy stub: %v", lErr)
		}
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			for {
				c, aErr := l.Accept()
				if aErr != nil {
					return
				}
				_ = c.Close()
			}
		}()
		return l
	}

	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate closed port: %v", err)
	}
	closedAddr := closedLn.Addr().String()
	_ = closedLn.Close()

	lnPrimary := startStubListener()
	lnSecondary := startStubListener()

	readSystemProxySettingsFn = func() SystemProxySettings { return SystemProxySettings{} }
	localAutoProxyAddrs = []string{closedAddr, lnPrimary.Addr().String(), lnSecondary.Addr().String()}
	wantLocalProxy := "http://" + lnPrimary.Addr().String()

	// End-to-end config --json --debug check verifying candidate order picks the first listening port and exercises debug logging.
	autoTOMLPath := filepath.Join(t.TempDir(), "auto-local.toml")
	if err := os.WriteFile(autoTOMLPath, []byte("[proxy]\nmode = \"auto\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, autoJSON, autoDbg, cliErr := runCLICaptured(t, context.Background(), []string{"--config", autoTOMLPath, "config", "--json", "--debug"})
	if cliErr != nil || code != 0 || !strings.Contains(autoJSON, wantLocalProxy) || !strings.Contains(autoJSON, `"source": "local-auto"`) {
		t.Fatalf("expected config --json to report local-auto: code=%d err=%v out=%s dbg=%s", code, cliErr, autoJSON, autoDbg)
	}

	autoCfg := ProxyConfig{Mode: "auto", NoProxy: "localhost,127.0.0.1,::1"}
	// Hit the in-process probe cache.
	if p, src, err := resolveProxyForURL(autoCfg, PlaneBackend, backendURL); err != nil || p == nil || p.String() != wantLocalProxy || src != "local-auto" {
		t.Fatalf("expected auto mode local-auto discovery, got proxy=%v src=%q err=%v", p, src, err)
	}
	// no_proxy / NO_PROXY bypasses local auto-detected proxy.
	if p, src, err := resolveProxyForURL(autoCfg, PlaneGateway, localURL); err != nil || p != nil || src != "no_proxy" {
		t.Fatalf("expected no_proxy bypass before local-auto, got proxy=%v src=%q err=%v", p, src, err)
	}
	t.Setenv("NO_PROXY", ".cursor.sh")
	if p, src, err := resolveProxyForURL(ProxyConfig{Mode: "auto"}, PlaneBackend, backendURL); err != nil || p != nil || src != "no_proxy" {
		t.Fatalf("expected env NO_PROXY bypass before local-auto, got proxy=%v src=%q err=%v", p, src, err)
	}
	t.Setenv("NO_PROXY", "")

	// Non-auto modes do not probe local proxy ports.
	if p, src, err := resolveProxyForURL(ProxyConfig{Mode: "system"}, PlaneBackend, backendURL); err != nil || p != nil || src != "direct (system proxy off)" {
		t.Fatalf("expected mode=system not to use local-auto, got proxy=%v src=%q err=%v", p, src, err)
	}
	if p, src, err := resolveProxyForURL(ProxyConfig{Mode: "env"}, PlaneBackend, backendURL); err != nil || p != nil || src != "direct (env empty)" {
		t.Fatalf("expected mode=env not to use local-auto, got proxy=%v src=%q err=%v", p, src, err)
	}

	// Enabled system proxy takes precedence over local discovery.
	readSystemProxySettingsFn = func() SystemProxySettings {
		return SystemProxySettings{Enabled: true, Server: "127.0.0.1:10808"}
	}
	if p, src, err := resolveProxyForURL(autoCfg, PlaneBackend, backendURL); err != nil || p == nil || p.String() != "http://127.0.0.1:10808" || src != "windows-system" {
		t.Fatalf("expected windows-system to take precedence over local-auto, got proxy=%v src=%q err=%v", p, src, err)
	}

	// Fall back to direct when no candidate port is listening.
	readSystemProxySettingsFn = func() SystemProxySettings { return SystemProxySettings{} }
	localAutoProxyAddrs = []string{closedAddr}
	if p, src, err := resolveProxyForURL(autoCfg, PlaneBackend, backendURL); err != nil || p != nil || src != "direct (system proxy off)" {
		t.Fatalf("expected closed local proxy ports to fall back to direct, got proxy=%v src=%q err=%v", p, src, err)
	}
	// Empty candidate list also falls back to direct.
	localAutoProxyAddrs = nil
	if p, src, err := resolveProxyForURL(autoCfg, PlaneBackend, backendURL); err != nil || p != nil || src != "direct (system proxy off)" {
		t.Fatalf("expected empty localAutoProxyAddrs to fall back to direct, got proxy=%v src=%q err=%v", p, src, err)
	}
}
