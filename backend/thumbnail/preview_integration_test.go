//go:build integration

package thumbnail

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Real ffmpeg integration: the unit test pins the arguments, this pins that the
// montage actually yields a 15s / 24fps / 640-wide silent MP4 with no .part
// left behind and no output at all when encoding fails.

func requirePreviewSource(t *testing.T) (ffmpegBin, videoPath string) {
	t.Helper()
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not on PATH; skipping integration test")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "preview-source.mp4")
	// 20 seconds with an audio track, so generation has enough duration for
	// three full 5-second segments and can prove the audio is dropped.
	cmd := exec.Command(bin, "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=20:size=1280x720:rate=30",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=20",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", out)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg preview source: %v: %s", err, output)
	}
	return bin, out
}

func TestGenerateVideoPreviewIntegration(t *testing.T) {
	ffmpegBin, videoPath := requirePreviewSource(t)
	before, err := os.Stat(videoPath)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "pv-1.mp4")

	if err := GenerateVideoPreview(t.Context(), ffmpegBin, videoPath, 20_000, out, time.Minute); err != nil {
		t.Fatalf("generate preview: %v", err)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 12 || !bytes.Equal(data[4:8], []byte("ftyp")) {
		t.Fatalf("output is not an MP4 (first bytes %q)", data[:min(12, len(data))])
	}
	if _, err := os.Stat(out + ".part"); !os.IsNotExist(err) {
		t.Errorf(".part file survived a successful rename: %v", err)
	}

	codec, fps, frames, duration, width, height := probeClip(t, out)
	if codec != "h264" {
		t.Errorf("codec = %q, want h264", codec)
	}
	if fps != 24 {
		t.Errorf("fps = %v, want 24", fps)
	}
	if frames != 360 {
		t.Errorf("frames = %d, want 360 (3 × 120)", frames)
	}
	if duration < 14.9 || duration > 15.1 {
		t.Errorf("duration = %.3f, want 15 seconds", duration)
	}
	if width != 640 || height != 360 {
		t.Errorf("size = %dx%d, want 640x360 (downscaled, aspect kept)", width, height)
	}

	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not on PATH; skipping audio check")
	}
	audio, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "a",
		"-show_entries", "stream=index", "-of", "csv=p=0", out).Output()
	if err != nil {
		t.Fatalf("ffprobe audio: %v", err)
	}
	if strings.TrimSpace(string(audio)) != "" {
		t.Errorf("preview has audio streams: %q", strings.TrimSpace(string(audio)))
	}

	after, err := os.Stat(videoPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("source changed: before %d/%v after %d/%v",
			before.Size(), before.ModTime(), after.Size(), after.ModTime())
	}
}

func TestGenerateVideoPreviewFailureLeavesNothingBehind(t *testing.T) {
	ffmpegBin, _ := requirePreviewSource(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "pv-2.mp4")

	if err := GenerateVideoPreview(t.Context(), ffmpegBin, filepath.Join(dir, "missing.mp4"), 20_000, out, time.Minute); err == nil {
		t.Fatal("generating a preview of a missing source succeeded")
	}
	for _, path := range []string{out, out + ".part"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s survived a failed encode: %v", path, err)
		}
	}
}
