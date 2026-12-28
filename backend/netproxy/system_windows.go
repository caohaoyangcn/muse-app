//go:build windows

package netproxy

import "golang.org/x/sys/windows/registry"

// loadSystemProxy reads the current user's WinINET proxy settings. These are
// the settings Windows itself uses and the ones proxy clients (Clash, v2ray,
// etc.) toggle when the user flips "system proxy" on.
func loadSystemProxy() SystemConfig {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return SystemConfig{}
	}
	defer func() { _ = key.Close() }()
	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return SystemConfig{}
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil {
		return SystemConfig{}
	}
	override, _, _ := key.GetStringValue("ProxyOverride")
	return parseWindowsProxy(server, override)
}
