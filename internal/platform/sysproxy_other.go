//go:build !windows

package platform

func ReadSystemProxySettings() SystemProxySettings {
	return SystemProxySettings{}
}
