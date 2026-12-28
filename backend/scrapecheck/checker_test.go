package scrapecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"muse-app/backend/netproxy"
)

func TestCheckerReportsReachableForHTTPResponses(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/" {
			t.Errorf("probe request = %s %s, want GET /", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ok.Close()
	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer forbidden.Close()

	checker := NewChecker(nil, []Site{
		{ID: "javbus", Name: "JavBus", BaseURL: ok.URL},
		{ID: "fc2", Name: "FC2CMADB", BaseURL: forbidden.URL},
	}, func() netproxy.Route {
		return netproxy.Route{Kind: "system", Address: "http://127.0.0.1:7890"}
	})

	report := checker.Check(context.Background())
	if report.Proxy.Kind != "system" || report.Proxy.Address != "http://127.0.0.1:7890" {
		t.Fatalf("proxy route = %+v", report.Proxy)
	}
	if len(report.Sites) != 2 {
		t.Fatalf("site count = %d", len(report.Sites))
	}
	first, second := report.Sites[0], report.Sites[1]
	if !first.Reachable || first.StatusCode != http.StatusOK || first.Error != "" {
		t.Fatalf("ok site = %+v", first)
	}
	if !second.Reachable || second.StatusCode != http.StatusForbidden {
		t.Fatalf("403 site should still be reachable: %+v", second)
	}
	if first.ID != "javbus" || first.Name != "JavBus" || first.Host != "127.0.0.1" {
		t.Fatalf("identity = %+v", first)
	}
	if first.LatencyMs < 0 || second.LatencyMs < 0 {
		t.Fatalf("negative latency: %+v %+v", first, second)
	}
}

func TestCheckerReportsTransportFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := srv.URL
	srv.Close()

	checker := NewChecker(nil, []Site{{ID: "javbus", Name: "JavBus", BaseURL: closedURL}}, nil)
	report := checker.Check(context.Background())
	if len(report.Sites) != 1 {
		t.Fatalf("site count = %d", len(report.Sites))
	}
	got := report.Sites[0]
	if got.Reachable || got.StatusCode != 0 || got.Error == "" {
		t.Fatalf("unreachable site = %+v", got)
	}
}

func TestCheckerTimesOutSlowSite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
	}))
	defer srv.Close()

	checker := NewChecker(nil, []Site{{ID: "slow", Name: "Slow", BaseURL: srv.URL}}, nil)
	checker.timeout = 30 * time.Millisecond
	report := checker.Check(context.Background())
	got := report.Sites[0]
	if got.Reachable || got.Error == "" {
		t.Fatalf("slow site = %+v", got)
	}
}
