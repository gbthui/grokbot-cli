//go:build !windows && !darwin && !linux

package platform

import "grokbot/internal/i18n"

func DefaultAppDataDir() (string, error) {
	return "", i18n.Err("err_platform_unsupported_appdata")
}

func OpenSecretStore(_ string) (SecretStore, error) {
	return nil, i18n.Err("err_platform_unsupported_secrets")
}
