package main

import (
	"math"
	"strconv"
	"strings"
)

func strVal(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func boolVal(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func parseInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case uint64:
		if n <= math.MaxInt64 {
			return int64(n), true
		}
	case float64:
		if !math.IsNaN(n) && !math.IsInf(n, 0) && n >= -0x1p63 && n < 0x1p63 {
			return int64(n), true
		}
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

func int64Val(v any) int64 {
	n, _ := parseInt64(v)
	return n
}

func intVal(v any) int {
	n, ok := parseInt64(v)
	if !ok || n < math.MinInt || n > math.MaxInt {
		return 0
	}
	return int(n)
}

func uint64Val(v any) uint64 {
	switch n := v.(type) {
	case uint64:
		return n
	case int64:
		if n > 0 {
			return uint64(n)
		}
	case int:
		if n > 0 {
			return uint64(n)
		}
	case float64:
		if !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0 && n < 0x1p64 {
			return uint64(n)
		}
	case string:
		s := strings.TrimSpace(n)
		if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			return u
		}
	}
	return 0
}

func toMapSlice(v any) []map[string]any {
	arr, ok := v.([]any)
	if !ok {
		if typed, ok2 := v.([]map[string]any); ok2 {
			return typed
		}
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func stringSliceVal(v any) []string {
	switch arr := v.(type) {
	case []string:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s := strings.TrimSpace(strVal(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return []string{}
}
