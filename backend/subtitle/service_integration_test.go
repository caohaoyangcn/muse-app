//go:build integration

package subtitle

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
	"muse-app/backend/llm"
)

type integrationChat struct{}

func (integrationChat) Available() bool { return true }
func (integrationChat) Model() string   { return "fake-llm" }
func (integrationChat) Chat(_ context.Context, _, user string, _ llm.ChatOptions) (string, error) {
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

// TestChunkingIntegration runs the chunking path on a track extracted by the
// real ffmpeg. ffmpeg writes a LIST/INFO chunk ahead of the samples, which a
// hand-built WAV never reproduces; the split must still find the data, land a
// boundary inside a detected pause and write chunks ffmpeg can decode.
func TestChunkingIntegration(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	dir := t.TempDir()
	svc := NewService(nil, dir, "ffmpeg", nil, slog.Default())
	video := filepath.Join(dir, "source.wav")
	run := exec.Command("ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", `aevalsrc=if(between(t\,5\,7)\,0\,0.3)*sin(2*PI*440*t):d=10:s=16000`,
		video)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("generate source: %v: %s", err, out)
	}
	wav := filepath.Join(dir, "audio.wav")
	if err := svc.extractAudio(context.Background(), video, wav); err != nil {
		t.Fatal(err)
	}

	track, err := openWavTrack(wav)
	if err != nil {
		t.Fatal(err)
	}
	defer track.close()
	if track.sampleRate != 16000 || track.channels != 1 || track.bitsPerSample != 16 {
		t.Fatalf("unexpected track format: %+v", track)
	}
	levels, err := track.levels()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(levels); n < 99 || n > 100 {
		t.Fatalf("got %d energy windows for a 10 s track", n)
	}
	pauses := detectPauses(levels)
	if len(pauses) != 1 || pauses[0].start < 4.9 || pauses[0].start > 5.3 || pauses[0].end < 6.7 || pauses[0].end > 7.3 {
		t.Fatalf("the 5–7 s silence should be the one pause, got %+v", pauses)
	}
	if math.Abs(track.duration()-10) > 0.1 {
		t.Fatalf("duration is %v, want 10", track.duration())
	}

	// Cut at the pause the way a multi-chunk plan would and decode the result
	// with ffmpeg to prove the chunk is a well-formed file.
	dst := filepath.Join(dir, "chunk.wav")
	mid := (pauses[0].start + pauses[0].end) / 2
	if err := track.cut(dst, mid, track.duration()); err != nil {
		t.Fatal(err)
	}
	probe := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,sample_rate,channels:format=duration",
		"-of", "csv=p=0", dst)
	out, err := probe.CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe cannot read the cut chunk: %v: %s", err, out)
	}
	// ffprobe prints the stream fields and the format fields on separate lines.
	fields := strings.FieldsFunc(string(out), func(r rune) bool {
		return r == ',' || r == '\r' || r == '\n'
	})
	if len(fields) != 4 || fields[0] != "pcm_s16le" || fields[1] != "16000" || fields[2] != "1" {
		t.Fatalf("unexpected chunk format: %q", out)
	}
	if got, err := strconv.ParseFloat(fields[3], 64); err != nil || math.Abs(got-(10-mid)) > 0.05 {
		t.Fatalf("chunk duration %q, want about %v", fields[3], 10-mid)
	}
	if full, _ := track.hash(0, track.duration()); full == "" {
		t.Fatal("hashing the track failed")
	}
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
	svc.SetChatClient(integrationChat{})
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
	assSidecar, err := os.ReadFile(filepath.Join(dir, base+".ass"))
	if err != nil || !strings.Contains(string(assSidecar), "[V4+ Styles]") || !strings.Contains(string(assSidecar), `\rJA`) {
		t.Fatalf("bilingual ASS sidecar missing or empty: %v", err)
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
		t.Fatalf("srt sidecar was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, base+".ass")); !os.IsNotExist(err) {
		t.Fatalf("ass sidecar was not removed: %v", err)
	}
	fmt.Println("ok")
}
