package netproxy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestParseWindowsProxyBareHost(t *testing.T) {
	cfg := parseWindowsProxy(" 127.0.0.1:7890 ", "")
	if cfg.HTTPProxy != "http://127.0.0.1:7890" || cfg.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("bare proxy = %+v", cfg)
	}
}

func TestParseWindowsProxyPerScheme(t *testing.T) {
	cfg := parseWindowsProxy(
		"http=127.0.0.1:7890;https=proxy.example.com:8443;socks=127.0.0.1:1080",
		"localhost;*.internal.example;<local>;;",
	)
	if cfg.HTTPProxy != "http://127.0.0.1:7890" {
		t.Fatalf("HTTPProxy = %q", cfg.HTTPProxy)
	}
	if cfg.HTTPSProxy != "http://proxy.example.com:8443" {
		t.Fatalf("HTTPSProxy = %q", cfg.HTTPSProxy)
	}
	if cfg.NoProxy != "localhost,*.internal.example" {
		t.Fatalf("NoProxy = %q", cfg.NoProxy)
	}
}

func TestParseWindowsProxySocksFallback(t *testing.T) {
	cfg := parseWindowsProxy("socks=127.0.0.1:1080", "")
	if cfg.HTTPProxy != "socks5://127.0.0.1:1080" || cfg.HTTPSProxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("socks proxy = %+v", cfg)
	}
}

func TestParseWindowsProxyRejectsUnusableValues(t *testing.T) {
	for _, value := range []string{"", "   ", "ftp=127.0.0.1:21", "http=:7890", "http=127.0.0.1:7890" + string(rune(0))} {
		cfg := parseWindowsProxy(value, "")
		if cfg.HTTPProxy != "" || cfg.HTTPSProxy != "" {
			t.Fatalf("parseWindowsProxy(%q) = %+v, want empty", value, cfg)
		}
	}
}

func TestParseScutilProxy(t *testing.T) {
	output := `<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
  }
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
  ProxyAutoConfigEnable : 0
  SOCKSEnable : 0
}`
	cfg := parseScutilProxy(output)
	if cfg.HTTPProxy != "http://127.0.0.1:7890" || cfg.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("proxy = %+v", cfg)
	}
	if cfg.NoProxy != "*.local,169.254/16" {
		t.Fatalf("NoProxy = %q", cfg.NoProxy)
	}
}

func TestParseScutilProxyFallsBackToSocks(t *testing.T) {
	cfg := parseScutilProxy(`<dictionary> {
  HTTPEnable : 0
  HTTPSEnable : 0
  SOCKSEnable : 1
  SOCKSPort : 1080
  SOCKSProxy : ::1
}`)
	if cfg.HTTPProxy != "socks5://[::1]:1080" || cfg.HTTPSProxy != "socks5://[::1]:1080" {
		t.Fatalf("socks proxy = %+v", cfg)
	}
}

