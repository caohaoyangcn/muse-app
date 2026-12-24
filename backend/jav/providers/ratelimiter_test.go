package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"muse-app/backend/scrape"
)

func TestNewJavBusUsesSharedGlobalLimiter(t *testing.T) {
	first := NewJavBus("https://javbus.invalid")
	second := NewJavBus("https://javbus.invalid")
	if first.http.Limiter() != second.http.Limiter() {
		t.Fatal("JavBus instances do not share the global request limiter")
	}
}

func TestJavBusFetchesShareOneLimiter(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/SMD-133" {
			_, _ = w.Write([]byte(`<html><body><h3>SMD-133</h3><p>識別碼: SMD-133</p></body></html>`))
			return
		}
		_, _ = w.Write([]byte("cover"))
	}))
	defer srv.Close()

	provider := NewJavBusWithConfig(srv.URL, RequestConfig{HTTP: scrape.Config{
		HTTPClient: srv.Client(),
		Limiter:    scrape.NoLimit,
	}})
	if _, err := provider.Lookup(context.Background(), "SMD-133"); err != nil {
		t.Fatal(err)
	}
	response, err := provider.Fetch(context.Background(), srv.URL+"/cover.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()

	if got := requests.Load(); got != 2 {
		t.Fatalf("HTTP requests = %d, want 2", got)
	}
}
