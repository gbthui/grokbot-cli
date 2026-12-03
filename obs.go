package main

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"grokbot/internal/i18n"
)

// buildMode can be overridden at build time via -ldflags "-X main.buildMode=debug"; defaults to "release".
var buildMode = "release"

type obsLevel int32

const (
	obsLevelSilent obsLevel = 0
	obsLevelWarn   obsLevel = 1
	obsLevelDebug  obsLevel = 2
)

func (l obsLevel) String() string {
	switch l {
	case obsLevelSilent:
		return "silent"
	case obsLevelDebug:
		return "debug"
	default:
		return "warn"
	}
}

type obsFormat int32

const (
	obsFormatText obsFormat = 0
	obsFormatJSON obsFormat = 1
)

func (f obsFormat) String() string {
	if f == obsFormatJSON {
		return "json"
	}
	return "text"
}

type ObsConfigSummary struct {
	BuildMode string `json:"buildMode"`
	Level     string `json:"level"`
	Format    string `json:"format"`
	Source    string `json:"source"`
}

type observer struct {
	summary ObsConfigSummary
	level   obsLevel
	handler slog.Handler
}

var (
	activeObserver    atomic.Pointer[observer]
	obsStderrOverride atomic.Pointer[io.Writer]
)

func init() {
	resetDefaultObserver()
}

func currentObsWriter() io.Writer {
	if p := obsStderrOverride.Load(); p != nil && *p != nil {
		return *p
	}
	return os.Stderr
}

func setObsTestWriter(w io.Writer) {
	if w == nil {
		obsStderrOverride.Store(nil)
		return
	}
	obsStderrOverride.Store(&w)
}

func effectiveBuildMode() string {
	if strings.EqualFold(strings.TrimSpace(buildMode), "debug") {
		return "debug"
	}
	return "release"
}

func defaultLevelForBuild() (obsLevel, string) {
	if effectiveBuildMode() == "debug" {
		return obsLevelDebug, "build:debug"
	}
	return obsLevelWarn, "build:release"
}

func resetDefaultObserver() {
	lvl, src := defaultLevelForBuild()
	installObserver(lvl, obsFormatText, src, time.Now(), currentObsWriter())
}

func parseLogLevel(raw string) (obsLevel, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "silent", "off", "none":
		return obsLevelSilent, nil
	case "warn", "release":
		return obsLevelWarn, nil
	case "debug":
		return obsLevelDebug, nil
	default:
		return obsLevelWarn, i18n.Errf("err_log_level_invalid", i18n.Vars{"Value": strconv.Quote(raw)})
	}
}

func parseEnvDebugFlag(raw string) (enabled bool, forceJSON bool, ok bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "0", "false", "no", "off":
		return false, false, true
	case "1", "true", "yes", "on", "debug":
		return true, false, true
	case "json", "jsonl":
		return true, true, true
	default:
		return false, false, false
	}
}

func applyDebugSwitch(cur obsLevel, enabled bool) obsLevel {
	if enabled {
		return obsLevelDebug
	}
	if cur > obsLevelWarn {
		return obsLevelWarn
	}
	return cur
}

func resolveObsSettings(args ParsedArgs, cfgLogLevel string) (obsLevel, obsFormat, string, error) {
	lvl, source := defaultLevelForBuild()

	if strings.TrimSpace(cfgLogLevel) != "" {
		parsed, err := parseLogLevel(cfgLogLevel)
		if err != nil {
			return lvl, obsFormatText, source, i18n.Wrapf("err_config_log_level", i18n.Vars{"Err": err}, err)
		}
		lvl = parsed
		source = "config.log_level"
	}

	var envForcesJSON bool
	if rawDebug := strings.TrimSpace(os.Getenv("GROKBOT_DEBUG")); rawDebug != "" {
		enabled, forceJSON, ok := parseEnvDebugFlag(rawDebug)
		if !ok {
			return lvl, obsFormatText, source, i18n.Errf("err_env_debug_invalid", i18n.Vars{"Value": rawDebug})
		}
		envForcesJSON = forceJSON
		lvl = applyDebugSwitch(lvl, enabled)
		source = "env:GROKBOT_DEBUG"
	}

	if rawEnvLvl := strings.TrimSpace(os.Getenv("GROKBOT_LOG_LEVEL")); rawEnvLvl != "" {
		parsed, err := parseLogLevel(rawEnvLvl)
		if err != nil {
			return lvl, obsFormatText, source, i18n.Wrapf("err_env_log_level", i18n.Vars{"Err": err}, err)
		}
		lvl = parsed
		source = "env:GROKBOT_LOG_LEVEL"
	}

	if debugVal, explicit := args.ExplicitBool("debug"); explicit {
		lvl = applyDebugSwitch(lvl, debugVal)
		source = "--debug"
	}

	if flagLvl, ok := args.String("log-level"); ok {
		parsed, err := parseLogLevel(flagLvl)
		if err != nil {
			return lvl, obsFormatText, source, i18n.Wrapf("err_flag_log_level", i18n.Vars{"Err": err}, err)
		}
		lvl = parsed
		source = "--log-level"
	}

	format := obsFormatText
	if args.HasBool("json") || envForcesJSON {
		format = obsFormatJSON
	}
	if rawFmt := strings.ToLower(strings.TrimSpace(os.Getenv("GROKBOT_LOG_FORMAT"))); rawFmt != "" {
		switch rawFmt {
		case "text":
			format = obsFormatText
		case "json", "jsonl":
			format = obsFormatJSON
		default:
			return lvl, format, source, i18n.Errf("err_env_log_format_invalid", i18n.Vars{"Value": rawFmt})
		}
	}

	return lvl, format, source, nil
}

