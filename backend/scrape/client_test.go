package scrape

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

func TestDefaultProfileKeepsUserAgentAndClientHintsInSync(t *testing.T) {
	profile := DefaultProfile()
	if !strings.Contains(profile.UserAgent, "Chrome/"+chromeMajorVersion+".") {
		t.Fatalf("User-Agent = %q, want Chrome %s", profile.UserAgent, chromeMajorVersion)
	}
	if !strings.Contains(profile.SecCHUA, `v="`+chromeMajorVersion+`"`) {
		t.Fatalf("Sec-CH-UA = %q, want version %s", profile.SecCHUA, chromeMajorVersion)
	}
	for name, value := range map[string]string{
		"Accept-Language":    profile.AcceptLanguage,
		"Accept-Encoding":    profile.AcceptEncoding,
		"Sec-CH-UA-Mobile":   profile.SecCHUAMobile,
		"Sec-CH-UA-Platform": profile.SecCHUAPlatform,
	} {
		if strings.TrimSpace(value) == "" {
			t.Fatalf("profile field %s is empty", name)
		}
	}
	if !strings.Contains(profile.AcceptEncoding, "br") || !strings.Contains(profile.AcceptEncoding, "zstd") {
		t.Fatalf("Accept-Encoding = %q, want Chrome encodings", profile.AcceptEncoding)
	}
}

func TestDocumentRequestCarriesChromeNavigationHeaders(t *testing.T) {
	headers, serverURL := captureRequestHeaders(t, Request{
		Kind:   KindDocument,
		Cookie: "session=secret",
	}, func(spec *Request, serverURL string) {
		spec.URL = serverURL + "/IPX-228"
		spec.Referer = serverURL + "/"
	})

	profile := DefaultProfile()
	want := map[string]string{
		"User-Agent":                profile.UserAgent,
		"Accept-Language":           profile.AcceptLanguage,
		"Accept-Encoding":           profile.AcceptEncoding,
		"Sec-CH-UA":                 profile.SecCHUA,
		"Sec-CH-UA-Mobile":          profile.SecCHUAMobile,
		"Sec-CH-UA-Platform":        profile.SecCHUAPlatform,
		"Accept":                    documentAccept,
		"Cache-Control":             "max-age=0",
		"Priority":                  "u=0, i",
		"Sec-Fetch-Dest":            "document",
		"Sec-Fetch-Mode":            "navigate",
		"Sec-Fetch-Site":            "same-origin",
		"Sec-Fetch-User":            "?1",
		"Upgrade-Insecure-Requests": "1",
		"Referer":                   serverURL + "/",
		"Cookie":                    "session=secret",
	}
	for key, value := range want {
		if got := headers.Get(key); got != value {
			t.Fatalf("header %s = %q, want %q", key, got, value)
		}
	}
	if got := headers.Get("DNT"); got != "" {
		t.Fatalf("DNT = %q, want omitted", got)
	}
}

func TestAPIRequestCarriesXHRHeadersAndProviderHeaders(t *testing.T) {
	headers, serverURL := captureRequestHeaders(t, Request{
		Method:      http.MethodPost,
		Kind:        KindAPI,
		Body:        []byte(`{"search":"IPX-228"}`),
		ContentType: "application/json",
		Cookie:      "session=secret",
		Headers: http.Header{
			"X-CSRF-Token":     []string{"csrf-token"},
			"X-Requested-With": []string{"XMLHttpRequest"},
		},
	}, func(spec *Request, serverURL string) {
		spec.URL = serverURL + "/api/search"
		spec.Origin = serverURL
		spec.Referer = serverURL + "/cn/search/IPX-228"
	})

	want := map[string]string{
		"Accept":           apiAccept,
		"Content-Type":     "application/json",
		"Sec-Fetch-Dest":   "empty",
		"Sec-Fetch-Mode":   "cors",
		"Sec-Fetch-Site":   "same-origin",
		"X-CSRF-Token":     "csrf-token",
		"X-Requested-With": "XMLHttpRequest",
		"Origin":           serverURL,
		"Referer":          serverURL + "/cn/search/IPX-228",
		"Cookie":           "session=secret",
	}
	for key, value := range want {
		if got := headers.Get(key); got != value {
			t.Fatalf("header %s = %q, want %q", key, got, value)
		}
	}
	if got := headers.Get("Sec-Fetch-User"); got != "" {
		t.Fatalf("Sec-Fetch-User = %q, want omitted for API calls", got)
	}
}

