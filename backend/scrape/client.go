package scrape

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Config configures a shared scraping HTTP client. Providers supply the
// site-specific rate interval and any transport override; the browser profile
// defaults to the unified Chrome profile.
type Config struct {
	Profile    Profile
	Interval   time.Duration
	Jitter     float64
	Timeout    time.Duration
	Transport  http.RoundTripper
	Limiter    Limiter
	HTTPClient *http.Client
}

// Request describes one outbound request. Providers set only the fields that
// differ from the shared browser defaults.
type Request struct {
	Method        string
	URL           string
	Kind          Kind
	Body          []byte
	ContentType   string
	Cookie        string
	Referer       string
	Origin        string
	Headers       http.Header
	FetchSite     string
	CheckRedirect func(*http.Request, []*http.Request) error
}

// Client applies browser headers, rate limits and decoding around an
// underlying http.Client.
type Client struct {
	profile Profile
	client  *http.Client
	limiter Limiter
}

// New builds a client from cfg. Passing HTTPClient or Transport is mostly for
// tests and for callers that already own a proxy-tracked transport.
func New(cfg Config) *Client {
	profile := cfg.Profile.withDefaults()
	limiter := cfg.Limiter
	if limiter == nil {
		limiter = NewLimiter(cfg.Interval, cfg.Jitter)
	}

	var base *http.Client
	if cfg.HTTPClient != nil {
		clone := *cfg.HTTPClient
		base = &clone
	} else {
		base = &http.Client{}
	}
	if base.Transport == nil {
		if cfg.Transport != nil {
			base.Transport = cfg.Transport
		} else {
			base.Transport = defaultTransport()
		}
	}
	if base.Transport != nil {
		base.Transport = &decompressingTransport{next: base.Transport}
	}
	if base.Timeout == 0 && cfg.Timeout > 0 {
		base.Timeout = cfg.Timeout
	}
	return &Client{profile: profile, client: base, limiter: limiter}
}

// Limiter exposes the client's limiter so callers can share it across
// provider instances.
func (c *Client) Limiter() Limiter {
	if c == nil {
		return nil
	}
	return c.limiter
}

// NewRequest builds a request with the shared browser headers applied without
// sending it. Callers that must use a provider-owned HTTP client still get the
// same fingerprint as Client.Do.
func (c *Client) NewRequest(ctx context.Context, spec Request) (*http.Request, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	method := spec.Method
	if method == "" {
		method = http.MethodGet
	}
	var body *bytes.Reader
	if len(spec.Body) > 0 {
		body = bytes.NewReader(spec.Body)
	}
	var req *http.Request
	var err error
	if body != nil {
		req, err = http.NewRequestWithContext(ctx, method, spec.URL, body)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, spec.URL, nil)
	}
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req, spec)
	return req, nil
}

// Do builds, signs, throttles and sends one request.
func (c *Client) Do(ctx context.Context, spec Request) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := c.NewRequest(ctx, spec)
	if err != nil {
		return nil, err
	}

	client := c.client
	if spec.CheckRedirect != nil {
		clone := *client
		clone.CheckRedirect = spec.CheckRedirect
		client = &clone
	}
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	return client.Do(req)
}

func (c *Client) applyHeaders(req *http.Request, spec Request) {
	profile := c.profile
	headers := req.Header
	headers.Set("User-Agent", profile.UserAgent)
	headers.Set("Accept-Language", profile.AcceptLanguage)
	headers.Set("Accept-Encoding", profile.AcceptEncoding)
	headers.Set("Sec-CH-UA", profile.SecCHUA)
	headers.Set("Sec-CH-UA-Mobile", profile.SecCHUAMobile)
	headers.Set("Sec-CH-UA-Platform", profile.SecCHUAPlatform)

	switch spec.Kind {
	case KindDocument:
		headers.Set("Accept", documentAccept)
		headers.Set("Cache-Control", "max-age=0")
		headers.Set("Priority", "u=0, i")
		headers.Set("Sec-Fetch-Dest", "document")
		headers.Set("Sec-Fetch-Mode", "navigate")
		headers.Set("Sec-Fetch-User", "?1")
		headers.Set("Upgrade-Insecure-Requests", "1")
	case KindAPI:
		headers.Set("Accept", apiAccept)
		headers.Set("Sec-Fetch-Dest", "empty")
		headers.Set("Sec-Fetch-Mode", "cors")
	case KindImage:
		headers.Set("Accept", imageAccept)
		headers.Set("Sec-Fetch-Dest", "image")
		headers.Set("Sec-Fetch-Mode", "no-cors")
	}

	fetchSite := strings.TrimSpace(spec.FetchSite)
	if fetchSite == "" {
		fetchSite = inferFetchSite(spec.Kind, spec.URL, spec.Referer, spec.Origin)
	}
	if fetchSite != "" {
		headers.Set("Sec-Fetch-Site", fetchSite)
	}
	if spec.ContentType != "" {
		headers.Set("Content-Type", spec.ContentType)
	}
	if spec.Cookie != "" {
		headers.Set("Cookie", spec.Cookie)
	}
	if spec.Referer != "" {
		headers.Set("Referer", spec.Referer)
	}
	if spec.Origin != "" {
		headers.Set("Origin", spec.Origin)
	}
	for key, values := range spec.Headers {
		if len(values) == 0 {
			continue
		}
		headers.Del(key)
		for _, value := range values {
			headers.Add(key, value)
		}
	}
}

func inferFetchSite(kind Kind, rawURL, referer, origin string) string {
	source := strings.TrimSpace(origin)
	if source == "" {
		source = strings.TrimSpace(referer)
	}
	if source == "" {
		if kind == KindDocument {
			return "none"
		}
		return "same-origin"
	}
	if sameOrigin(rawURL, source) {
		return "same-origin"
	}
	return "cross-site"
}

func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil || ua.Host == "" || ub.Host == "" {
		return false
	}
	if !strings.EqualFold(ua.Scheme, ub.Scheme) {
		return false
	}
	return strings.EqualFold(ua.Host, ub.Host)
}
