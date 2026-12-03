package i18n

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"text/template"

	"github.com/BurntSushi/toml"
	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

var templateFieldPattern = regexp.MustCompile(`\{\{\.([A-Za-z0-9_]+)\}\}`)

func extractTemplateFields(src string) []string {
	matches := templateFieldPattern.FindAllStringSubmatch(src, -1)
	seen := map[string]bool{}
	var out []string
	for _, m := range matches {
		if len(m) >= 2 && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

func TestCatalogIntegrity(t *testing.T) {
	enRaw, err := localeFS.ReadFile("locales/active.en.toml")
	if err != nil {
		t.Fatalf("read active.en.toml: %v", err)
	}
	var enCatalog map[string]map[string]string
	if err := toml.Unmarshal(enRaw, &enCatalog); err != nil {
		t.Fatalf("parse active.en.toml: %v", err)
	}
	enKeys := make([]string, 0, len(enCatalog))
	for k := range enCatalog {
		enKeys = append(enKeys, k)
	}
	slices.Sort(enKeys)

	enVarsByKey := make(map[string][]string, len(enCatalog))
	enSampleDataByKey := make(map[string]Vars, len(enCatalog))
	for _, key := range enKeys {
		forms := enCatalog[key]
		if len(forms) == 0 {
			t.Fatalf("en key %q has no forms", key)
		}
		var canonicalVars []string
		first := true
		for formName, text := range forms {
			if _, pErr := template.New(key + "." + formName).Option("missingkey=error").Parse(text); pErr != nil {
				t.Fatalf("en %s.%s template parse error: %v", key, formName, pErr)
			}
			vars := extractTemplateFields(text)
			if first {
				canonicalVars = vars
				first = false
			} else if !slices.Equal(canonicalVars, vars) {
				t.Fatalf("en key %s form %s vars %v != %v", key, formName, vars, canonicalVars)
			}
		}
		enVarsByKey[key] = canonicalVars
		data := Vars{}
		for _, v := range canonicalVars {
			if v == "Limit" || v == "Unread" || v == "Status" || v == "Part" || v == "Code" {
				data[v] = 42
			} else {
				data[v] = "val_" + v
			}
		}
		enSampleDataByKey[key] = data
	}

	pluralTestCounts := []int{0, 1, 2, 3, 5, 11, 21, 100, 1000000}

	for _, loc := range SupportedLocales() {
		t.Run(loc, func(t *testing.T) {
			path := "locales/active." + loc + ".toml"
			raw, rErr := localeFS.ReadFile(path)
			if rErr != nil {
				t.Fatalf("read %s: %v", path, rErr)
			}
			var catalog map[string]map[string]string
			if uErr := toml.Unmarshal(raw, &catalog); uErr != nil {
				t.Fatalf("parse %s: %v", path, uErr)
			}

			var keys []string
			for k := range catalog {
				keys = append(keys, k)
			}
			slices.Sort(keys)

			for _, ek := range enKeys {
				if _, ok := catalog[ek]; !ok {
					t.Errorf("%s missing key %q", path, ek)
				}
			}
			for _, k := range keys {
				if _, ok := enCatalog[k]; !ok {
					t.Errorf("%s has unexpected extra key %q", path, k)
				}
			}
			if t.Failed() {
				return
			}

			bundle := goi18n.NewBundle(language.English)
			bundle.RegisterUnmarshalFunc("toml", toml.Unmarshal)
			if _, err := bundle.LoadMessageFileFS(localeFS, "locales/active.en.toml"); err != nil {
				t.Fatalf("load en into bundle: %v", err)
			}
			if loc != "en" {
				if _, err := bundle.LoadMessageFileFS(localeFS, path); err != nil {
					t.Fatalf("load %s into bundle: %v", path, err)
				}
			}
			localizer := goi18n.NewLocalizer(bundle, loc, "en")

			for _, key := range enKeys {
				forms := catalog[key]
				if len(forms) == 0 || strings.TrimSpace(forms["other"]) == "" {
					t.Fatalf("%s key %q missing non-empty 'other' form", path, key)
				}
				wantVars := enVarsByKey[key]
				for formName, text := range forms {
					if _, pErr := template.New(loc + "." + key + "." + formName).Option("missingkey=error").Parse(text); pErr != nil {
						t.Fatalf("%s %s.%s template parse error: %v", path, key, formName, pErr)
					}
					gotVars := extractTemplateFields(text)
					if !slices.Equal(gotVars, wantVars) {
						t.Fatalf("%s %s.%s vars %v != en vars %v", path, key, formName, gotVars, wantVars)
					}
				}

				data := enSampleDataByKey[key]
				if len(enCatalog[key]) > 1 {
					for _, cnt := range pluralTestCounts {
						d := maps.Clone(data)
						d["Limit"] = cnt
						out, lErr := localizer.Localize(&goi18n.LocalizeConfig{
							MessageID:    key,
							PluralCount:  cnt,
							TemplateData: d,
						})
						if lErr != nil {
							t.Fatalf("%s pluralize %s (%d) error: %v", path, key, cnt, lErr)
						}
						if out == "" || strings.Contains(out, "<no value>") {
							t.Fatalf("%s pluralize %s (%d) bad output: %q", path, key, cnt, out)
						}
					}
				} else {
					out, lErr := localizer.Localize(&goi18n.LocalizeConfig{
						MessageID:    key,
						TemplateData: data,
					})
					if lErr != nil {
						t.Fatalf("%s localize %s error: %v", path, key, lErr)
					}
					if out == "" || strings.Contains(out, "<no value>") {
						t.Fatalf("%s localize %s bad output: %q", path, key, out)
					}
				}
			}

			// Validate that template_config decodes cleanly as TOML with the expected schema.
			tmplText := catalog["template_config"]["other"]
			var cfgProbe struct {
				AppDataDir string `toml:"app_data_dir"`
				BackendURL string `toml:"backend_url"`
				Lang       string `toml:"lang"`
				LogLevel   string `toml:"log_level"`
				Proxy      struct {
					Mode    string `toml:"mode"`
					URL     string `toml:"url"`
					Backend string `toml:"backend"`
					Gateway string `toml:"gateway"`
					NoProxy string `toml:"no_proxy"`
				} `toml:"proxy"`
			}
			md, decErr := toml.Decode(tmplText, &cfgProbe)
			if decErr != nil {
				t.Fatalf("%s template_config failed TOML decode: %v", path, decErr)
			}
			if undec := md.Undecoded(); len(undec) > 0 {
				t.Fatalf("%s template_config has unknown TOML keys: %v", path, undec)
			}
			if cfgProbe.BackendURL != "https://api2.cursor.sh" || cfgProbe.Proxy.Mode != "auto" || cfgProbe.Proxy.NoProxy != "localhost,127.0.0.1,::1" {
				t.Fatalf("%s template_config has unexpected defaults: %+v", path, cfgProbe)
			}
		})
	}
}

func TestMatchLocaleAndNormalization(t *testing.T) {
	t.Cleanup(ResetDefault)

	matched := []struct {
		raw  string
		want string
	}{
		{"zh", "zh-CN"},
		{"zh-CN", "zh-CN"},
		{"zh_CN.UTF-8", "zh-CN"},
		{"zh-Hans", "zh-CN"},
		{"zh-Hans-SG", "zh-CN"},
		{"zh-Hans-MO", "zh-CN"},
		{"zh-SG", "zh-CN"},
		{"cmn", "zh-CN"},
		{"cmn-CN", "zh-CN"},
		{"cmn-Hans", "zh-CN"},
		{"cmn-SG", "zh-CN"},
		{"yue-CN", "zh-CN"},
		{"yue-Hans", "zh-CN"},
		{"yue-Hans-CN", "zh-CN"},
		{"zh-TW", "zh-TW"},
		{"zh_TW.UTF-8", "zh-TW"},
		{"zh-Hant", "zh-TW"},
		{"zh-Hant-TW", "zh-TW"},
		{"zh-HK", "zh-TW"},
		{"zh-Hant-HK", "zh-TW"},
		{"zh-MO", "zh-TW"},
		{"zh-Hant-MO", "zh-TW"},
		{"cmn-TW", "zh-TW"},
		{"cmn-Hant", "zh-TW"},
		{"cmn-HK", "zh-TW"},
		{"cmn-MO", "zh-TW"},
		{"yue", "zh-TW"},
		{"yue-HK", "zh-TW"},
		{"yue-MO", "zh-TW"},
		{"yue-Hant", "zh-TW"},
		{"yue-Hant-HK", "zh-TW"},
		{"en", "en"},
		{"en-US", "en"},
		{"en_GB.UTF-8", "en"},
		{"pt", "pt"},
		{"pt-BR", "pt"},
		{"pt-PT", "pt-PT"},
		{"pt-AO", "pt-PT"},
		{"no", "nb"},
		{"nb", "nb"},
		{"nb_NO.UTF-8", "nb"},
		{"fr-CA", "fr"},
		{"es-MX", "es"},
		{"es-419", "es"},
		{"de-CH", "de"},
		{"de_AT@euro", "de"},
		{"ja_JP.UTF-8", "ja"},
		{"ko_KR.UTF-8", "ko"},
		{"ru_RU.UTF-8", "ru"},
	}
	for _, tc := range matched {
		got, ok := matchLocale(tc.raw)
		if !ok || got != tc.want {
			t.Errorf("matchLocale(%q) = (%q, %v), want (%q, true)", tc.raw, got, ok, tc.want)
		}
	}

	rejected := []string{
		"", "   ", "C", "POSIX", "C.UTF-8",
		"yue-Latn",
		"nn", "kk", "kk-KZ", "uz", "ky", "tg", "tk",
		"ne", "ar", "id", "he", "af", "ha", "sw", "be", "az",
		"xx", "not-a-locale-tag-!!!",
	}
	for _, raw := range rejected {
		if got, ok := matchLocale(raw); ok {
			t.Errorf("matchLocale(%q) = (%q, true), want (_, false)", raw, got)
		}
	}
}

func TestConfigurePriorityAndErrors(t *testing.T) {
	t.Cleanup(ResetDefault)

	// Default fallback when OS locales have no supported match.
	sum, err := Configure(ConfigureOptions{
		SystemLocales: []string{"C.UTF-8", "kk-KZ", "id-ID"},
	})
	if err != nil || sum.Locale != "en" || sum.Source != "default" {
		t.Fatalf("unexpected fallback Configure: sum=%+v err=%v", sum, err)
	}

	// OS list skips unsupported candidates and picks first supported one.
	sum, err = Configure(ConfigureOptions{
		SystemLocales: []string{"kk-KZ", "id-ID", "zh-HK", "ja-JP"},
	})
	if err != nil || sum.Locale != "zh-TW" || sum.Source != "os" {
		t.Fatalf("unexpected OS Configure: sum=%+v err=%v", sum, err)
	}

	// Config beats OS.
	sum, err = Configure(ConfigureOptions{
		ConfigLang:    "zh_CN.UTF-8",
		SystemLocales: []string{"ja-JP"},
	})
	if err != nil || sum.Locale != "zh-CN" || sum.Source != "config.lang" {
		t.Fatalf("unexpected config Configure: sum=%+v err=%v", sum, err)
	}

	// Env beats config.
	sum, err = Configure(ConfigureOptions{
		EnvLang:       "fr-CA",
		ConfigLang:    "zh-CN",
		SystemLocales: []string{"ja-JP"},
	})
	if err != nil || sum.Locale != "fr" || sum.Source != "env:GROKBOT_LANG" {
		t.Fatalf("unexpected env Configure: sum=%+v err=%v", sum, err)
	}

	// Flag beats env and config.
	sum, err = Configure(ConfigureOptions{
		FlagLang:      "pt-BR",
		EnvLang:       "fr",
		ConfigLang:    "zh-CN",
		SystemLocales: []string{"ja-JP"},
	})
	if err != nil || sum.Locale != "pt" || sum.Source != "--lang" {
		t.Fatalf("unexpected flag Configure: sum=%+v err=%v", sum, err)
	}

	// --lang auto skips env and config and resolves via OS / default.
	sum, err = Configure(ConfigureOptions{
		FlagLang:      "auto",
		EnvLang:       "fr",
		ConfigLang:    "zh-CN",
		SystemLocales: []string{"de-AT"},
	})
	if err != nil || sum.Locale != "de" || sum.Source != "os" {
		t.Fatalf("unexpected auto Configure: sum=%+v err=%v", sum, err)
	}

	// Invalid explicit setting returns error naming source & value without mutating active state.
	before := Current()
	for _, bad := range []struct {
		opts   ConfigureOptions
		needle string
	}{
		{ConfigureOptions{FlagLang: "id-ID", EnvLang: "en"}, "--lang"},
		{ConfigureOptions{EnvLang: "ne"}, "GROKBOT_LANG"},
		{ConfigureOptions{ConfigLang: "kk"}, "lang"},
	} {
		if _, err := Configure(bad.opts); err == nil || !strings.Contains(err.Error(), bad.needle) {
			t.Fatalf("expected error containing %q for %+v, got %v", bad.needle, bad.opts, err)
		}
		if after := Current(); after != before {
			t.Fatalf("failed Configure mutated state from %+v to %+v", before, after)
		}
	}

	if got, err := NormalizeExplicitLocale(""); err != nil || got != "" {
		t.Fatalf("NormalizeExplicitLocale(\"\") = (%q, %v)", got, err)
	}
	if got, err := NormalizeExplicitLocale("zh-cn"); err != nil || got != "zh-CN" {
		t.Fatalf("NormalizeExplicitLocale(\"zh-cn\") = (%q, %v)", got, err)
	}
	if got, err := NormalizeExplicitLocale("zh-tw"); err != nil || got != "zh-TW" {
		t.Fatalf("NormalizeExplicitLocale(\"zh-tw\") = (%q, %v)", got, err)
	}
	if got, err := NormalizeExplicitLocale("zh-HK"); err != nil || got != "zh-TW" {
		t.Fatalf("NormalizeExplicitLocale(\"zh-HK\") = (%q, %v)", got, err)
	}
	if got, err := NormalizeExplicitLocale("auto"); err != nil || got != "auto" {
		t.Fatalf("NormalizeExplicitLocale(auto) = (%q, %v)", got, err)
	}
	if _, err := NormalizeExplicitLocale("id-ID"); err == nil {
		t.Fatalf("expected NormalizeExplicitLocale(id-ID) to fail")
	}

	sentinel := errors.New("boom")
	wrapped := Wrapf("err_card_not_found", Vars{"EntryID": "e-wrap"}, sentinel)
	if !errors.Is(wrapped, sentinel) || !strings.Contains(wrapped.Error(), "e-wrap") {
		t.Fatalf("Wrapf failed to preserve sentinel or format message: %v", wrapped)
	}
	wrappedNil := Wrapf("err_card_not_found", Vars{"EntryID": "e-nil"}, nil)
	if wrappedNil == nil || !strings.Contains(wrappedNil.Error(), "e-nil") || errors.Is(wrappedNil, sentinel) {
		t.Fatalf("Wrapf(nil) unexpected result: %v", wrappedNil)
	}

	var cErr error = customWrapErr{code: 42}
	wrappedCustom := Wrapf("err_card_not_found", Vars{"EntryID": "e-as"}, cErr)
	var gotCustom customWrapErr
	if !errors.As(wrappedCustom, &gotCustom) || gotCustom.code != 42 {
		t.Fatalf("Wrapf failed errors.As: gotCustom=%+v err=%v", gotCustom, wrappedCustom)
	}
}

type customWrapErr struct{ code int }

func (e customWrapErr) Error() string { return fmt.Sprintf("custom %d", e.code) }

func TestConcurrentLocalize(t *testing.T) {
	t.Cleanup(ResetDefault)

	locales := []string{"en", "zh-CN", "zh-TW", "ja", "ru"}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for j := range 50 {
				if j%10 == 0 {
					loc := locales[(worker+j)%len(locales)]
					_, _ = Configure(ConfigureOptions{FlagLang: loc})
				}
				_ = Current()
				if s := T("health_ok"); s == "" {
					t.Errorf("empty T(health_ok)")
				}
				if s := Tf("asar_mcp_desc_with_server", Vars{"Description": "search", "ServerDisplayName": "GitHub"}); s == "" {
					t.Errorf("empty Tf")
				}
				if s := Tn("err_response_too_large", j+1, Vars{"Limit": j + 1}); s == "" {
					t.Errorf("empty Tn")
				}
				if e := Err("err_canceled"); e == nil || e.Error() == "" {
					t.Errorf("empty Err")
				}
				if e := Errf("err_card_not_found", Vars{"EntryID": fmt.Sprintf("e-%d", j)}); e == nil || e.Error() == "" {
					t.Errorf("empty Errf")
				}
				if e := Errn("err_sse_event_too_large", j+1, Vars{"Limit": j + 1}); e == nil || e.Error() == "" {
					t.Errorf("empty Errn")
				}
			}
		}(i)
	}
	wg.Wait()
}
