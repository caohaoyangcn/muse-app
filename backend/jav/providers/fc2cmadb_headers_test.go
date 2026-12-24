package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"muse-app/backend/scrape"
)

func TestFC2CMADBUsesBrowserNavigationHeaders(t *testing.T) {
	got := make(http.Header)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = fmt.Fprint(w, `<html><body><h1>作品标题</h1></body></html>`)
	}))
	defer srv.Close()

	provider := newTestFC2CMADB(srv.Client(), srv.URL, FC2CMADBConfig{Cookie: "ageVerified=true; fc2cmadb-session=fixture"})
	if _, err := provider.Lookup(context.Background(), "FC2-4970405"); err != nil {
		t.Fatal(err)
	}
	profile := scrape.DefaultProfile()
	want := map[string]string{
		"Accept-Language":           profile.AcceptLanguage,
		"Accept-Encoding":           profile.AcceptEncoding,
		"Cache-Control":             "max-age=0",
		"Priority":                  "u=0, i",
		"Sec-CH-UA":                 profile.SecCHUA,
		"Sec-CH-UA-Mobile":          profile.SecCHUAMobile,
		"Sec-CH-UA-Platform":        profile.SecCHUAPlatform,
		"Sec-Fetch-Dest":            "document",
		"Sec-Fetch-Mode":            "navigate",
		"Sec-Fetch-Site":            "same-origin",
		"Sec-Fetch-User":            "?1",
		"Upgrade-Insecure-Requests": "1",
	}
	for key, value := range want {
		if got.Get(key) != value {
			t.Fatalf("header %s=%q want=%q", key, got.Get(key), value)
		}
	}
	if got.Get("User-Agent") != profile.UserAgent || got.Get("Accept") != "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7" {
		t.Fatalf("browser headers not reproduced")
	}
	if got.Get("DNT") != "" {
		t.Fatalf("DNT = %q, want omitted", got.Get("DNT"))
	}
}
