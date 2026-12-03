//go:build windows

package platform

import (
	"golang.org/x/sys/windows/registry"
)

func ReadSystemProxySettings() SystemProxySettings {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return SystemProxySettings{}
	}
	defer k.Close()

	enabled, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return SystemProxySettings{}
	}
	server, _, err := k.GetStringValue("ProxyServer")
	if err != nil || server == "" {
		return SystemProxySettings{}
	}
	override, _, _ := k.GetStringValue("ProxyOverride")
	return SystemProxySettings{
		Enabled:  true,
		Server:   server,
		Override: override,
	}
}