func envFrom(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestResolverSystemProxyWinsOverEnvironment(t *testing.T) {
	now := time.Unix(0, 0)
	resolver := newResolver(
		func() SystemConfig {
			return SystemConfig{HTTPProxy: "http://127.0.0.1:7890", HTTPSProxy: "http://127.0.0.1:7890"}
		},
		envFrom(map[string]string{"HTTPS_PROXY": "http://127.0.0.1:9999"}),
	)
	resolver.now = func() time.Time { return now }

	req, _ := http.NewRequest(http.MethodGet, "https://javbus.com/", nil)
	got, err := resolver.ProxyFunc(req)
	if err != nil || got == nil || got.String() != "http://127.0.0.1:7890" {
		t.Fatalf("proxy = (%v, %v), want system 127.0.0.1:7890", got, err)
	}
	if route := resolver.Route(); route.Kind != "system" || route.Address != "http://127.0.0.1:7890" {
		t.Fatalf("route = %+v", route)
	}
}

func TestResolverFallsBackToEnvironmentThenDirect(t *testing.T) {
	values := map[string]string{}
	resolver := newResolver(
		func() SystemConfig { return SystemConfig{} },
		envFrom(values),
	)
	req, _ := http.NewRequest(http.MethodGet, "https://javbus.com/", nil)
	if got, err := resolver.ProxyFunc(req); err != nil || got != nil {
		t.Fatalf("direct proxy = (%v, %v), want nil", got, err)
	}
	if route := resolver.Route(); route.Kind != "direct" || route.Address != "" {
		t.Fatalf("direct route = %+v", route)
	}

	values["HTTPS_PROXY"] = "http://127.0.0.1:8888"
	values["NO_PROXY"] = "javbus.com"
	resolver.cached = nil
	if got, err := resolver.ProxyFunc(req); err != nil || got != nil {
		t.Fatalf("bypassed proxy = (%v, %v), want nil", got, err)
	}
	if route := resolver.Route(); route.Kind != "environment" || route.Address != "http://127.0.0.1:8888" {
		t.Fatalf("env route = %+v", route)
	}

	other, _ := http.NewRequest(http.MethodGet, "https://fc2cmadb.com/", nil)
	got, err := resolver.ProxyFunc(other)
	if err != nil || got == nil || got.String() != "http://127.0.0.1:8888" {
		t.Fatalf("env proxy = (%v, %v), want 127.0.0.1:8888", got, err)
	}
}

func TestResolverRefreshesSystemProxyAfterTTL(t *testing.T) {
	now := time.Unix(0, 0)
	current := SystemConfig{HTTPProxy: "http://127.0.0.1:7890", HTTPSProxy: "http://127.0.0.1:7890"}
	resolver := newResolver(func() SystemConfig { return current }, envFrom(nil))
	resolver.now = func() time.Time { return now }
	req, _ := http.NewRequest(http.MethodGet, "https://javbus.com/", nil)
	if got, _ := resolver.ProxyFunc(req); got == nil || got.Host != "127.0.0.1:7890" {
		t.Fatalf("initial proxy = %v", got)
	}

	current = SystemConfig{HTTPProxy: "http://127.0.0.1:7891", HTTPSProxy: "http://127.0.0.1:7891"}
	now = now.Add(refreshInterval + time.Second)
	if got, _ := resolver.ProxyFunc(req); got == nil || got.Host != "127.0.0.1:7891" {
		t.Fatalf("refreshed proxy = %v, want 127.0.0.1:7891", got)
	}
}

func TestRouteRedactsCredentials(t *testing.T) {
	resolver := newResolver(
		func() SystemConfig { return SystemConfig{}},
		envFrom(map[string]string{"HTTPS_PROXY": "http://user:secret@127.0.0.1:7890"}),
	)
	route := resolver.Route()
	if strings.Contains(route.Address, "secret") || strings.Contains(route.Address, "user") {
		t.Fatalf("route exposed proxy credentials: %+v", route)
	}
	if route.Address != "http://127.0.0.1:7890" {
		t.Fatalf("route address = %q", route.Address)
	}
}

func TestTransportRoutesThroughSystemProxy(t *testing.T) {
	requests := make(chan string, 1)
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Host
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxyServer.Close()

	proxyURL, err := url.Parse(proxyServer.URL)
	if err != nil {
		t.Fatalf("parse test proxy: %v", err)
	}
	system := SystemConfig{HTTPProxy: proxyURL.String(), HTTPSProxy: proxyURL.String()}
	resolver := newResolver(func() SystemConfig { return system }, envFrom(nil))
	transport := resolver.Transport()
	if transport == http.DefaultTransport {
		t.Fatal("Transport must return a clone, not http.DefaultTransport")
	}

	client := &http.Client{Transport: transport}
	res, err := client.Get("http://scrape.invalid/ABP-576")
	if err != nil {
		t.Fatalf("request through proxy: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", res.StatusCode, http.StatusNoContent)
	}
	select {
	case host := <-requests:
		if host != "scrape.invalid" {
			t.Fatalf("proxy saw host %q, want scrape.invalid", host)
		}
	default:
		t.Fatal("request did not reach the configured proxy")
	}
}
