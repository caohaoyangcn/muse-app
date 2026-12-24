package thumbnail

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Hover / long-press previews.
//
// A preview is a short, muted montage of three moments from the source video,
// shown while the pointer rests on a desktop card or a finger holds a mobile
// poster. It is a derived file like a thumbnail or a highlight clip: the source
// is only read, never copied, moved, modified or deleted.
//
// The output is deliberately small and cheap: 640px wide at most, 24fps, 15
// seconds (three 5-second segments) at CRF 27 with the medium preset. The
// duration is pinned by frame count rather than by -t: three segments joined by
// concat where one is a frame short shifts every later frame and hurts the
// montage visibly, so each input reads slightly past its 5 seconds and trim
// drops the extra frames.

const (
	// PreviewWidth is the width cap; narrower sources keep their own width
	// instead of being upscaled into a bigger, softer file.
	PreviewWidth = 640
	// PreviewFPS is the preview frame rate.
	PreviewFPS = 24
	// PreviewSegmentFrames is the exact number of frames taken from each
	// segment: 120 frames @ 24fps = 5 seconds.
	PreviewSegmentFrames = 120
	// PreviewSegmentCount is how many moments are joined into one preview.
	PreviewSegmentCount = 3
	// PreviewDurationMs is the nominal duration of a full preview: 3 × 5s.
	PreviewDurationMs = PreviewSegmentFrames * 1000 / PreviewFPS * PreviewSegmentCount

	previewCRF    = "27"
	previewPreset = "medium"
	// previewSegmentPaddingMs keeps an input slightly longer than the segment
	// it must yield; trim=end_frame=120 takes exactly the frames needed, so the
	// padding is dropped and a rounding shortfall cannot leave a segment short.
	previewSegmentPaddingMs = 250
	// previewTimeout is the per-attempt ffmpeg bound. A 4K60 source takes
	// roughly 14–18 seconds for 15 seconds of output, so 45s leaves headroom.
	previewTimeout = 45 * time.Second
)

// ErrPreviewTooShort means the source duration is unknown or below the one
// second minimum; a preview of such a file is not worth generating.
var ErrPreviewTooShort = errors.New("视频时长未知或过短，无法生成预览")

// previewSegmentPercents are the points of the source the three segments start
// at: 15% / 45% / 75%, avoiding the opening and the very end.
var previewSegmentPercents = [PreviewSegmentCount]int64{15, 45, 75}

// PreviewSegmentStarts returns the three start offsets in milliseconds for a
// source of durationMs. A duration below one second is rejected by callers
// before generation; here every offset still lies inside the source.
func PreviewSegmentStarts(durationMs int64) [PreviewSegmentCount]int64 {
	var starts [PreviewSegmentCount]int64
	for i, pct := range previewSegmentPercents {
		starts[i] = durationMs * pct / 100
	}
	return starts
}

// previewSegmentReadMs is how much of the source one input reads: 5 seconds of
// frames plus the padding trim discards, capped by what is left of the source.
func previewSegmentReadMs(durationMs, startMs int64) int64 {
	want := int64(PreviewSegmentFrames)*1000/PreviewFPS + previewSegmentPaddingMs
	remaining := durationMs - startMs
	if remaining < want {
		return remaining
	}
	return want
}

// PreviewArgs is the ffmpeg command line for a montage preview.
//
// outPath is whichever path ffmpeg writes: the generator passes the .part file
// and renames it once ffmpeg succeeds, so an interrupted run never leaves a
// complete-looking preview behind. -f mp4 is explicit because a ".part" suffix
// tells the muxer nothing.
func PreviewArgs(videoPath string, durationMs int64, outPath string) []string {
	starts := PreviewSegmentStarts(durationMs)
	args := []string{"-y", "-hide_banner", "-loglevel", "error"}
	for _, start := range starts {
		args = append(args,
			"-ss", formatSeconds(start),
			"-t", formatSeconds(previewSegmentReadMs(durationMs, start)),
			"-i", videoPath,
		)
	}

	parts := make([]string, 0, PreviewSegmentCount+1)
	labels := make([]string, 0, PreviewSegmentCount)
	for i := range starts {
		parts = append(parts, fmt.Sprintf(
			"[%d:v]fps=%d,scale='min(%d,iw)':-2:flags=lanczos,setsar=1,trim=end_frame=%d,setpts=PTS-STARTPTS[v%d]",
			i, PreviewFPS, PreviewWidth, PreviewSegmentFrames, i,
		))
		labels = append(labels, fmt.Sprintf("[v%d]", i))
	}
	parts = append(parts, strings.Join(labels, "")+
		fmt.Sprintf("concat=n=%d:v=1:a=0[out]", PreviewSegmentCount))

	return append(args,
		"-filter_complex", strings.Join(parts, ";"),
		"-map", "[out]",
		"-an",
		"-c:v", "libx264",
		"-preset", previewPreset,
		"-crf", previewCRF,
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		"-f", "mp4",
		outPath,
	)
}

// GenerateVideoPreview writes a montage preview to outPath, or leaves outPath
// absent on failure. The file is written next to outPath as <outPath>.part and
// atomically renamed when complete, so readers never see a half-written MP4.
func GenerateVideoPreview(ctx context.Context, ffmpegBin, videoPath string, durationMs int64, outPath string, timeout time.Duration) error {
	if durationMs < 1000 {
		return ErrPreviewTooShort
	}
	if ffmpegBin == "" {
		return ErrFFmpegMissing
	}
	if timeout <= 0 {
		timeout = previewTimeout
	}

	partPath := outPath + ".part"
	if err := runHighlight(ctx, ffmpegBin, PreviewArgs(videoPath, durationMs, partPath), partPath, timeout); err != nil {
		return err
	}
	if err := os.Rename(partPath, outPath); err != nil {
		_ = os.Remove(partPath)
		return fmt.Errorf("rename preview: %w", err)
	}
	return nil
}
