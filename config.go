package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"grokbot/internal/i18n"
	"grokbot/internal/platform"
)

const defaultBackendURL = "https://api2.cursor.sh"

type ProxyConfig struct {
	Mode    string `toml:"mode" json:"mode"`
	URL     string `toml:"url" json:"url"`
	Backend string `toml:"backend" json:"backend"`
	Gateway string `toml:"gateway" json:"gateway"`
	NoProxy string `toml:"no_proxy" json:"noProxy"`
}

type Config struct {
	AppDataDir string      `toml:"app_data_dir" json:"appDataDir"`
	BackendURL string      `toml:"backend_url" json:"backendUrl"`
	Lang       string      `toml:"lang" json:"lang,omitempty"`
	LogLevel   string      `toml:"log_level" json:"logLevel,omitempty"`
	Proxy      ProxyConfig `toml:"proxy" json:"proxy"`

	ConfigPath   string `toml:"-" json:"configPath"`
	ConfigLoaded bool   `toml:"-" json:"configLoaded"`
}

func defaultConfig() Config {
	return Config{
		BackendURL: defaultBackendURL,
		Proxy: ProxyConfig{
			Mode:    "auto",
			NoProxy: "localhost,127.0.0.1,::1",
		},
	}
}

func defaultConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", i18n.Err("err_home_dir_unknown")
	}
	return filepath.Join(home, ".grokbot", "config.toml"), nil
}

func resolveConfigPath(flagPath string) (path string, explicit bool) {
	if strings.TrimSpace(flagPath) != "" {
		return strings.TrimSpace(flagPath), true
	}
	if envPath := strings.TrimSpace(os.Getenv("GROKBOT_CONFIG")); envPath != "" {
		return envPath, true
	}
	primary, err := defaultConfigPath()
	if err == nil {
		if _, statErr := os.Stat(primary); statErr == nil {
			return primary, false
		}
	}
	if exe, exeErr := os.Executable(); exeErr == nil {
		sibling := filepath.Join(filepath.Dir(exe), "grokbot.toml")
		if _, statErr := os.Stat(sibling); statErr == nil {
			return sibling, false
		}
	}
	return primary, false
}

func readConfigLangBestEffort(flagPath string) string {
	cfgPath, _ := resolveConfigPath(flagPath)
	if cfgPath == "" {
		return ""
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return ""
	}
	var probe struct {
		Lang string `toml:"lang"`
	}
	if _, err := toml.Decode(string(data), &probe); err != nil {
		return ""
	}
	return strings.TrimSpace(probe.Lang)
}

