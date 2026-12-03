package platform

import "strings"

func isPosixCLocale(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	base, _, _ := strings.Cut(trimmed, ".")
	base, _, _ = strings.Cut(base, "@")
	return strings.EqualFold(base, "C") || strings.EqualFold(base, "POSIX")
}

func parseEnvLocales(getenv func(string) string) []string {
	if getenv == nil {
		return nil
	}
	if lcAll := strings.TrimSpace(getenv("LC_ALL")); lcAll != "" {
		return []string{lcAll}
	}

	var out []string
	if langs := strings.TrimSpace(getenv("LANGUAGE")); langs != "" {
		for part := range strings.SplitSeq(langs, ":") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	for _, key := range []string{"LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			out = append(out, v)
		}
	}
	return out
}