func configureObserver(args ParsedArgs, cfgLogLevel string, startedAt time.Time) (ObsConfigSummary, error) {
	lvl, format, source, err := resolveObsSettings(args, cfgLogLevel)
	if err != nil {
		return ObsConfigSummary{}, err
	}
	obs := installObserver(lvl, format, source, startedAt, currentObsWriter())
	return obs.summary, nil
}

func installObserver(lvl obsLevel, format obsFormat, source string, startedAt time.Time, w io.Writer) *observer {
	if w == nil {
		w = io.Discard
	}
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	var handler slog.Handler
	if format == obsFormatJSON {
		handler = newJSONObsHandler(w, startedAt)
	} else {
		handler = &compactTextObsHandler{
			w:         w,
			startedAt: startedAt,
		}
	}
	obs := &observer{
		summary: ObsConfigSummary{
			BuildMode: effectiveBuildMode(),
			Level:     lvl.String(),
			Format:    format.String(),
			Source:    source,
		},
		level:   lvl,
		handler: handler,
	}
	activeObserver.Store(obs)
	return obs
}

func obsDebugEnabled() bool {
	obs := activeObserver.Load()
	return obs != nil && obs.level >= obsLevelDebug
}

func obsWarnEnabled() bool {
	obs := activeObserver.Load()
	return obs != nil && obs.level >= obsLevelWarn
}

func obsDebug(component, msg string, attrs ...slog.Attr) {
	obs := activeObserver.Load()
	if obs == nil || obs.level < obsLevelDebug {
		return
	}
	emitToObserver(obs, slog.LevelDebug, component, msg, attrs...)
}

func obsDebugErr(component, msg string, err error, attrs ...slog.Attr) {
	obs := activeObserver.Load()
	if obs == nil || obs.level < obsLevelDebug {
		return
	}
	if err != nil {
		attrs = append(attrs, obsErr(err))
	}
	emitToObserver(obs, slog.LevelDebug, component, msg, attrs...)
}

func obsWarn(component, msg string, attrs ...slog.Attr) {
	obs := activeObserver.Load()
	if obs == nil || obs.level < obsLevelWarn {
		return
	}
	emitToObserver(obs, slog.LevelWarn, component, msg, attrs...)
}

func obsErr(err error) slog.Attr {
	if err == nil {
		return slog.Attr{}
	}
	return slog.String("err", sanitizeErrText(err))
}

type sanitizedError struct {
	msg string
	raw error
}

func (e *sanitizedError) Error() string { return e.msg }
func (e *sanitizedError) Unwrap() error { return e.raw }

func wrapSanitizedErr(prefix string, err error) error {
	msg := sanitizeErrText(err)
	if prefix != "" {
		msg = prefix + msg
	}
	return &sanitizedError{msg: msg, raw: err}
}

func replaceWrappedURLErrors(s string, err error) string {
	for err != nil {
		if uErr, ok := err.(*url.Error); ok && uErr != nil && uErr.URL != "" {
			safeURL := sanitizeURLForLog(uErr.URL)
			s = replaceWrappedURLErrors(s, uErr.Err)
			s = strings.ReplaceAll(s, strconv.Quote(uErr.URL), strconv.Quote(safeURL))
			s = strings.ReplaceAll(s, uErr.URL, safeURL)
			return s
		}
		if multi, ok := err.(interface{ Unwrap() []error }); ok {
			for _, sub := range multi.Unwrap() {
				s = replaceWrappedURLErrors(s, sub)
			}
			return s
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return s
		}
		err = u.Unwrap()
	}
	return s
}

// sanitizeErrText redacts sensitive URLs in err, replacing *url.Error.URL along the Unwrap chain first so URLs with spaces or control chars are not truncated during text scanning.
func sanitizeErrText(err error) string {
	if err == nil {
		return ""
	}
	return sanitizeTextURLs(replaceWrappedURLErrors(err.Error(), err))
}

func emitToObserver(obs *observer, level slog.Level, component, msg string, attrs ...slog.Attr) {
	if obs == nil || obs.handler == nil {
		return
	}
	rec := slog.NewRecord(time.Now(), level, msg, 0)
	if component != "" {
		rec.AddAttrs(slog.String("component", component))
	}
	if len(attrs) > 0 {
		rec.AddAttrs(attrs...)
	}
	_ = obs.handler.Handle(context.Background(), rec)
}

