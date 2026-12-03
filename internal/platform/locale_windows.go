//go:build windows

package platform

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const localeNameMaxLength = 85

var (
	kernel32DLL              = windows.NewLazySystemDLL("kernel32.dll")
	procGetUserDefaultLocale = kernel32DLL.NewProc("GetUserDefaultLocaleName")
)

func getUserDefaultLocaleName() string {
	buf := make([]uint16, localeNameMaxLength)
	r1, _, _ := procGetUserDefaultLocale.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if r1 == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buf[:r1]))
}

// DetectSystemLocales returns preferred locale tags from POSIX override env vars and Windows UI language settings.
func DetectSystemLocales() []string {
	envLocales := parseEnvLocales(os.Getenv)
	if len(envLocales) == 1 && strings.TrimSpace(os.Getenv("LC_ALL")) != "" && isPosixCLocale(envLocales[0]) {
		return envLocales
	}

	out := make([]string, 0, len(envLocales)+4)
	out = append(out, envLocales...)

	if uiLangs, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME); err == nil && len(uiLangs) > 0 {
		for _, lang := range uiLangs {
			if trimmed := strings.TrimSpace(lang); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	}

	if def := getUserDefaultLocaleName(); def != "" {
		out = append(out, def)
	}
	return out
}
