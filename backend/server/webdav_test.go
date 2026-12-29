package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"muse-app/backend/api"
	"muse-app/backend/database"
	"muse-app/backend/subtitle"
	"muse-app/backend/video"
)

type webdavFixture struct {
	baseURL  string
	videoDir string
	zhPath   string
	assPath  string
	jaPath   string
	onlyJA   string
	virtual  []string // virtual path segments of the first video
}

func newWebDAVTestServer(t *testing.T) *webdavFixture {
	t.Helper()
	dir := t.TempDir()
	videoDir := filepath.Join(dir, "lib", "2026")
	if err := os.MkdirAll(videoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mediaPath := filepath.Join(videoDir, "Sample.mp4")
	payload := bytes.Repeat([]byte("0123456789"), 10)
	if err := os.WriteFile(mediaPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	jaOnlyPath := filepath.Join(videoDir, "JAOnly.mkv")
	if err := os.WriteFile(jaOnlyPath, []byte("mkv-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	repo := video.NewSQLiteRepository(db)
	lib := api.New(video.NewService(repo, nil, dir, log, nil), log)

	first := &video.Video{
		Path: mediaPath, FileName: "Sample.mp4",
		FileSize: int64(len(payload)), Status: video.StatusAvailable,
	}
	second := &video.Video{
		Path: jaOnlyPath, FileName: "JAOnly.mkv",
		FileSize: 9, Status: video.StatusAvailable,
	}
	remote := &video.Video{
		Path: video.RemotePathKey(7, "/remote.mp4"), FileName: "remote.mp4",
		Status: video.StatusAvailable, SourceID: 7, RemotePath: "/remote.mp4",
	}
	for _, v := range []*video.Video{first, second, remote} {
		if err := repo.Create(v); err != nil {
			t.Fatal(err)
		}
	}

	subStore := subtitle.NewStore(db)
	subDir := filepath.Join(dir, subtitle.RelativeDir)
	writeSub := func(videoID int64, lang, body string) string {
		path := filepath.Join(subDir, strconv.FormatInt(videoID, 10), lang+".srt")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// Deliberately no BOM: the WebDAV view must add one on the fly for older
	// generated data-dir copies too.
	// Old data-dir ja.srt files are deliberately present: the WebDAV view must
	// never expose or serve Japanese tracks, even for legacy records.
	writeSub(first.ID, "ja", "1\r\n00:00:01,000 --> 00:00:02,000\r\nこんにちは\r\n")
	writeSub(first.ID, "zh", "1\r\n00:00:01,000 --> 00:00:02,000\r\n你好\r\n")
	writeSub(second.ID, "ja", "1\r\n00:00:01,000 --> 00:00:02,000\r\n元気\r\n")
	assPath := filepath.Join(subDir, strconv.FormatInt(first.ID, 10), "zh.ass")
	assBody := "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\nStyle: ZH,Microsoft YaHei,58\nStyle: JA,Microsoft YaHei,34\n\n[Events]\nDialogue: 0,0:00:01.00,0:00:02.00,ZH,,0,0,0,,{\\rZH}你好\\N{\\rJA}こんにちは\n"
	if err := os.WriteFile(assPath, []byte(assBody), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, res := range []subtitle.FinishResult{
		{Status: subtitle.StatusReady, HasZh: true, SegmentCount: 1},
		{Status: subtitle.StatusReady, HasZh: false, SegmentCount: 1},
	} {
		id := first.ID
		if !res.HasZh {
			id = second.ID
		}
		if err := subStore.Finish(id, res, 1); err != nil {
			t.Fatal(err)
		}
	}
	subSvc := subtitle.NewService(subStore, dir, "", nil, log)
	lib.SetSubtitleService(subSvc)

	srv := New(lib, dir, log)
	srv.SetAccessKey(testAccessKey)
	listenLoopback(srv)
	info, err := srv.Start(0)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	return &webdavFixture{
		baseURL:  "http://127.0.0.1:" + strconv.Itoa(info.Port),
		videoDir: videoDir,
		zhPath:   filepath.Join(subDir, strconv.FormatInt(first.ID, 10), "zh.srt"),
		assPath:  assPath,
		jaPath:   filepath.Join(subDir, strconv.FormatInt(first.ID, 10), "ja.srt"),
		onlyJA:   filepath.Join(subDir, strconv.FormatInt(second.ID, 10), "ja.srt"),
		virtual:  virtualPathSegments(mediaPath),
	}
}

func escapeDAVSegments(segs []string) string {
	out := make([]string, len(segs))
	for i, seg := range segs {
		out[i] = url.PathEscape(seg)
	}
	return strings.Join(out, "/")
}

func (f *webdavFixture) fileURL(t *testing.T, segs []string, name string) string {
	t.Helper()
	if len(segs) == 0 {
		t.Fatal("empty virtual path")
	}
	segs = append(append([]string(nil), segs[:len(segs)-1]...), name)
	return f.baseURL + "/dav/" + escapeDAVSegments(segs)
}

func (f *webdavFixture) dirURL(t *testing.T) string {
	t.Helper()
	if len(f.virtual) < 2 {
		t.Fatalf("virtual path too short: %v", f.virtual)
	}
	return f.baseURL + "/dav/" + escapeDAVSegments(f.virtual[:len(f.virtual)-1]) + "/"
}

func webdavDo(t *testing.T, method, target, body string, auth bool) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if method == "PROPFIND" {
		req.Header.Set("Depth", "1")
		req.Header.Set("Content-Type", "application/xml")
	}
	if auth {
		req.SetBasicAuth("muse", testAccessKey)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, data
}

func TestWebDAVRequiresBasicAuth(t *testing.T) {
	f := newWebDAVTestServer(t)

	res, _ := webdavDo(t, "PROPFIND", f.dirURL(t), "", false)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", res.StatusCode)
	}
	if got := res.Header.Get("WWW-Authenticate"); !strings.Contains(got, "Basic") {
		t.Fatalf("WWW-Authenticate = %q, want a Basic challenge", got)
	}

	req, err := http.NewRequest("PROPFIND", f.dirURL(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("muse", "wrong-password")
	bad, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = bad.Body.Close()
	if bad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", bad.StatusCode)
	}
}

func TestWebDAVPROPFINDListingsVideosAndChineseSidecar(t *testing.T) {
	f := newWebDAVTestServer(t)

	res, body := webdavDo(t, "PROPFIND", f.dirURL(t), "", true)
	if res.StatusCode != http.StatusMultiStatus {
		t.Fatalf("status = %d, want 207: %s", res.StatusCode, body)
	}
	text := string(body)
	for _, want := range []string{"Sample.mp4", "Sample.srt", "Sample.ass", "JAOnly.mkv"} {
		if !strings.Contains(text, want) {
			t.Errorf("PROPFIND body missing %q:\n%s", want, text)
		}
	}
	for _, forbidden := range []string{"Sample.ja.srt", "JAOnly.srt", "JAOnly.ass", ".zh.srt"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("PROPFIND body must not expose %q:\n%s", forbidden, text)
		}
	}
	if strings.Contains(text, "remote.mp4") {
		t.Errorf("remote cloud video must be hidden:\n%s", text)
	}
}

func TestWebDAVServesVideoWithRangeAndSubtitlesWithBOM(t *testing.T) {
	f := newWebDAVTestServer(t)

	videoURL := f.fileURL(t, f.virtual, "Sample.mp4")
	req, err := http.NewRequest(http.MethodGet, videoURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("muse", testAccessKey)
	req.Header.Set("Range", "bytes=0-9")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	videoBody, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status = %d, want 206", res.StatusCode)
	}
	if string(videoBody) != "0123456789" {
		t.Fatalf("range body = %q, want 0123456789", videoBody)
	}
	if got := res.Header.Get("Content-Range"); got != "bytes 0-9/100" {
		t.Fatalf("Content-Range = %q", got)
	}

	zhRes, zhBody := webdavDo(t, http.MethodGet, f.fileURL(t, f.virtual, "Sample.srt"), "", true)
	if zhRes.StatusCode != http.StatusOK {
		t.Fatalf("zh status = %d", zhRes.StatusCode)
	}
	if !bytes.HasPrefix(zhBody, []byte("\xef\xbb\xbf")) {
		t.Fatalf("zh subtitle must start with a UTF-8 BOM: %q", zhBody)
	}
	if !bytes.Contains(zhBody, []byte("你好")) || bytes.Contains(zhBody, []byte("こんにちは")) {
		t.Fatalf("zh subtitle content = %q", zhBody)
	}

	assRes, assBody := webdavDo(t, http.MethodGet, f.fileURL(t, f.virtual, "Sample.ass"), "", true)
	if assRes.StatusCode != http.StatusOK {
		t.Fatalf("ass status = %d", assRes.StatusCode)
	}
	if !bytes.HasPrefix(assBody, []byte("\xef\xbb\xbf")) {
		t.Fatalf("ass subtitle must start with a UTF-8 BOM: %q", assBody)
	}
	if !bytes.Contains(assBody, []byte("{\\rZH}你好\\N{\\rJA}こんにちは")) {
		t.Fatalf("ass subtitle content = %q", assBody)
	}
	if got := assRes.Header.Get("Content-Type"); !strings.Contains(got, "x-ssa") {
		t.Fatalf("ass Content-Type = %q, want text/x-ssa", got)
	}

	if res, body := webdavDo(t, http.MethodGet, f.fileURL(t, f.virtual, "Sample.ja.srt"), "", true); res.StatusCode != http.StatusNotFound {
		t.Fatalf("legacy Japanese subtitle status=%d body=%q, want 404", res.StatusCode, body)
	}
	if res, body := webdavDo(t, http.MethodGet, f.fileURL(t, f.virtual, "JAOnly.srt"), "", true); res.StatusCode != http.StatusNotFound {
		t.Fatalf("JA-only record must not expose a subtitle track: status=%d body=%q", res.StatusCode, body)
	}
	if _, err := os.Stat(f.zhPath); err != nil {
		t.Fatalf("fixture zh file missing: %v", err)
	}
	if _, err := os.Stat(f.assPath); err != nil {
		t.Fatalf("fixture ass file missing: %v", err)
	}
	if _, err := os.Stat(f.onlyJA); err != nil {
		t.Fatalf("fixture ja file missing: %v", err)
	}
}

func TestWebDAVRootAndOptions(t *testing.T) {
	f := newWebDAVTestServer(t)
	res, body := webdavDo(t, "PROPFIND", f.baseURL+"/dav", "", true)
	if res.StatusCode != http.StatusMultiStatus {
		t.Fatalf("root PROPFIND status = %d: %s", res.StatusCode, body)
	}
	if !strings.Contains(string(body), f.virtual[0]) {
		t.Fatalf("root PROPFIND missing top folder %q: %s", f.virtual[0], body)
	}
	opt, _ := webdavDo(t, http.MethodOptions, f.baseURL+"/dav/", "", true)
	if opt.StatusCode != http.StatusOK {
		t.Fatalf("OPTIONS status = %d, want 200", opt.StatusCode)
	}
	if opt.Header.Get("DAV") == "" || !strings.Contains(opt.Header.Get("Allow"), "PROPFIND") {
		t.Fatalf("OPTIONS headers DAV=%q Allow=%q", opt.Header.Get("DAV"), opt.Header.Get("Allow"))
	}
}

func TestWebDAVIsReadOnly(t *testing.T) {
	f := newWebDAVTestServer(t)
	target := f.fileURL(t, f.virtual, "Sample.mp4")
	for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPost} {
		res, _ := webdavDo(t, method, target, "data", true)
		if res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s status = %d, want 405", method, res.StatusCode)
		}
	}
	res, _ := webdavDo(t, http.MethodGet, f.baseURL+"/dav/"+escapeDAVSegments(append(append([]string(nil), f.virtual[:len(f.virtual)-2]...), "missing.mp4")), "", true)
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("missing file status = %d, want 404", res.StatusCode)
	}
}

func TestVirtualPathSegmentsAndTraversal(t *testing.T) {
	got := virtualPathSegments(`E:\video\2026\SSIS-001.mp4`)
	if strings.Join(got, "/") != "E/video/2026/SSIS-001.mp4" {
		t.Fatalf("segments = %v", got)
	}
	for _, raw := range []string{"/../etc/passwd", "/a/../b", "/a/./b", "/a//b", "/a\\b"} {
		if _, ok := splitDAVPath(raw); ok {
			t.Errorf("splitDAVPath(%q) accepted a traversal or malformed path", raw)
		}
	}
}

func TestWebDAVEntriesEndpointCarriesSubtitleAvailability(t *testing.T) {
	f := newWebDAVTestServer(t)

	req, err := http.NewRequest(http.MethodGet, f.baseURL+"/api/webdav/entries", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+testAccessKey)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("status = %d, want 200: %s", res.StatusCode, body)
	}
	var entries []api.WebDAVEntry
	if err := json.NewDecoder(res.Body).Decode(&entries); err != nil {
		t.Fatalf("decode entries: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want two local favorites (remote hidden)", entries)
	}
	byName := make(map[string]api.WebDAVEntry, len(entries))
	for _, entry := range entries {
		byName[entry.FileName] = entry
	}
	sample, ok := byName["Sample.mp4"]
	if !ok || !sample.HasZh || !sample.HasAss {
		t.Fatalf("Sample.mp4 entry = %+v, want Chinese and styled bilingual subtitles available", sample)
	}
	jaOnly, ok := byName["JAOnly.mkv"]
	if !ok || jaOnly.HasZh || jaOnly.HasAss {
		t.Fatalf("JAOnly.mkv entry = %+v, want no Chinese subtitle", jaOnly)
	}
}