func loadConfig(flagPath string, proxyOverride string) (Config, error) {
	cfg := defaultConfig()
	cfgPath, explicit := resolveConfigPath(flagPath)
	cfg.ConfigPath = cfgPath

	if cfgPath != "" {
		data, readErr := os.ReadFile(cfgPath)
		if readErr != nil {
			if explicit || !errors.Is(readErr, os.ErrNotExist) {
				return cfg, i18n.Wrapf("err_config_read", i18n.Vars{"Path": cfgPath, "Err": readErr}, readErr)
			}
		} else {
			md, decErr := toml.Decode(string(data), &cfg)
			if decErr != nil {
				return cfg, i18n.Wrapf("err_config_parse", i18n.Vars{"Path": cfgPath, "Err": decErr}, decErr)
			}
			if undecoded := md.Undecoded(); len(undecoded) > 0 {
				keys := make([]string, 0, len(undecoded))
				for _, k := range undecoded {
					keys = append(keys, k.String())
				}
				return cfg, i18n.Errf("err_config_unknown_keys", i18n.Vars{"Path": cfgPath, "Keys": strings.Join(keys, ", ")})
			}
			cfg.ConfigLoaded = true
		}
	}

	if err := applyProxyOverride(&cfg.Proxy, proxyOverride); err != nil {
		return cfg, err
	}

	cfg.BackendURL = strings.TrimRight(strings.TrimSpace(cfg.BackendURL), "/")
	if cfg.BackendURL == "" {
		cfg.BackendURL = defaultBackendURL
	}
	cfg.AppDataDir = strings.TrimSpace(cfg.AppDataDir)
	cfg.Lang = strings.TrimSpace(cfg.Lang)
	if cfg.Lang != "" {
		normLang, lErr := i18n.NormalizeExplicitLocale(cfg.Lang)
		if lErr != nil {
			return cfg, i18n.Wrapf("err_config_lang", i18n.Vars{"Err": lErr}, lErr)
		}
		cfg.Lang = normLang
	}
	cfg.LogLevel = strings.TrimSpace(cfg.LogLevel)
	if cfg.LogLevel != "" {
		lvl, lErr := parseLogLevel(cfg.LogLevel)
		if lErr != nil {
			return cfg, i18n.Wrapf("err_config_log_level", i18n.Vars{"Err": lErr}, lErr)
		}
		cfg.LogLevel = lvl.String()
	}

	if err := validateProxyConfig(&cfg.Proxy); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func applyProxyOverride(p *ProxyConfig, raw string) error {
	override := strings.TrimSpace(raw)
	if override == "" {
		return nil
	}
	lower := strings.ToLower(override)
	switch lower {
	case "direct", "none", "off":
		p.Mode = "direct"
		p.URL = ""
		p.Backend = ""
		p.Gateway = ""
	case "system", "env", "auto":
		p.Mode = lower
		if lower != "auto" {
			p.URL = ""
		}
		p.Backend = ""
		p.Gateway = ""
	default:
		u, err := parseProxyServerURL(override)
		if err != nil {
			return i18n.Wrapf("err_proxy_flag_invalid", i18n.Vars{"Err": err}, err)
		}
		p.Mode = "fixed"
		p.URL = u.String()
		p.Backend = ""
		p.Gateway = ""
	}
	return nil
}

func validateProxyConfig(p *ProxyConfig) error {
	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	if mode == "" {
		mode = "auto"
	}
	switch mode {
	case "auto", "fixed", "system", "env", "direct":
		p.Mode = mode
	case "none", "off":
		p.Mode = "direct"
	default:
		return i18n.Errf("err_proxy_mode_invalid", i18n.Vars{"Value": p.Mode})
	}

	p.URL = strings.TrimSpace(p.URL)
	p.Backend = strings.TrimSpace(p.Backend)
	p.Gateway = strings.TrimSpace(p.Gateway)
	p.NoProxy = strings.TrimSpace(p.NoProxy)

	if p.URL != "" {
		u, err := parseProxyServerURL(p.URL)
		if err != nil {
			return i18n.Wrapf("err_proxy_url_invalid", i18n.Vars{"Err": err}, err)
		}
		p.URL = u.String()
	}
	if p.Mode == "fixed" && p.URL == "" && p.Backend == "" && p.Gateway == "" {
		return i18n.Err("err_proxy_fixed_requires_url")
	}

	var err error
	if p.Backend, err = parseTargetProxy("proxy.backend", p.Backend); err != nil {
		return err
	}
	if p.Gateway, err = parseTargetProxy("proxy.gateway", p.Gateway); err != nil {
		return err
	}
	return nil
}

func parseTargetProxy(field, raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	switch lower := strings.ToLower(v); lower {
	case "direct", "none", "off":
		return "direct", nil
	case "system", "env":
		return lower, nil
	default:
		u, err := parseProxyServerURL(v)
		if err != nil {
			return "", i18n.Wrapf("err_proxy_target_invalid", i18n.Vars{"Field": field, "Err": err}, err)
		}
		return u.String(), nil
	}
}

func redactProxyField(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	switch strings.ToLower(v) {
	case "auto", "fixed", "system", "env", "direct", "none", "off":
		return v
	}
	if u, err := parseProxyServerURL(v); err == nil && u != nil {
		return sanitizeURLForLog(u.String())
	}
	return "(invalid-url)"
}

func redactedProxyConfig(p ProxyConfig) ProxyConfig {
	p.URL = redactProxyField(p.URL)
	p.Backend = redactProxyField(p.Backend)
	p.Gateway = redactProxyField(p.Gateway)
	return p
}

func resolveAppDataDir(cfg Config) (string, error) {
	if cfg.AppDataDir != "" {
		return cfg.AppDataDir, nil
	}
	return platform.DefaultAppDataDir()
}

func writeDefaultConfigFile(targetPath string, force bool) (string, error) {
	path := strings.TrimSpace(targetPath)
	if path == "" {
		var err error
		path, err = defaultConfigPath()
		if err != nil {
			return "", err
		}
	}
	if !force {
		if _, err := os.Stat(path); err == nil {
			return path, i18n.Errf("err_config_exists", i18n.Vars{"Path": path})
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", i18n.Wrapf("err_config_mkdir", i18n.Vars{"Err": err}, err)
	}
	tmpl := i18n.T("template_config")
	if !strings.HasSuffix(tmpl, "\n") {
		tmpl += "\n"
	}
	if err := os.WriteFile(path, []byte(tmpl), 0o600); err != nil {
		return "", i18n.Wrapf("err_config_write", i18n.Vars{"Err": err}, err)
	}
	return path, nil
}
