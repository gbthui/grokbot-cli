package platform

import (
	"reflect"
	"testing"
)

func TestParseEnvLocales(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{
			name: "empty",
			env:  map[string]string{},
			want: nil,
		},
		{
			name: "lc_all overrides everything",
			env: map[string]string{
				"LC_ALL":      "ja_JP.UTF-8",
				"LANGUAGE":    "fr:de",
				"LC_MESSAGES": "es_ES.UTF-8",
				"LANG":        "en_US.UTF-8",
			},
			want: []string{"ja_JP.UTF-8"},
		},
		{
			name: "lc_all C suppresses language and lang",
			env: map[string]string{
				"LC_ALL":      "C.UTF-8",
				"LANGUAGE":    "zh_CN:en",
				"LC_MESSAGES": "zh_CN.UTF-8",
				"LANG":        "zh_CN.UTF-8",
			},
			want: []string{"C.UTF-8"},
		},
		{
			name: "language list before lc_messages and lang",
			env: map[string]string{
				"LANGUAGE":    "zh_CN : ja : en_US ",
				"LC_MESSAGES": "ko_KR.UTF-8",
				"LANG":        "de_DE.UTF-8",
			},
			want: []string{"zh_CN", "ja", "en_US", "ko_KR.UTF-8", "de_DE.UTF-8"},
		},
		{
			name: "whitespace entries ignored",
			env: map[string]string{
				"LC_ALL":      "   ",
				"LANGUAGE":    ": : fr_FR :",
				"LC_MESSAGES": "   ",
				"LANG":        "en_GB.UTF-8",
			},
			want: []string{"fr_FR", "en_GB.UTF-8"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseEnvLocales(func(k string) string { return tc.env[k] })
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parseEnvLocales() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDetectSystemLocalesEnvOverride(t *testing.T) {
	t.Setenv("LC_ALL", "C.UTF-8")
	t.Setenv("LANGUAGE", "zh_CN:ja")
	t.Setenv("LC_MESSAGES", "zh_CN.UTF-8")
	t.Setenv("LANG", "zh_CN.UTF-8")

	got := DetectSystemLocales()
	want := []string{"C.UTF-8"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectSystemLocales() with LC_ALL=C.UTF-8 = %v, want %v", got, want)
	}

	t.Setenv("LC_ALL", "")
	t.Setenv("LANGUAGE", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "")
	_ = DetectSystemLocales()
}
