package thumbnail

import (
	"strings"
	"testing"
)

// The preview ffmpeg command is the product here: width, frame rate, exact
// segment frame counts, codec settings and the audio drop all live in the
// arguments, and a regression in any of them would only show up as a subtly
// wrong or oversized preview.

func TestPreviewArgsMontageSpec(t *testing.T) {
	args := PreviewArgs("a.mp4", 100_000, "out.mp4.part")

	starts := []string{"15.000", "45.000", "75.000"}
	inputIndexes := make([]int, 0, PreviewSegmentCount)
	for i, arg := range args {
		if arg == "-i" {
			inputIndexes = append(inputIndexes, i)
		}
	}
	if len(inputIndexes) != PreviewSegmentCount {
		t.Fatalf("args = %v, want %d inputs", args, PreviewSegmentCount)
	}
	var (
		seekStarts []string
		reads      []string
	)
	for i, arg := range args {
		switch arg {
		case "-ss":
			seekStarts = append(seekStarts, args[i+1])
		case "-t":
			reads = append(reads, args[i+1])
		}
	}
	if len(seekStarts) != PreviewSegmentCount || len(reads) != PreviewSegmentCount {
		t.Fatalf("args = %v, want one -ss and -t per segment", args)
	}
	for i := range inputIndexes {
		// Each segment's -ss/-t must precede its own -i (fast seek).
		ss := indexOf(args[:inputIndexes[i]], "-ss")
		duration := indexOf(args[:inputIndexes[i]], "-t")
		if ss < 0 || duration < 0 {
			t.Fatalf("segment %d: args = %v, want -ss and -t before -i", i, args)
		}
		if seekStarts[i] != starts[i] {
			t.Errorf("segment %d start = %q, want %q", i, seekStarts[i], starts[i])
		}
		if reads[i] != "5.250" {
			t.Errorf("segment %d read = %q, want 5.250s (5s + 0.25s trim padding)", i, reads[i])
		}
	}

	filter := args[indexOf(args, "-filter_complex")+1]
	for i := 0; i < PreviewSegmentCount; i++ {
		segment := "[v" + string(rune('0'+i)) + "]"
		for _, want := range []string{
			"fps=24",
			"scale='min(640,iw)':-2:flags=lanczos",
			"setsar=1",
			"trim=end_frame=120",
			"setpts=PTS-STARTPTS",
		} {
			if !strings.Contains(filter, want) {
				t.Errorf("filter = %q missing %q", filter, want)
			}
		}
		if !strings.Contains(filter, segment) {
			t.Errorf("filter = %q missing label %q", filter, segment)
		}
	}
	if !strings.Contains(filter, "concat=n=3:v=1:a=0[out]") {
		t.Errorf("filter = %q missing the 3-segment concat", filter)
	}

	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-map [out]",
		"-an",
		"-c:v libx264",
		"-preset medium",
		"-crf 27",
		"-pix_fmt yuv420p",
		"-movflags +faststart",
		"-f mp4",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args = %v missing %q", args, want)
		}
	}
	if got := args[len(args)-1]; got != "out.mp4.part" {
		t.Errorf("output = %q, want the caller's part path", got)
	}
}

func TestPreviewArgsShortSourceCapsEachSegment(t *testing.T) {
	// 4 seconds: starts at 0.6 / 1.8 / 3.0, and no segment reads past the end.
	args := PreviewArgs("a.mp4", 4_000, "out.mp4.part")
	var durations []string
	for i, arg := range args {
		if arg == "-t" {
			durations = append(durations, args[i+1])
		}
	}
	want := []string{"3.400", "2.200", "1.000"}
	if len(durations) != len(want) {
		t.Fatalf("durations = %v, want %v", durations, want)
	}
	for i := range want {
		if durations[i] != want[i] {
			t.Errorf("duration[%d] = %q, want %q", i, durations[i], want[i])
		}
	}
	// trim still pins the frame count; the source simply has fewer to give.
	if filter := args[indexOf(args, "-filter_complex")+1]; !strings.Contains(filter, "trim=end_frame=120") {
		t.Errorf("filter = %q, want the frame pin even for a short source", filter)
	}
}

func TestGenerateVideoPreviewRejectsShortOrMissingFFmpeg(t *testing.T) {
	if err := GenerateVideoPreview(t.Context(), "ffmpeg", "a.mp4", 500, "out.mp4", 0); err != ErrPreviewTooShort {
		t.Errorf("short source err = %v, want ErrPreviewTooShort", err)
	}
	if err := GenerateVideoPreview(t.Context(), "", "a.mp4", 10_000, "out.mp4", 0); err != ErrFFmpegMissing {
		t.Errorf("missing ffmpeg err = %v, want ErrFFmpegMissing", err)
	}
}
