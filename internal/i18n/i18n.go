package i18n

import (
	"embed"
	"errors"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/BurntSushi/toml"
	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

//go:embed locales/active.*.toml
var localeFS embed.FS

// Vars holds template variables passed to localized messages.
type Vars = map[string]any

// Summary describes the active display locale and where it came from.
type Summary struct {
	Locale string `json:"locale"`
	Source string `json:"source"`
}

// ConfigureOptions configures locale resolution priority.
type ConfigureOptions struct {
	FlagLang      string
	EnvLang       string
	ConfigLang    string
	SystemLocales []string
}

var supportedLocales = []string{
	"en",
	"zh-CN",
	"zh-TW",
	"bn",
	"cs",
	"da",
	"de",
	"el",
	"es",
	"fi",
	"fr",
	"hi",
	"hu",
	"it",
	"ja",
	"ko",
	"mr",
	"nb",
	"nl",
	"pl",
	"pt",
	"pt-PT",
	"ru",
	"sl",
	"sv",
	"ta",
	"te",
	"th",
	"tr",
	"uk",
	"ur",
	"vi",
}

var (
	supportedTags []language.Tag
	localeMatcher language.Matcher

	cacheMu        sync.Mutex
	localizerCache = map[string]*goi18n.Localizer{}

	activeState atomic.Pointer[state]
)

type state struct {
	summary   Summary
	localizer *goi18n.Localizer
}

func init() {
	supportedTags = make([]language.Tag, len(supportedLocales))
	for i, loc := range supportedLocales {
		supportedTags[i] = language.MustParse(loc)
	}
	localeMatcher = language.NewMatcher(supportedTags)
	ResetDefault()
}

// SupportedLocales returns a copy of the canonical supported locale tags.
func SupportedLocales() []string {
	out := make([]string, len(supportedLocales))
	copy(out, supportedLocales)
	return out
}

func loadLocalizer(canonical string) (*goi18n.Localizer, error) {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	if loc, ok := localizerCache[canonical]; ok {
		return loc, nil
	}

	bundle := goi18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("toml", toml.Unmarshal)
	if _, err := bundle.LoadMessageFileFS(localeFS, "locales/active.en.toml"); err != nil {
		return nil, err
	}
	if canonical != "en" {
		if _, err := bundle.LoadMessageFileFS(localeFS, "locales/active."+canonical+".toml"); err != nil {
			return nil, err
		}
	}

	var loc *goi18n.Localizer
	if canonical == "en" {
		loc = goi18n.NewLocalizer(bundle, "en")
	} else {
		loc = goi18n.NewLocalizer(bundle, canonical, "en")
	}
	localizerCache[canonical] = loc
	return loc, nil
}

func currentState() *state {
	if s := activeState.Load(); s != nil {
		return s
	}
	ResetDefault()
	return activeState.Load()
}

// ResetDefault resets the active locale to the default English fallback.
func ResetDefault() {
	loc, err := loadLocalizer("en")
	if err != nil {
		bundle := goi18n.NewBundle(language.English)
		loc = goi18n.NewLocalizer(bundle, "en")
	}
	activeState.Store(&state{
		summary:   Summary{Locale: "en", Source: "default"},
		localizer: loc,
	})
}

// Current returns the currently active locale and resolution source.
func Current() Summary {
	return currentState().summary
}

func cleanLocaleToken(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if before, _, ok := strings.Cut(s, "@"); ok {
		s = before
	}
	if before, _, ok := strings.Cut(s, "."); ok {
		s = before
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "_", "-"))
	if s == "" || strings.EqualFold(s, "C") || strings.EqualFold(s, "POSIX") {
		return ""
	}
	return s
}

