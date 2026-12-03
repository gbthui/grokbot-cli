//go:build windows

package platform

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"grokbot/internal/i18n"
)

func DefaultAppDataDir() (string, error) {
	if appData := os.Getenv("APPDATA"); strings.TrimSpace(appData) != "" {
		return windowsAppDataDir(appData, "")
	}
	home, _ := os.UserHomeDir()
	return windowsAppDataDir("", home)
}

func OpenSecretStore(appDataDir string) (SecretStore, error) {
	return openWindowsSecretStore(appDataDir, unprotectDPAPI)
}

func unprotectDPAPI(encrypted []byte) ([]byte, error) {
	if len(encrypted) == 0 {
		return nil, i18n.Err("err_platform_dpapi_empty_key")
	}
	inBlob := windows.DataBlob{
		Size: uint32(len(encrypted)),
		Data: &encrypted[0],
	}
	var outBlob windows.DataBlob
	err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob)
	if err != nil {
		return nil, i18n.Err("err_platform_dpapi_unprotect")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))

	raw := unsafe.Slice(outBlob.Data, outBlob.Size)
	key := make([]byte, len(raw))
	copy(key, raw)
	if len(key) != 32 {
		return nil, i18n.Err("err_platform_key_length")
	}
	return key, nil
}
