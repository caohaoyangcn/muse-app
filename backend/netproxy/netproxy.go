// Package netproxy resolves the outbound HTTP proxy the app should use.
//
// Muse deliberately has no proxy setting of its own. It follows the operating
// system: the Windows WinINET settings (HKCU\...\Internet Settings) and the
// macOS system proxy (scutil --proxy). When neither defines a manual proxy it
// falls back to HTTP_PROXY / HTTPS_PROXY / NO_PROXY, the convention proxy
// clients and CI use. PAC scripts are not evaluated; the settings page tells
// the user to switch to a manual system proxy or the environment variables.
package netproxy

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http/httpproxy"
)

// refreshInterval controls how often the system proxy is re-read. Proxy apps
// change the system setting at runtime, so caching forever would require an app
// restart; re-reading every request would hit the registry / spawn scutil on
// every scrape request.
const refreshInterval = 15 * time.Second

// SystemConfig is the manual proxy read from the operating system. Empty
// fields mean the system has no manual proxy configured.
type SystemConfig struct {
	HTTPProxy  string
	HTTPSProxy string
	NoProxy    string
}

// Route describes where outbound requests currently go, for the connectivity
// page. Kind is "system", "environment" or "direct". Address is a redacted
// proxy address (credentials are never exposed to the UI).
type Route struct {
	Kind    string `json:"kind"`
	Address string `json:"address"`
}

type snapshot struct {
	proxyFunc func(*url.URL) (*url.URL, error)
	route     Route
}

// Resolver reads the effective system proxy and hands out transports that
// follow it. It is safe for concurrent use.
type Resolver struct {
	mu       sync.Mutex
	now      func() time.Time
	system   func() SystemConfig
	getenv   func(string) string
	cached   *snapshot
	cachedAt time.Time
}

// New creates a resolver backed by the real operating system settings.
func New() *Resolver {
	return newResolver(loadSystemProxy, os.Getenv)
}

func newResolver(system func() SystemConfig, getenv func(string) string) *Resolver {
	if system == nil {
		system = func() SystemConfig { return SystemConfig{} }
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	return &Resolver{
		now:    time.Now,
		system: system,
		getenv: getenv,
	}
}

// ProxyFunc is the http.Transport.Proxy hook.
func (r *Resolver) ProxyFunc(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	return r.snapshot().proxyFunc(req.URL)
}

// Route reports the active system proxy route, for display on the settings
// connectivity card.
func (r *Resolver) Route() Route {
	return r.snapshot().route
}

// Transport returns a clone of http.DefaultTransport whose Proxy hook follows
// the resolver. Re-reading the system proxy happens inside the hook, so a
// changed system setting applies without rebuilding the app's providers.
func (r *Resolver) Transport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = r.ProxyFunc
	return transport
}

func (r *Resolver) snapshot() *snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if r.cached != nil && now.Sub(r.cachedAt) < refreshInterval {
		return r.cached
	}
	r.cached = buildSnapshot(r.system(), r.getenv)
	r.cachedAt = now
	return r.cached
}

func buildSnapshot(system SystemConfig, getenv func(string) string) *snapshot {
	if strings.TrimSpace(system.HTTPProxy) != "" || strings.TrimSpace(system.HTTPSProxy) != "" {
		return newSnapshot(system, "system")
	}
	env := SystemConfig{
		HTTPProxy:  envValue(getenv, "HTTP_PROXY", "http_proxy"),
		HTTPSProxy: envValue(getenv, "HTTPS_PROXY", "https_proxy"),
		NoProxy:    envValue(getenv, "NO_PROXY", "no_proxy"),
	}
	if strings.TrimSpace(env.HTTPProxy) != "" || strings.TrimSpace(env.HTTPSProxy) != "" {
		return newSnapshot(env, "environment")
	}
	return &snapshot{
		proxyFunc: func(*url.URL) (*url.URL, error) { return nil, nil },
		route:     Route{Kind: "direct"},
	}
}

func newSnapshot(cfg SystemConfig, kind string) *snapshot {
	proxy := &httpproxy.Config{
		HTTPProxy:  cfg.HTTPProxy,
		HTTPSProxy: cfg.HTTPSProxy,
		NoProxy:    cfg.NoProxy,
	}
	address := strings.TrimSpace(cfg.HTTPSProxy)
	if address == "" {
		address = strings.TrimSpace(cfg.HTTPProxy)
	}
	return &snapshot{
		proxyFunc: proxy.ProxyFunc(),
		route:     Route{Kind: kind, Address: redactProxy(address)},
	}
}

func envValue(getenv func(string) string, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(getenv(name)); value != "" {
			return value
		}
	}
	return ""
}

