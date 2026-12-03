//go:build !windows

package platform

import "os"

// DetectSystemLocales returns preferred locale tags from POSIX locale environment variables.
func DetectSystemLocales() []string {
	return parseEnvLocales(os.Getenv)
}
