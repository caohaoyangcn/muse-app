//go:build !windows && !darwin

package netproxy

// loadSystemProxy has nothing to read on platforms without a system proxy
// registry; the resolver falls back to HTTP_PROXY / HTTPS_PROXY there.
func loadSystemProxy() SystemConfig {
	return SystemConfig{}
}
