// Package scrape provides the shared browser-like HTTP client used by metadata
// providers: a single Chrome fingerprint profile, per-request header defaults,
// rate limiting and compression-aware transport setup.
package scrape

import "strings"

const (
	chromeMajorVersion = "152"

	chromeUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + chromeMajorVersion + ".0.0.0 Safari/537.36"
	chromeAcceptLanguage  = "zh-CN,zh;q=0.9,en;q=0.8,en-US;q=0.7,zh-TW;q=0.6"
	chromeAcceptEncoding  = "gzip, deflate, br, zstd"
	chromeSecCHUA         = `"Chromium";v="` + chromeMajorVersion + `", "Not?A_Brand";v="24", "Google Chrome";v="` + chromeMajorVersion + `"`
	chromeSecCHUAMobile   = "?0"
	chromeSecCHUAPlatform = `"Windows"`
)

const (
	documentAccept = "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7"
	apiAccept      = "application/json, text/plain, */*"
	imageAccept    = "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8"
)

// DefaultJitter is the fraction added to the base request interval. A base
// interval remains the minimum spacing; jitter only stretches the pause so
// requests do not look metronomic.
const DefaultJitter = 0.25

// Profile is one browser's fixed request fingerprint. Versioned values are
// kept together so User-Agent and Client Hints can never drift apart.
type Profile struct {
	UserAgent       string
	AcceptLanguage  string
	AcceptEncoding  string
	SecCHUA         string
	SecCHUAMobile   string
	SecCHUAPlatform string
}

// DefaultProfile returns the unified Chrome Windows profile used by every
// metadata provider.
func DefaultProfile() Profile {
	return Profile{
		UserAgent:       chromeUserAgent,
		AcceptLanguage:  chromeAcceptLanguage,
		AcceptEncoding:  chromeAcceptEncoding,
		SecCHUA:         chromeSecCHUA,
		SecCHUAMobile:   chromeSecCHUAMobile,
		SecCHUAPlatform: chromeSecCHUAPlatform,
	}
}

func (p Profile) withDefaults() Profile {
	d := DefaultProfile()
	if strings.TrimSpace(p.UserAgent) == "" {
		p.UserAgent = d.UserAgent
	}
	if strings.TrimSpace(p.AcceptLanguage) == "" {
		p.AcceptLanguage = d.AcceptLanguage
	}
	if strings.TrimSpace(p.AcceptEncoding) == "" {
		p.AcceptEncoding = d.AcceptEncoding
	}
	if strings.TrimSpace(p.SecCHUA) == "" {
		p.SecCHUA = d.SecCHUA
	}
	if strings.TrimSpace(p.SecCHUAMobile) == "" {
		p.SecCHUAMobile = d.SecCHUAMobile
	}
	if strings.TrimSpace(p.SecCHUAPlatform) == "" {
		p.SecCHUAPlatform = d.SecCHUAPlatform
	}
	return p
}

// Kind selects the default request headers for a Chrome navigation, XHR or
// image request.
type Kind int

const (
	KindDocument Kind = iota
	KindAPI
	KindImage
)
