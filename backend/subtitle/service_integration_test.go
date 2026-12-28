//go:build integration

package subtitle

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
	"muse-app/backend/llm"
)

type fakeChat struct{}

func (fakeChat) Available() bool { return true }
func (fakeChat) Model() string   { return "fake-llm" }
func (fakeChat) Chat(_ context.Context, _, user string, _ llm.ChatOptions) (string, error) {
	re := regexp.MustCompile(`^\d+\. (.*)$`)
	var items []LLMItem
	for _, line := range strings.Split(user, "\n") {
		m := re.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		items = append(items, LLMItem{I: len(items) + 1, JA: m[1], ZH: "中文：" + m[1]})
	}
	out, err := json.Marshal(items)
	return string(out), err
}

// TestServiceIntegration runs the real ffmpeg + faster-whisper worker on a
// test clip and a deterministic fake LLM. Set MUSE_SUBTITLE_TEST_VIDEO to a
// short local video file (and ffmpeg/python configured in DefaultConfig).
func TestServiceIntegration(t *testing.T) {
	videoPath := os.Getenv("MUSE_SUBTITLE_TEST_VIDEO")
	if videoPath == "" {
		t.Skip("MUSE_SUBTITLE_TEST_VIDEO not set")
	}
	dataDir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dataDir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE video_subtitles (
		video_id INTEGER PRIMARY KEY, status TEXT NOT NULL DEFAULT 'queued',
		language TEXT NOT NULL DEFAULT 'ja', has_ja INTEGER NOT NULL DEFAULT 0,
		has_zh INTEGER NOT NULL DEFAULT 0, duration_ms INTEGER NOT NULL DEFAULT 0,
		segment_count INTEGER NOT NULL DEFAULT 0, ja_file TEXT NOT NULL DEFAULT '',
		zh_file TEXT NOT NULL DEFAULT '', sidecar_files_json TEXT NOT NULL DEFAULT '[]',
		source_size INTEGER NOT NULL DEFAULT 0, source_mtime INTEGER NOT NULL DEFAULT 0,
		asr_model TEXT NOT NULL DEFAULT '', asr_version TEXT NOT NULL DEFAULT '',
		llm_model TEXT NOT NULL DEFAULT '', prompt_version TEXT NOT NULL DEFAULT '',
		progress REAL NOT NULL DEFAULT 0, step TEXT NOT NULL DEFAULT '',
		message TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
		finished_at INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewStore(db), dataDir, "ffmpeg", nil, slog.Default())
	svc.SetChatClient(fakeChat{})
	info, err := os.Stat(videoPath)
	if err != nil {
		t.Fatal(err)
	}
	src := &VideoSource{ID: 7, Path: videoPath, FileName: filepath.Base(videoPath), Code: "TEST-001", Title: "テスト"}
	svc.SetVideoSource(func(id int64) (*VideoSource, error) { return src, nil })
	if err := svc.Prepare(7, true, info.Size(), info.ModTime().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	res := svc.RunTask(context.Background(), 7, nil)
	if !res.Succeeded() {
		t.Fatalf("RunTask failed: %+v", res)
	}
	rec, err := svc.Get(7)
	if err != nil || rec == nil {
		t.Fatalf("record missing: %v", err)
	}
	t.Logf("record: status=%s lines=%d hasZh=%v message=%s", rec.Status, rec.SegmentCount, rec.HasZh, rec.Message)
	if rec.Status != StatusReady || !rec.HasZh || rec.HasJA || rec.SegmentCount == 0 {
		t.Fatalf("unexpected record: %+v", rec)
	}
	dir := filepath.Dir(videoPath)
	base := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	sidecar, err := os.ReadFile(filepath.Join(dir, base+".srt"))
	if err != nil || !strings.Contains(string(sidecar), "-->") {
		t.Fatalf("Chinese sidecar missing or empty: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, base+".ja.srt")); !os.IsNotExist(err) {
		t.Fatalf("Japanese sidecar must not be generated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, RelativeDir, "7", "ja.srt")); !os.IsNotExist(err) {
		t.Fatalf("data-dir ja.srt must not be generated: %v", err)
	}
	zh, err := os.ReadFile(filepath.Join(dataDir, RelativeDir, "7", "zh.srt"))
	if err != nil || !strings.Contains(string(zh), "-->") {
		t.Fatalf("data-dir zh.srt missing: %v", err)
	}
	vtt, err := svc.VTT(7, "zh")
	if err != nil || !strings.HasPrefix(string(vtt), "WEBVTT") {
		t.Fatalf("VTT failed: %v %q", err, string(vtt))
	}
	// Resume/force delete removes sidecar files.
	svc2 := svc
	if err := svc2.Delete(7); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, base+".srt")); !os.IsNotExist(err) {
		t.Fatalf("sidecar was not removed: %v", err)
	}
	fmt.Println("ok")
}