func matchLocale(raw string) (string, bool) {
	cleaned := cleanLocaleToken(raw)
	if cleaned == "" {
		return "", false
	}
	tag, err := language.Parse(cleaned)
	if err != nil {
		return "", false
	}
	reqBase, _ := tag.Base()
	if reqBase.String() == "yue" {
		script, _ := tag.Script()
		switch script.String() {
		case "Hans":
			return "zh-CN", true
		case "Hant":
			return "zh-TW", true
		default:
			return "", false
		}
	}
	_, idx, conf := localeMatcher.Match(tag)
	if conf < language.High {
		return "", false
	}
	matchedBase, _ := supportedTags[idx].Base()
	if reqBase != matchedBase &&
		!(reqBase.String() == "no" && matchedBase.String() == "nb") &&
		!(reqBase.String() == "cmn" && matchedBase.String() == "zh") {
		return "", false
	}
	return supportedLocales[idx], true
}

// NormalizeExplicitLocale validates an explicit language setting ("auto" or a supported locale tag).
func NormalizeExplicitLocale(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.EqualFold(trimmed, "auto") {
		return "auto", nil
	}
	if canonical, ok := matchLocale(trimmed); ok {
		return canonical, nil
	}
	return "", Errf("err_invalid_locale", Vars{
		"Value":     trimmed,
		"Supported": strings.Join(supportedLocales, ", "),
	})
}

// Configure resolves and installs the active locale according to explicit overrides and OS preferences.
func Configure(opts ConfigureOptions) (Summary, error) {
	explicit := []struct {
		raw    string
		source string
		target string
	}{
		{opts.FlagLang, "--lang", "--lang"},
		{opts.EnvLang, "env:GROKBOT_LANG", "GROKBOT_LANG"},
		{opts.ConfigLang, "config.lang", "lang"},
	}

	resolvedLocale := ""
	resolvedSource := ""

	for _, item := range explicit {
		trimmed := strings.TrimSpace(item.raw)
		if trimmed == "" {
			continue
		}
		if strings.EqualFold(trimmed, "auto") {
			break
		}
		canonical, ok := matchLocale(trimmed)
		if !ok {
			return Summary{}, Errf("err_invalid_locale_source", Vars{
				"Target":    item.target,
				"Value":     trimmed,
				"Supported": strings.Join(supportedLocales, ", "),
			})
		}
		resolvedLocale = canonical
		resolvedSource = item.source
		break
	}

	if resolvedLocale == "" {
		for _, candidate := range opts.SystemLocales {
			if canonical, ok := matchLocale(candidate); ok {
				resolvedLocale = canonical
				resolvedSource = "os"
				break
			}
		}
	}

	if resolvedLocale == "" {
		resolvedLocale = "en"
		resolvedSource = "default"
	}

	loc, err := loadLocalizer(resolvedLocale)
	if err != nil {
		return Summary{}, err
	}
	summary := Summary{Locale: resolvedLocale, Source: resolvedSource}
	activeState.Store(&state{summary: summary, localizer: loc})
	return summary, nil
}

func localize(id string, count any, data Vars) string {
	st := currentState()
	msg, err := st.localizer.Localize(&goi18n.LocalizeConfig{
		MessageID:    id,
		PluralCount:  count,
		TemplateData: data,
	})
	if msg != "" {
		return msg
	}
	if err != nil {
		return id
	}
	return id
}

// T returns the localized string for message id.
func T(id string) string {
	return localize(id, nil, nil)
}

// Tf returns the localized string for message id formatted with template data.
func Tf(id string, data Vars) string {
	return localize(id, nil, data)
}

// Tn returns the pluralized localized string for message id.
func Tn(id string, count any, data Vars) string {
	return localize(id, count, data)
}

// Err returns an error with the localized string for message id.
func Err(id string) error {
	return errors.New(T(id))
}

// Errf returns an error with the localized formatted string for message id.
func Errf(id string, data Vars) error {
	return errors.New(Tf(id, data))
}

// Errn returns an error with the localized pluralized string for message id.
func Errn(id string, count any, data Vars) error {
	return errors.New(Tn(id, count, data))
}

type wrappedError struct {
	msg string
	err error
}

func (e *wrappedError) Error() string { return e.msg }
func (e *wrappedError) Unwrap() error { return e.err }

// Wrapf formats a localized message while preserving err in the Unwrap chain.
func Wrapf(id string, data Vars, err error) error {
	msg := Tf(id, data)
	if err == nil {
		return errors.New(msg)
	}
	return &wrappedError{msg: msg, err: err}
}