func TestImageRequestUsesImageHeadersWithoutCookie(t *testing.T) {
	headers, _ := captureRequestHeaders(t, Request{
		Kind: KindImage,
	}, func(spec *Request, serverURL string) {
		spec.URL = serverURL + "/cover.jpg"
		spec.Referer = "https://cdn.example.test/article"
	})

	want := map[string]string{
		"Accept":         imageAccept,
		"Sec-Fetch-Dest": "image",
		"Sec-Fetch-Mode": "no-cors",
		"Sec-Fetch-Site": "cross-site",
		"Referer":        "https://cdn.example.test/article",
	}
	for key, value := range want {
		if got := headers.Get(key); got != value {
			t.Fatalf("header %s = %q, want %q", key, got, value)
		}
	}
	if got := headers.Get("Cookie"); got != "" {
		t.Fatalf("Cookie = %q, want omitted", got)
	}
}

func TestNewRequestAppliesImageHeadersWithoutSending(t *testing.T) {
	client := New(Config{Limiter: NoLimit})
	request, err := client.NewRequest(context.Background(), Request{
		URL:  "https://example.test/cover.jpg",
		Kind: KindImage,
	})
	if err != nil {
		t.Fatal(err)
	}
	profile := DefaultProfile()
	if request.Header.Get("User-Agent") != profile.UserAgent || request.Header.Get("Accept") != imageAccept || request.Header.Get("Sec-Fetch-Dest") != "image" {
		t.Fatalf("request headers = %v", request.Header)
	}
}

func TestClientHonorsPerRequestRedirectPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/next", http.StatusFound)
			return
		}
		_, _ = fmt.Fprint(w, "redirected")
	}))
	defer server.Close()

	client := New(Config{HTTPClient: server.Client(), Limiter: NoLimit})
	response, err := client.Do(context.Background(), Request{
		URL:  server.URL + "/start",
		Kind: KindDocument,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302 from redirect policy", response.StatusCode)
	}
}

func TestDecodesCompressedResponses(t *testing.T) {
	const plain = "browser encoded response body"
	cases := []struct {
		name     string
		encoding string
		encode   func(*bytes.Buffer) (io.WriteCloser, error)
	}{
		{"gzip", "gzip", func(buf *bytes.Buffer) (io.WriteCloser, error) { return gzip.NewWriter(buf), nil }},
		{"deflate", "deflate", func(buf *bytes.Buffer) (io.WriteCloser, error) { return zlib.NewWriter(buf), nil }},
		{"brotli", "br", func(buf *bytes.Buffer) (io.WriteCloser, error) { return brotli.NewWriter(buf), nil }},
		{"zstd", "zstd", func(buf *bytes.Buffer) (io.WriteCloser, error) { return zstd.NewWriter(buf) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var encoded bytes.Buffer
			writer, err := tc.encode(&encoded)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(writer, plain); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Encoding", tc.encoding)
				_, _ = w.Write(encoded.Bytes())
			}))
			defer server.Close()

			client := New(Config{HTTPClient: server.Client(), Limiter: NoLimit})
			response, err := client.Do(context.Background(), Request{URL: server.URL, Kind: KindDocument})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = response.Body.Close() }()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if string(body) != plain {
				t.Fatalf("decoded body = %q, want %q", body, plain)
			}
			if response.Header.Get("Content-Encoding") != "" {
				t.Fatalf("Content-Encoding was not cleared")
			}
		})
	}
}

func captureRequestHeaders(t *testing.T, spec Request, customize func(*Request, string)) (http.Header, string) {
	t.Helper()
	captured := make(http.Header)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = r.Header.Clone()
		_, _ = fmt.Fprint(w, "ok")
	}))
	defer server.Close()

	customize(&spec, server.URL)
	client := New(Config{HTTPClient: server.Client(), Limiter: NoLimit})
	response, err := client.Do(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		t.Fatal(err)
	}
	return captured, server.URL
}
