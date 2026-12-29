package subtitle

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// writeTestWav writes a mono 16 kHz s16le track whose sample value comes from
// level at each second.
func writeTestWav(t *testing.T, path string, seconds int, level func(sec int) int16) {
	t.Helper()
	var pcm bytes.Buffer
	for sec := 0; sec < seconds; sec++ {
		for i := 0; i < 16000; i++ {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], uint16(level(sec)))
			pcm.Write(b[:])
		}
	}
	data := pcm.Bytes()
	header := make([]byte, 44)
	copy(header, "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(36+len(data)))
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], 1)
	binary.LittleEndian.PutUint32(header[24:28], 16000)
	binary.LittleEndian.PutUint32(header[28:32], 32000)
	binary.LittleEndian.PutUint16(header[32:34], 2)
	binary.LittleEndian.PutUint16(header[34:36], 16)
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(len(data)))
	if err := os.WriteFile(path, append(header, data...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanWavEnergyFindsQuietRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audio.wav")
	loud, silent := int16(8000), int16(3)
	writeTestWav(t, path, 4, func(sec int) int16 {
		if sec == 1 {
			return silent
		}
		return loud
	})
	track, err := openWavTrack(path)
	if err != nil {
		t.Fatal(err)
	}
	defer track.close()
	levels, err := track.levels()
	if err != nil {
		t.Fatal(err)
	}
	if len(levels) != 40 {
		t.Fatalf("got %d windows, want 40", len(levels))
	}
	pauses := detectPauses(levels)
	if len(pauses) != 1 || math.Abs(pauses[0].start-1.0) > 0.11 || math.Abs(pauses[0].end-2.0) > 0.11 {
		t.Fatalf("the silent second should be the only pause, got %+v", pauses)
	}
}

func TestDetectPausesIgnoresShortGaps(t *testing.T) {
	// 3 s of speech, 0.5 s of quiet, 3 s of speech, 1 s of quiet.
	levels := make([]float64, 75)
	for i := range levels {
		levels[i] = 5000
	}
	for i := 30; i < 35; i++ {
		levels[i] = 0
	}
	for i := 65; i < 75; i++ {
		levels[i] = 0
	}
	pauses := detectPauses(levels)
	if len(pauses) != 1 || math.Abs(pauses[0].start-6.5) > 1e-9 {
		t.Fatalf("only the 1 s gap is a pause, got %+v", pauses)
	}
}

func TestPlanChunksCutsInsidePause(t *testing.T) {
	pauses := []pauseSpan{{start: 1170, end: 1190}, {start: 2300, end: 2330}}
	spans := planChunks(2400, pauses, nil)
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2: %+v", len(spans), spans)
	}
	if cut := spans[0].end; cut < 1170 || cut > 1190 {
		t.Fatalf("boundary %v should sit inside the pause 1170–1190", cut)
	}
	// The pause after the ideal point of the last chunk is outside its slack
	// and must not pull the tail below a usable length.
	if spans[1].end != 2400 || spans[1].start != spans[0].end {
		t.Fatalf("spans must cover the track without gaps: %+v", spans)
	}
}

func TestPlanChunksFallsBackToQuietestValley(t *testing.T) {
	levels := make([]float64, 24000)
	for i := range levels {
		levels[i] = 5000
	}
	for i := 10900; i < 11000; i++ {
		levels[i] = 1200 // not quiet enough to be a pause, but the quietest dip
	}
	spans := planChunks(2400, nil, levels)
	if cut := spans[0].end; cut < 1090 || cut > 1100 {
		t.Fatalf("boundary %v should sit in the quietest valley 1090–1100", cut)
	}
}

func TestPlanChunksKeepsTailAWholeChunk(t *testing.T) {
	// 2430 s on a rigid 1200 s grid leaves a 30 s tail fragment.
	spans := planChunks(2430, nil, nil)
	if len(spans) != 3 {
		t.Fatalf("got %d spans, want 3: %+v", len(spans), spans)
	}
	if spans[0].start != 0 || spans[2].end != 2430 {
		t.Fatalf("spans must cover the whole track: %+v", spans)
	}
	for i, span := range spans {
		if i > 0 && span.start != spans[i-1].end {
			t.Fatalf("spans must not gap or overlap: %+v", spans)
		}
		if length := span.end - span.start; length < minChunkSeconds || length > chunkSeconds+chunkCutSlackSeconds {
			t.Fatalf("span %d has length %v: %+v", i, length, spans)
		}
	}
}

func TestPlanChunksKeepsShortTracksWhole(t *testing.T) {
	spans := planChunks(900, []pauseSpan{{start: 400, end: 420}}, nil)
	if len(spans) != 1 || spans[0].start != 0 || spans[0].end != 900 {
		t.Fatalf("a track shorter than one chunk must not be split: %+v", spans)
	}
}

func TestCutWavChunkWritesAStandaloneFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "audio.wav")
	writeTestWav(t, src, 3, func(sec int) int16 { return int16(1000 * (sec + 1)) })
	dst := filepath.Join(dir, "chunk.wav")
	track, err := openWavTrack(src)
	if err != nil {
		t.Fatal(err)
	}
	defer track.close()
	if err := track.cut(dst, 1, 2); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 44+32000 {
		t.Fatalf("chunk is %d bytes, want 44 + 32000", len(out))
	}
	if got := binary.LittleEndian.Uint32(out[40:44]); got != 32000 {
		t.Fatalf("data size header says %d, want 32000", got)
	}
	if got := binary.LittleEndian.Uint32(out[4:8]); got != 36+32000 {
		t.Fatalf("RIFF size header says %d, want %d", got, 36+32000)
	}
	if sample := int16(binary.LittleEndian.Uint16(out[44:46])); sample != 2000 {
		t.Fatalf("chunk starts with sample %d, want the second of audio (2000)", sample)
	}
	// The worker decodes it as real audio, so the frame count must be exact.
	if duration := wavDurationSeconds(dst); math.Abs(duration-1) > 1e-9 {
		t.Fatalf("chunk duration is %v s, want 1", duration)
	}
}

func TestHashWavRangeFollowsTheSamples(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audio.wav")
	writeTestWav(t, path, 3, func(sec int) int16 { return int16(500 * (sec + 1)) })
	track, err := openWavTrack(path)
	if err != nil {
		t.Fatal(err)
	}
	defer track.close()
	want, err := track.hash(1, 2)
	if err != nil || want == "" {
		t.Fatalf("hash failed: %v", err)
	}
	if again, _ := track.hash(1, 2); again != want {
		t.Fatal("hash must be stable for unchanged audio")
	}
	other, _ := track.hash(0, 1)
	if other == want {
		t.Fatal("two different parts of the track must not share a hash")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// A sample outside the range leaves the hash alone; one inside changes it.
	// The range [1 s, 2 s) starts at byte 32000 of the PCM data.
	data[44+8] ^= 0xFF
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := track.hash(1, 2); got != want {
		t.Fatal("changing audio outside the range must not change its hash")
	}
	data[44+32000+8] ^= 0xFF
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := track.hash(1, 2); got == want {
		t.Fatal("changing audio inside the range must change its hash")
	}
}

func TestDetectPausesAdaptsToTheNoiseFloor(t *testing.T) {
	// Lossy codecs decode silence to a noise floor rather than zero: here the
	// gaps sit at about 7% of the speech level.
	levels := make([]float64, 300)
	for i := range levels {
		levels[i] = 7000
	}
	for i := 100; i < 160; i++ {
		levels[i] = 464
	}
	pauses := detectPauses(levels)
	if len(pauses) != 1 || math.Abs(pauses[0].start-10) > 1e-9 || math.Abs(pauses[0].end-16) > 1e-9 {
		t.Fatalf("the noisy-silence gap 10–16 s should be a pause, got %+v", pauses)
	}
}

func TestDetectPausesNeverTakesSoftSpeechForSilence(t *testing.T) {
	// A track that is quiet throughout has no real pauses to find: speech at
	// 3000 and its softer syllables at 800 must not become cut points.
	levels := make([]float64, 200)
	for i := range levels {
		levels[i] = 800
	}
	for i := 0; i < 100; i++ {
		levels[i] = 3000
	}
	if pauses := detectPauses(levels); len(pauses) != 0 {
		t.Fatalf("soft speech must not be treated as a pause: %+v", pauses)
	}
}

func TestWavTrackLocatesDataAfterMetadataChunks(t *testing.T) {
	// ffmpeg writes a LIST/INFO chunk between fmt and data, as on a real
	// extracted track.
	dir := t.TempDir()
	src := filepath.Join(dir, "audio.wav")
	writeTestWav(t, src, 2, func(sec int) int16 { return int16(1000 * (sec + 1)) })
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	list := make([]byte, 26)
	copy(list, "LIST")
	binary.LittleEndian.PutUint32(list[4:8], 18)
	copy(list[8:], "INFOISFTlavf.")
	withList := append([]byte(nil), raw[:36]...)
	withList = append(withList, list...)
	withList = append(withList, raw[36:]...)
	binary.LittleEndian.PutUint32(withList[4:8], uint32(len(withList)-8))
	if err := os.WriteFile(src, withList, 0o644); err != nil {
		t.Fatal(err)
	}

	track, err := openWavTrack(src)
	if err != nil {
		t.Fatal(err)
	}
	defer track.close()
	if math.Abs(track.duration()-2) > 1e-9 {
		t.Fatalf("duration is %v, want 2", track.duration())
	}
	levels, err := track.levels()
	if err != nil || len(levels) != 20 {
		t.Fatalf("got %d windows (%v), want 20", len(levels), err)
	}
	dst := filepath.Join(dir, "chunk.wav")
	if err := track.cut(dst, 1, 2); err != nil {
		t.Fatal(err)
	}
	cut, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(cut[36:40]) != "data" || len(cut) != 44+32000 {
		t.Fatalf("cut file must be a canonical PCM wav, got %d bytes, chunk id %q", len(cut), cut[36:40])
	}
	if sample := int16(binary.LittleEndian.Uint16(cut[44:46])); sample != 2000 {
		t.Fatalf("cut starts with sample %d, want the second of audio (2000)", sample)
	}
}
