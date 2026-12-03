package main

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"grokbot/internal/i18n"
)

var boolFlags = map[string]bool{
	"json":    true,
	"debug":   true,
	"wait":    true,
	"unsafe":  true,
	"always":  true,
	"force":   true,
	"backend": true,
	"help":    true,
	"h":       true,
}

var knownShortFlags = map[string]bool{
	"h": true,
	"a": true,
}

var valueFlags = map[string]bool{
	"config":      true,
	"proxy":       true,
	"lang":        true,
	"log-level":   true,
	"agent":       true,
	"a":           true,
	"from":        true,
	"to":          true,
	"attach":      true,
	"attachment":  true,
	"reply-to":    true,
	"quote":       true,
	"nonce":       true,
	"timeout":     true,
	"limit":       true,
	"entry":       true,
	"description": true,
	"name":        true,
	"body":        true,
}

type flagItem struct {
	name  string
	value string
}

type ParsedArgs struct {
	Positional []string
	Flags      map[string]string
	BoolFlags  map[string]bool
	items      []flagItem
	Err        error
}

func splitFlagToken(tok string) (name string, ok bool) {
	if strings.HasPrefix(tok, "--") && len(tok) > 2 {
		return tok[2:], true
	}
	if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && len(tok) >= 2 {
		raw := tok[1:]
		shortName := raw
		if before, _, ok := strings.Cut(raw, "="); ok {
			shortName = before
		}
		if knownShortFlags[shortName] {
			return raw, true
		}
	}
	return "", false
}

func isRecognizedFlagToken(tok string) bool {
	_, ok := splitFlagToken(tok)
	return ok
}

func parseArgs(argv []string) ParsedArgs {
	out := ParsedArgs{
		Positional: []string{},
		Flags:      map[string]string{},
		BoolFlags:  map[string]bool{},
	}
	addFlagValue := func(k, v string) {
		out.Flags[k] = v
		out.items = append(out.items, flagItem{name: k, value: v})
	}
	setErr := func(err error) {
		if out.Err == nil {
			out.Err = err
		}
	}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			out.Positional = append(out.Positional, argv[i+1:]...)
			break
		}
		name, hasFlag := splitFlagToken(arg)
		if !hasFlag {
			out.Positional = append(out.Positional, arg)
			continue
		}

		if k, v, ok := strings.Cut(name, "="); ok {
			prefix := "--"
			if !strings.HasPrefix(arg, "--") {
				prefix = "-"
			}
			if boolFlags[k] {
				switch strings.ToLower(strings.TrimSpace(v)) {
				case "1", "true", "yes", "on":
					out.BoolFlags[k] = true
				case "0", "false", "no", "off":
					out.BoolFlags[k] = false
				default:
					setErr(i18n.Errf("err_flag_invalid_bool", i18n.Vars{"Flag": prefix + k, "Value": v}))
				}
			} else if valueFlags[k] {
				addFlagValue(k, v)
			} else {
				setErr(i18n.Errf("err_flag_unknown", i18n.Vars{"Flag": prefix + k}))
			}
			continue
		}

		if boolFlags[name] {
			out.BoolFlags[name] = true
			continue
		}

		if valueFlags[name] {
			noNextValue := i+1 >= len(argv) || argv[i+1] == "--" || isRecognizedFlagToken(argv[i+1])
			if noNextValue {
				setErr(i18n.Errf("err_flag_missing_value", i18n.Vars{"Flag": arg}))
				continue
			}
			addFlagValue(name, argv[i+1])
			i++
			continue
		}

		setErr(i18n.Errf("err_flag_unknown", i18n.Vars{"Flag": arg}))
	}
	return out
}

func (p ParsedArgs) HasBool(name string) bool {
	return p.BoolFlags[name]
}

func (p ParsedArgs) ExplicitBool(name string) (bool, bool) {
	v, ok := p.BoolFlags[name]
	return v, ok
}

func (p ParsedArgs) String(names ...string) (string, bool) {
	if len(names) == 1 {
		v, ok := p.Flags[names[0]]
		return v, ok
	}
	for _, item := range slices.Backward(p.items) {
		if slices.Contains(names, item.name) {
			return item.value, true
		}
	}
	return "", false
}

// Values returns values for the given flag names or aliases in argument order without comma splitting (for paths that may contain commas).
func (p ParsedArgs) Values(names ...string) ([]string, bool) {
	var out []string
	found := false
	for _, item := range p.items {
		if !slices.Contains(names, item.name) {
			continue
		}
		found = true
		out = append(out, strings.TrimSpace(item.value))
	}
	if !found {
		return nil, false
	}
	return out, true
}

func (p ParsedArgs) PositiveInt(name string, fallback int) (int, error) {
	raw, ok := p.Flags[name]
	if !ok {
		return fallback, nil
	}
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32)
	if err != nil || v <= 0 {
		return 0, i18n.Errf("err_flag_positive_int", i18n.Vars{"Flag": name})
	}
	return int(v), nil
}

func (p ParsedArgs) PositiveFloat(name string, fallback float64) (float64, error) {
	raw, ok := p.Flags[name]
	if !ok {
		return fallback, nil
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, i18n.Errf("err_flag_positive_float", i18n.Vars{"Flag": name})
	}
	return v, nil
}
