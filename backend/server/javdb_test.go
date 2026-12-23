package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"muse-app/backend/api"
	"muse-app/backend/database"
	"muse-app/backend/javdb"
	"muse-app/backend/settings"
	"muse-app/backend/video"
)

func newPairedExtensionServer(t *testing.T, accessKey string) (*Server, string, string, int64) {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	videoRepo := video.NewSQLiteRepository(db)
	v := &video.Video{
		Path: filepath.Join(dir, "abp-576.mp4"), FileName: "abp-576.mp4", Status: video.StatusAvailable,
	}
	if err := videoRepo.Create(v); err != nil {
		t.Fatal(err)
	}

	lib := api.New(video.NewService(videoRepo, nil, dir, log, nil), log)
	store := settings.New(db)
	svc := javdb.NewService(javdb.NewSQLiteRepository(db), store, nil, log)
	lib.SetJavDBService(svc)
	if err := svc.EnsureTask(v.ID, "ABP-576", 77); err != nil {
		t.Fatal(err)
	}
	token, err := svc.PairingToken()
	if err != nil {
		t.Fatal(err)
	}

	srv := New(lib, dir, log)
	srv.SetAccessKey(accessKey)
	listenLoopback(srv)
	info, err := srv.Start(0)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv, "http://127.0.0.1:" + strconv.Itoa(info.Port), token, v.ID
}

func pairedRequest(t *testing.T, method, url, body, token, origin string) (*http.Response, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(raw)
}

func TestJavDBPairedExtensionRequiresPairingToken(t *testing.T) {
	_, base, token, _ := newPairedExtensionServer(t, testAccessKey)
	jobs := base + "/api/extension/javdb/jobs"

	res, body := pairedRequest(t, http.MethodGet, jobs, "", "", "chrome-extension://abcdefghijklmnop")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token = %d, body = %s; want 401", res.StatusCode, body)
	}
	res, body = pairedRequest(t, http.MethodGet, jobs, "", "wrong-token", "chrome-extension://abcdefghijklmnop")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d, body = %s; want 401", res.StatusCode, body)
	}
	res, body = pairedRequest(t, http.MethodGet, jobs, "", testAccessKey, "chrome-extension://abcdefghijklmnop")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("LAN access key must not pair the extension: %d, body = %s", res.StatusCode, body)
	}

	res, body = pairedRequest(t, http.MethodGet, jobs, "", token, "chrome-extension://abcdefghijklmnop")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("valid pairing = %d, body = %s; want 200", res.StatusCode, body)
	}
	var payload javdbJobsResponse
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode jobs: %v", err)
	}
	if len(payload.Jobs) != 1 || payload.Jobs[0].Code != "ABP-576" {
		t.Fatalf("jobs = %#v, want one ABP-576 job", payload.Jobs)
	}
}

func TestJavDBPairedExtensionSecurityBoundaries(t *testing.T) {
	_, base, token, _ := newPairedExtensionServer(t, testAccessKey)
	endpoint := base + "/api/extension/javdb/heartbeat"
	body := `{"loggedIn":true,"version":"0.2.0"}`

	res, responseBody := pairedRequest(t, http.MethodPost, endpoint, body, token, "https://evil.example")
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("bad origin = %d, body = %s; want 403", res.StatusCode, responseBody)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("bad origin allow-origin = %q, want none", got)
	}

	req, err := http.NewRequest(http.MethodGet, base+"/api/extension/javdb/jobs", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "attacker.example"
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("non-loopback Host = %d, want 403", res.StatusCode)
	}

	res, responseBody = pairedRequest(t, http.MethodPost, endpoint, body, token, "chrome-extension://abcdefghijklmnop")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("extension heartbeat = %d, body = %s; want 200", res.StatusCode, responseBody)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "chrome-extension://abcdefghijklmnop" {
		t.Fatalf("allow-origin = %q, want extension origin", got)
	}
}

