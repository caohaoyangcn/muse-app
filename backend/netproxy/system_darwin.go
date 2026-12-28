//go:build darwin

package netproxy

import "os/exec"

// loadSystemProxy reads the macOS system proxy configuration. scutil is part
// of the base system; when it fails there is no manual system proxy.
func loadSystemProxy() SystemConfig {
	output, err := exec.Command("scutil", "--proxy").Output()
	if err != nil {
		return SystemConfig{}
	}
	return parseScutilProxy(string(output))
}
