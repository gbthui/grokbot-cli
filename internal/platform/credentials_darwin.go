//go:build darwin

package platform

import (
	"os"

	"grokbot/internal/i18n"
)

func DefaultAppDataDir() (string, error) {
	home, _ := os.UserHomeDir()
	return darwinAppDataDir(home)
}

func OpenSecretStore(_ string) (SecretStore, error) {
	return newDarwinSecretStore(readDarwinKeychainPassword), nil
}

func readDarwinKeychainPassword() (string, error) {
	return runKeyringPasswordCommand(
		keyringCommandTimeout,
		"/usr/bin/security",
		[]string{"find-generic-password", "-w", "-s", "Grok Bot Safe Storage"},
		i18n.T("platform_macos_keychain"),
	)
}
