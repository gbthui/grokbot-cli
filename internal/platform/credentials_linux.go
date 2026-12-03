//go:build linux

package platform

import (
	"os"
	"strings"
)

func DefaultAppDataDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); strings.TrimSpace(xdg) != "" {
		return linuxAppDataDir(xdg, "")
	}
	home, _ := os.UserHomeDir()
	return linuxAppDataDir("", home)
}

func OpenSecretStore(_ string) (SecretStore, error) {
	return newLinuxSecretStore(readLinuxSecretServicePassword), nil
}

func readLinuxSecretServicePassword() (string, error) {
	return runKeyringPasswordCommand(
		keyringCommandTimeout,
		"secret-tool",
		[]string{"lookup", "xdg:schema", "chrome_libsecret_os_crypt_password_v2", "application", "Grok Bot"},
		"Linux Secret Service",
	)
}
