package subtitle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fileDigest(content string) (int64, string) {
	sum := sha256.Sum256([]byte(content))
	return int64(len(content)), hex.EncodeToString(sum[:])
}

func testSpec(t *testing.T, files map[string]string) ModelSpec {
	t.Helper()
	spec := ModelSpec{ID: "tiny", Label: "Tiny", Repo: "test/tiny"}
	for name, content := range files {
		size, digest := fileDigest(content)
		spec.Files = append(spec.Files, ModelFile{Name: name, Size: size, SHA256: digest})
	}
	return spec
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestModelDownloadFallsBackAcrossSourcesAndVerifies(t *testing.T) {
	content := "weights-content"
	spec := testSpec(t, map[string]string{"model.bin": content})
	var mu sync.Mutex
	var hits []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.URL.Path)
		mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/modelscope/") {
			http.Error(w, "upstream unavailable", http.StatusBadGateway)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/hf-mirror/model.bin") {
			_, _ = w.Write([]byte(content))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	manager := NewModelManager(t.TempDir(), nil, nil)
	manager.catalog = []ModelSpec{spec}
	manager.httpClient = server.Client()
	manager.urlFor = func(repo, source, filename string) string {
		return server.URL + "/" + source + "/" + filename
	}

	if _, err := manager.Start("tiny", SourceAuto); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, 3*time.Second, func() bool { return manager.Installed("tiny") })

	got, err := os.ReadFile(filepath.Join(ModelDir(manager.dataDir, "tiny"), "model.bin"))
	if err != nil {
		t.Fatalf("read model: %v", err)
	}
	if string(got) != content {
		t.Fatalf("downloaded content = %q, want %q", got, content)
	}
	status := manager.Snapshot()[0]
	if !status.Installed || status.Download.Status != DownloadIdle || status.Download.Progress != 1 {
		t.Fatalf("unexpected model status: %+v", status)
	}
	mu.Lock()
	joined := strings.Join(hits, ",")
	mu.Unlock()
	if !strings.Contains(joined, "/modelscope/model.bin") || !strings.Contains(joined, "/hf-mirror/model.bin") {
		t.Fatalf("expected ModelScope failure then HF-Mirror success, hits=%v", hits)
	}
}

func TestModelDownloadResumesPartialFile(t *testing.T) {
	content := "0123456789abcdefghij"
	spec := testSpec(t, map[string]string{"model.bin": content})
	split := len(content) / 2
	var rangeHeader string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		rangeHeader = r.Header.Get("Range")
		mu.Unlock()
		if r.URL.Path != "/modelscope/model.bin" {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "model.bin", time.Time{}, strings.NewReader(content))
	}))
	defer server.Close()

	manager := NewModelManager(t.TempDir(), nil, nil)
	manager.catalog = []ModelSpec{spec}
	manager.httpClient = server.Client()
	manager.urlFor = func(repo, source, filename string) string {
		return server.URL + "/" + source + "/" + filename
	}
	dir := ModelDir(manager.dataDir, "tiny")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(dir, "model.bin.part")
	if err := os.WriteFile(part, []byte(content[:split]), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := manager.Start("tiny", SourceModelScope); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, 3*time.Second, func() bool { return manager.Installed("tiny") })

	mu.Lock()
	gotRange := rangeHeader
	mu.Unlock()
	if gotRange != fmt.Sprintf("bytes=%d-", split) {
		t.Fatalf("Range header = %q, want bytes=%d-", gotRange, split)
	}
	got, err := os.ReadFile(filepath.Join(dir, "model.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content {
		t.Fatalf("resumed content = %q, want %q", got, content)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatalf("part file should be renamed away, stat err=%v", err)
	}
}

func TestModelDownloadReportsChecksumMismatch(t *testing.T) {
	content := "expected-content"
	spec := testSpec(t, map[string]string{"model.bin": content})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered-content")) // same length, different bytes
	}))
	defer server.Close()

	manager := NewModelManager(t.TempDir(), nil, nil)
	manager.catalog = []ModelSpec{spec}
	manager.httpClient = server.Client()
	manager.urlFor = func(repo, source, filename string) string {
		return server.URL + "/" + filename
	}

	if _, err := manager.Start("tiny", SourceModelScope); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, 3*time.Second, func() bool {
		return manager.State("tiny").Status == DownloadError
	})
	state := manager.State("tiny")
	if !strings.Contains(state.Error, "校验失败") {
		t.Fatalf("error = %q, want checksum failure", state.Error)
	}
	if manager.Installed("tiny") {
		t.Fatal("corrupt download must not be marked installed")
	}
	part := filepath.Join(ModelDir(manager.dataDir, "tiny"), "model.bin.part")
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatalf("corrupt part should be removed, stat err=%v", err)
	}
}

