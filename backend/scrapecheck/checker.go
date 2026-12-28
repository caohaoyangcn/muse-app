// Package scrapecheck probes the metadata sites the scraper depends on. A
// site counts as reachable as soon as it returns any HTTP response, because a
// 403/Cloudflare challenge still proves the network route works; only a
// transport failure (DNS, TCP, TLS, timeout) means the site is unreachable.
package scrapecheck

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"muse-app/backend/netproxy"
	"muse-app/backend/scrape"
)

// Site is one scrape source to probe.
type Site struct {
	ID      string
	Name    string
	BaseURL string
}

// Result is the outcome for one site.
type Result struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Host       string `json:"host"`
	Reachable  bool   `json:"reachable"`
	StatusCode int    `json:"statusCode"`
	LatencyMs  int64  `json:"latencyMs"`
	Error      string `json:"error"`
}

// Report is the connectivity-check result shown on 设置 → 刮削与连通.
type Report struct {
	Proxy netproxy.Route `json:"proxy"`
	Sites []Result       `json:"sites"`
}

// Checker probes a fixed list of sites through the same proxy route the
// scraper uses.
type Checker struct {
	transport http.RoundTripper
	sites     []Site
	route     func() netproxy.Route
	timeout   time.Duration
}

// NewChecker builds a checker. route may be nil (tests); the real app passes
// the resolver's Route method so the UI can explain which proxy route was used.
func NewChecker(transport http.RoundTripper, sites []Site, route func() netproxy.Route) *Checker {
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &Checker{
		transport: transport,
		sites:     append([]Site(nil), sites...),
		route:     route,
		timeout:   8 * time.Second,
	}
}

// Check probes every site concurrently. Result order matches Sites.
func (c *Checker) Check(ctx context.Context) Report {
	if ctx == nil {
		ctx = context.Background()
	}
	results := make([]Result, len(c.sites))
	client := scrape.New(scrape.Config{
		Transport: c.transport,
		Timeout:   c.timeout,
	})
	var wg sync.WaitGroup
	for i, site := range c.sites {
		wg.Add(1)
		go func(index int, target Site) {
			defer wg.Done()
			results[index] = probe(ctx, client, target)
		}(i, site)
	}
	wg.Wait()

	report := Report{Sites: results}
	if c.route != nil {
		report.Proxy = c.route()
	}
	return report
}

func probe(ctx context.Context, client *scrape.Client, site Site) Result {
	result := Result{ID: site.ID, Name: site.Name}
	rawURL := strings.TrimRight(strings.TrimSpace(site.BaseURL), "/") + "/"
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		result.Error = "站点地址无效"
		return result
	}
	result.Host = parsed.Hostname()

	started := time.Now()
	res, err := client.Do(ctx, scrape.Request{
		Method:  http.MethodGet,
		URL:     rawURL,
		Kind:    scrape.KindDocument,
		FetchSite: "none",
	})
	result.LatencyMs = time.Since(started).Milliseconds()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4<<10))
	result.Reachable = true
	result.StatusCode = res.StatusCode
	return result
}