// redactProxy shows a proxy address without any embedded credentials. The UI
// only needs to tell the user which proxy route is active.
func redactProxy(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	candidate := raw
	if !strings.Contains(candidate, "://") {
		candidate = "http://" + candidate
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Host == "" {
		return ""
	}
	parsed.User = nil
	parsed.Path = ""
	return parsed.String()
}

// normalizeProxyURL completes a host:port value with scheme and rejects values
// that cannot be used as an HTTP proxy. NoProxy entries and malformed system
// values are ignored rather than breaking all scraping.
func normalizeProxyURL(raw, defaultScheme string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	candidate := raw
	if !strings.Contains(candidate, "://") {
		candidate = defaultScheme + "://" + candidate
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Host == "" {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return ""
	}
	if parsed.Hostname() == "" {
		return ""
	}
	parsed.Path = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

// parseWindowsProxy interprets the WinINET ProxyServer setting. It accepts
// both a bare "host:port" (applies to HTTP and HTTPS) and the per-protocol
// form "http=host:port;https=host:port;socks=host:port".
func parseWindowsProxy(proxyServer, proxyOverride string) SystemConfig {
	server := strings.TrimSpace(proxyServer)
	if server == "" {
		return SystemConfig{}
	}
	cfg := SystemConfig{NoProxy: windowsNoProxy(proxyOverride)}
	perScheme := map[string]string{}
	bare := ""
	for _, part := range strings.Split(server, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if key, value, ok := strings.Cut(part, "="); ok {
			perScheme[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
		} else if bare == "" {
			bare = part
		}
	}
	if bare != "" {
		cfg.HTTPProxy = normalizeProxyURL(bare, "http")
		cfg.HTTPSProxy = normalizeProxyURL(bare, "http")
	}
	if value := perScheme["http"]; value != "" {
		cfg.HTTPProxy = normalizeProxyURL(value, "http")
	}
	if value := perScheme["https"]; value != "" {
		cfg.HTTPSProxy = normalizeProxyURL(value, "http")
	}
	socks := perScheme["socks"]
	if socks == "" {
		socks = perScheme["socks5"]
	}
	if socks != "" {
		socksURL := normalizeProxyURL(socks, "socks5")
		if cfg.HTTPProxy == "" {
			cfg.HTTPProxy = socksURL
		}
		if cfg.HTTPSProxy == "" {
			cfg.HTTPSProxy = socksURL
		}
	}
	return cfg
}

// windowsNoProxy converts WinINET's semicolon-separated ProxyOverride list to
// the comma-separated form httpproxy expects. "<local>" (bypass hostnames
// without a dot) has no httpproxy equivalent and is dropped.
func windowsNoProxy(override string) string {
	var entries []string
	for _, part := range strings.Split(override, ";") {
		part = strings.TrimSpace(part)
		if part == "" || strings.EqualFold(part, "<local>") {
			continue
		}
		entries = append(entries, part)
	}
	return strings.Join(entries, ",")
}

// parseScutilProxy interprets `scutil --proxy` output from macOS.
func parseScutilProxy(output string) SystemConfig {
	values := map[string]string{}
	var exceptions []string
	inExceptions := false
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if inExceptions {
			if line == "}" {
				inExceptions = false
				continue
			}
			if key, value, ok := strings.Cut(line, ":"); ok {
				key = strings.TrimSpace(key)
				if _, err := strconv.Atoi(key); err == nil {
					if value = strings.TrimSpace(value); value != "" {
						exceptions = append(exceptions, value)
					}
				}
			}
			continue
		}
		if strings.HasPrefix(line, "ExceptionsList") {
			inExceptions = true
			continue
		}
		if key, value, ok := strings.Cut(line, ":"); ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	cfg := SystemConfig{NoProxy: strings.Join(exceptions, ",")}
	hostPort := func(proxyKey, portKey string) string {
		host := values[proxyKey]
		if host == "" {
			return ""
		}
		port := values[portKey]
		if port == "" {
			return host
		}
		return net.JoinHostPort(host, port)
	}
	if values["HTTPEnable"] == "1" {
		cfg.HTTPProxy = normalizeProxyURL(hostPort("HTTPProxy", "HTTPPort"), "http")
	}
	if values["HTTPSEnable"] == "1" {
		cfg.HTTPSProxy = normalizeProxyURL(hostPort("HTTPSProxy", "HTTPSPort"), "http")
	}
	if cfg.HTTPProxy == "" && cfg.HTTPSProxy == "" && values["SOCKSEnable"] == "1" {
		socksURL := normalizeProxyURL(hostPort("SOCKSProxy", "SOCKSPort"), "socks5")
		cfg.HTTPProxy = socksURL
		cfg.HTTPSProxy = socksURL
	}
	return cfg
}