func TestJavDBPairedExtensionPreflight(t *testing.T) {
	_, base, _, _ := newPairedExtensionServer(t, testAccessKey)
	url := base + "/api/extension/javdb/result"

	res, _ := pairedRequest(t, http.MethodOptions, url, "", "", "chrome-extension://abcdefghijklmnop")
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("extension preflight = %d, want 204", res.StatusCode)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "chrome-extension://abcdefghijklmnop" {
		t.Fatalf("preflight allow-origin = %q", got)
	}
	if got := res.Header.Get("Access-Control-Allow-Headers"); got == "" {
		t.Fatal("preflight did not allow auth/content headers")
	}

	res, _ = pairedRequest(t, http.MethodOptions, url, "", "", "https://evil.example")
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign preflight = %d, want 403", res.StatusCode)
	}
}

func TestJavDBPairingHelpers(t *testing.T) {
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"127.0.0.1:8899", true},
		{"localhost:8899", true},
		{"[::1]:8899", true},
		{"192.168.1.20:8899", false},
		{"evil.example:8899", false},
		{"", false},
	} {
		if got := javdbLoopbackHostAllowed(tc.host); got != tc.want {
			t.Errorf("javdbLoopbackHostAllowed(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8899/api/extension/javdb/heartbeat", nil)
	req.Host = "127.0.0.1:8899"
	req.RemoteAddr = "192.168.1.40:52100"
	if pairedExtensionRequestAllowed(req, "chrome-extension://abcdefghijklmnop") {
		t.Fatal("a LAN remote address must not pass the paired extension guard")
	}
	req.RemoteAddr = "127.0.0.1:52100"
	if !pairedExtensionRequestAllowed(req, "chrome-extension://abcdefghijklmnop") {
		t.Fatal("loopback + extension origin should be allowed")
	}
	if pairedExtensionRequestAllowed(req, "https://javdb.com") {
		t.Fatal("a web origin must not pass the paired extension guard")
	}
}

func TestJavDBResultSubmissionAndSnapshot(t *testing.T) {
	_, base, token, videoID := newPairedExtensionServer(t, testAccessKey)
	origin := "chrome-extension://abcdefghijklmnop"
	submission := `{"videoId":` + strconv.FormatInt(videoID, 10) + `,"code":"ABP-576","result":"ok","rating":4.43,"ratingCount":2302,"candidateCount":2,"candidates":[{"author":"akari","content":"表演自然，节奏舒服。","usefulCount":128,"postedAt":"2025-09-12"},{"author":"owl","content":"画面很好。","usefulCount":86,"postedAt":"2025-09-10"}]}`
	res, body := pairedRequest(t, http.MethodPost, base+"/api/extension/javdb/result", submission, token, origin)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("submit result = %d, body = %s; want 200", res.StatusCode, body)
	}

	// The detail read stays behind the LAN access key; a paired extension cannot
	// read the whole library through its own route.
	res, _ = pairedRequest(t, http.MethodGet, base+"/api/videos/"+strconv.FormatInt(videoID, 10)+"/javdb", "", "", "")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("detail snapshot without LAN key = %d, want 401", res.StatusCode)
	}
	res, body = pairedRequest(t, http.MethodGet, base+"/api/videos/"+strconv.FormatInt(videoID, 10)+"/javdb", "", testAccessKey, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("detail snapshot with LAN key = %d, body = %s; want 200", res.StatusCode, body)
	}

	// Let the persisted result settle into the job so a failed wake callback cannot
	// silently leave the queue stuck on a future implementation change.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		var payload javdb.Snapshot
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.SyncStatus == javdb.JobResultReady {
			return
		}
		time.Sleep(10 * time.Millisecond)
		_, body = pairedRequest(t, http.MethodGet, base+"/api/videos/"+strconv.FormatInt(videoID, 10)+"/javdb", "", testAccessKey, "")
	}
	t.Fatal("extension submission never reached result_ready")
}