func TestModelDownloadCancelKeepsPartialFile(t *testing.T) {
	content := strings.Repeat("x", 1024)
	spec := testSpec(t, map[string]string{"model.bin": content})
	chunkSent := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		w.Header().Set("Content-Length", fmt.Sprint(len(content)))
		_, _ = w.Write([]byte(content[:128]))
		if flusher != nil {
			flusher.Flush()
		}
		close(chunkSent)
		<-r.Context().Done()
	}))
	defer server.Close()

	manager := NewModelManager(t.TempDir(), nil, nil)
	manager.catalog = []ModelSpec{spec}
	manager.httpClient = server.Client()
	manager.urlFor = func(repo, source, filename string) string {
		return server.URL + "/" + filename
	}

	if _, err := manager.Start("tiny", SourceModelScope); err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case <-chunkSent:
	case <-time.After(3 * time.Second):
		t.Fatal("server never received chunk request")
	}
	part := filepath.Join(ModelDir(manager.dataDir, "tiny"), "model.bin.part")
	waitFor(t, 3*time.Second, func() bool {
		info, err := os.Stat(part)
		return err == nil && info.Size() > 0
	})
	if _, err := manager.Cancel("tiny"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if manager.Installed("tiny") {
		t.Fatal("canceled download must not be installed")
	}
	if state := manager.State("tiny"); state.Status != DownloadIdle {
		t.Fatalf("state after cancel = %+v, want idle", state)
	}
	info, err := os.Stat(part)
	if err != nil {
		t.Fatalf("partial file should remain for resume: %v", err)
	}
	if info.Size() <= 0 || info.Size() > int64(len(content)) {
		t.Fatalf("unexpected partial size: %d", info.Size())
	}
}

func TestDeleteModelRemovesFiles(t *testing.T) {
	content := "weights"
	spec := testSpec(t, map[string]string{"model.bin": content})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(content))
	}))
	defer server.Close()
	manager := NewModelManager(t.TempDir(), nil, nil)
	manager.catalog = []ModelSpec{spec}
	manager.httpClient = server.Client()
	manager.urlFor = func(repo, source, filename string) string { return server.URL + "/" + filename }
	if _, err := manager.Start("tiny", SourceModelScope); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 3*time.Second, func() bool { return manager.Installed("tiny") })
	if err := manager.Delete("tiny"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(ModelDir(manager.dataDir, "tiny")); !os.IsNotExist(err) {
		t.Fatalf("model dir still exists, err=%v", err)
	}
}

func TestNormalizeDownloadSource(t *testing.T) {
	cases := map[string]string{
		"":               SourceAuto,
		"auto":           SourceAuto,
		" ModelScope ":   SourceModelScope,
		"hf-mirror":      SourceHFMirror,
		"huggingface":    SourceHuggingFace,
		"unknown-source": "",
	}
	for input, want := range cases {
		if got := NormalizeDownloadSource(input); got != want {
			t.Errorf("NormalizeDownloadSource(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestModelDownloadUsesConfiguredProxy(t *testing.T) {
	content := "proxied-weights"
	spec := testSpec(t, map[string]string{"model.bin": content})
	var mu sync.Mutex
	hits := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "models.example" {
			t.Errorf("proxy request host = %q, want models.example", r.URL.Host)
		}
		mu.Lock()
		hits++
		mu.Unlock()
		_, _ = w.Write([]byte(content))
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatalf("parse proxy URL: %v", err)
	}

	manager := NewModelManager(t.TempDir(), nil, nil)
	manager.catalog = []ModelSpec{spec}
	manager.urlFor = func(repo, source, filename string) string {
		return "http://models.example/" + source + "/" + filename
	}
	manager.SetProxyFunc(func(*http.Request) (*url.URL, error) {
		return proxyURL, nil
	})

	if _, err := manager.Start("tiny", SourceModelScope); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, 3*time.Second, func() bool { return manager.Installed("tiny") })
	got, err := os.ReadFile(filepath.Join(ModelDir(manager.dataDir, "tiny"), "model.bin"))
	if err != nil {
		t.Fatalf("read model: %v", err)
	}
	if string(got) != content {
		t.Fatalf("downloaded content = %q, want %q", got, content)
	}
	mu.Lock()
	gotHits := hits
	mu.Unlock()
	if gotHits == 0 {
		t.Fatal("download did not go through the configured proxy")
	}
}