func newJSONObsHandler(w io.Writer, startedAt time.Time) slog.Handler {
	return slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: slog.LevelDebug,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) > 0 {
				return a
			}
			if a.Key == slog.TimeKey {
				t := a.Value.Time()
				if !t.IsZero() {
					return slog.Int64("elapsedMs", max(0, t.Sub(startedAt).Milliseconds()))
				}
			}
			if a.Key != slog.MessageKey && a.Value.Kind() == slog.KindString && a.Value.String() == "" {
				return slog.Attr{}
			}
			return a
		},
	})
}

type compactTextObsHandler struct {
	mu        sync.Mutex
	w         io.Writer
	startedAt time.Time
}

func (h *compactTextObsHandler) Enabled(_ context.Context, _ slog.Level) bool {
	return true
}

func (h *compactTextObsHandler) Handle(_ context.Context, r slog.Record) error {
	elapsedMs := max(0, r.Time.Sub(h.startedAt).Milliseconds())
	lvlLabel := "INFO"
	switch {
	case r.Level >= slog.LevelWarn:
		lvlLabel = "WARN"
	case r.Level <= slog.LevelDebug:
		lvlLabel = "DEBUG"
	}

	var component string
	buf := make([]byte, 0, 256)
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "component" && component == "" {
			component = a.Value.String()
		}
		return component == ""
	})

	buf = append(buf, '[', '+')
	buf = strconv.AppendInt(buf, elapsedMs, 10)
	buf = append(buf, "ms] "...)
	buf = append(buf, lvlLabel...)
	if component != "" {
		buf = append(buf, ' ', '[')
		buf = append(buf, component...)
		buf = append(buf, ']')
	}
	if r.Message != "" {
		buf = append(buf, ' ')
		buf = append(buf, r.Message...)
	}

	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "" || a.Key == "component" {
			return true
		}
		val := a.Value.Resolve()
		s := val.String()
		if val.Kind() == slog.KindString && s == "" {
			return true
		}
		buf = append(buf, ' ')
		buf = append(buf, a.Key...)
		buf = append(buf, '=')
		buf = appendCompactValue(buf, s)
		return true
	})
	buf = append(buf, '\n')

	h.mu.Lock()
	_, err := h.w.Write(buf)
	h.mu.Unlock()
	return err
}

func (h *compactTextObsHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *compactTextObsHandler) WithGroup(_ string) slog.Handler      { return h }

func appendCompactValue(dst []byte, s string) []byte {
	s = truncateRunes(s, 240)
	needsQuote := s == ""
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c == 0x7f || c == '"' || c == '=' {
			needsQuote = true
			break
		}
	}
	if !needsQuote {
		return append(dst, s...)
	}
	return strconv.AppendQuote(dst, s)
}

// sanitizeURLForLog strips userinfo, query parameters, and fragments from a URL so presigned parameters are not logged.
func sanitizeURLForLog(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "(invalid-url)"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

var urlSchemesToSanitize = []string{"https://", "http://", "socks5h://", "socks5://", "socks://", "wss://", "ws://", "ftp://"}

func asciiEqualFold(a, lower string) bool {
	if len(a) != len(lower) {
		return false
	}
	for i := 0; i < len(a); i++ {
		b := a[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != lower[i] {
			return false
		}
	}
	return true
}

func indexURLSchemeASCII(s string) int {
	offset := 0
	for offset < len(s) {
		rel := strings.Index(s[offset:], "://")
		if rel < 0 {
			return -1
		}
		sepIdx := offset + rel
		for _, scheme := range urlSchemesToSanitize {
			nameLen := len(scheme) - 3
			start := sepIdx - nameLen
			if start >= 0 && asciiEqualFold(s[start:sepIdx], scheme[:nameLen]) {
				return start
			}
		}
		offset = sepIdx + 3
	}
	return -1
}

// sanitizeTextURLs strips userinfo and query parameters from URLs embedded in error text (such as net/http *url.Error strings).
func sanitizeTextURLs(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	var out strings.Builder
	rest := s
	for len(rest) > 0 {
		bestIdx := indexURLSchemeASCII(rest)
		if bestIdx < 0 {
			out.WriteString(rest)
			break
		}
		out.WriteString(rest[:bestIdx])
		rest = rest[bestIdx:]
		end := len(rest)
		openBrackets := 0
		openParens := 0
	scanEnd:
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			if c <= ' ' || c == '"' || c == '\'' || c == '<' || c == '>' {
				end = i
				break
			}
			switch c {
			case '[':
				openBrackets++
			case ']':
				if openBrackets == 0 {
					end = i
					break scanEnd
				}
				openBrackets--
			case '(':
				openParens++
			case ')':
				if openParens == 0 {
					end = i
					break scanEnd
				}
				openParens--
			}
		}
		token := rest[:end]
		trimmedToken := strings.TrimRight(token, ".,;:")
		suffix := token[len(trimmedToken):]
		out.WriteString(sanitizeURLForLog(trimmedToken))
		out.WriteString(suffix)
		rest = rest[end:]
	}
	return out.String()
}
