package subtitle

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
)

// Silence-aware ASR chunking. A fixed 20-minute grid cuts the audio wherever
// the clock lands, which can slice a sentence in half and lose words at both
// chunk edges. The wav is scanned for low-energy pauses once, and every chunk
// boundary is moved into a nearby pause (or at least the quietest valley).
// Each chunk's PCM is hashed so its ASR cache entry is tied to the exact audio
// and configuration that produced it.

const (
	// energyWindowSeconds is the RMS window of the energy scan.
	energyWindowSeconds = 0.1

	// minPauseSeconds: a quiet run shorter than this is a breath or a stop
	// consonant, not a place to cut.
	minPauseSeconds = 0.6
	// minChunkSeconds keeps any planned chunk away from degenerate lengths.
	minChunkSeconds = 60.0
	// chunkCutSlackSeconds is how far a boundary may drift from the equal
	// split to land inside a pause or valley. A boundary can drift this far
	// from both of its neighbours, so a span is at most chunkSeconds plus
	// twice this slack.
	chunkCutSlackSeconds = 120.0

	// quietFloorRMS is added to the noise floor so digital silence (floor ≈ 0)
	// still yields a usable quiet level.
	quietFloorRMS = 25.0
	// quietToLoudRatio caps the quiet level relative to the loud part of the
	// track: a pause is always well below speech, whatever the noise floor.
	quietToLoudRatio = 0.15
)

// pauseSpan is one run of quiet windows long enough to cut inside.
type pauseSpan struct {
	start, end float64 // seconds
}

// chunkSpan is one audio range handed to a worker process.
type chunkSpan struct {
	start, end float64 // seconds
}

// wavTrack is the extracted mono s16le PCM track, opened once and shared by
// the energy scan, the per-chunk hashing and the chunk cutting. ffmpeg does
// not always write the canonical 44-byte header (it may add a LIST/INFO chunk
// before the samples), so the data chunk is located by walking the RIFF
// chunks instead of assuming an offset.
type wavTrack struct {
	f                     *os.File
	sampleRate            int
	channels              int
	bitsPerSample         int
	dataOffset, dataBytes int64
}

func (t *wavTrack) blockAlign() int64 {
	return int64(t.channels * t.bitsPerSample / 8)
}

func (t *wavTrack) bytesPerSecond() float64 {
	return float64(t.sampleRate) * float64(t.blockAlign())
}

// duration is the length of the samples in seconds.
func (t *wavTrack) duration() float64 {
	return float64(t.dataBytes) / t.bytesPerSecond()
}

func (t *wavTrack) close() { _ = t.f.Close() }

// byteRange converts [start, end) seconds to sample-aligned byte offsets into
// the file, clamped to the samples that exist.
func (t *wavTrack) byteRange(start, end float64) (offset, length int64) {
	total := t.dataBytes / t.blockAlign()
	first := int64(math.Round(start * float64(t.sampleRate)))
	last := int64(math.Round(end * float64(t.sampleRate)))
	if first < 0 {
		first = 0
	}
	if last > total {
		last = total
	}
	if last < first {
		last = first
	}
	return t.dataOffset + first*t.blockAlign(), (last - first) * t.blockAlign()
}

// openWavTrack validates the extracted track and locates its PCM data.
func openWavTrack(path string) (*wavTrack, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || info.Size() < 12 {
		_ = f.Close()
		return nil, fmt.Errorf("音轨文件头不完整")
	}
	head := make([]byte, 12)
	if _, err := io.ReadFull(f, head); err != nil || string(head[0:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		_ = f.Close()
		return nil, fmt.Errorf("音轨不是 WAV 格式")
	}
	track := &wavTrack{f: f}
	header := make([]byte, 8)
	for pos := int64(12); pos+8 <= info.Size(); {
		if _, err := f.ReadAt(header, pos); err != nil {
			break
		}
		id := string(header[0:4])
		size := int64(binary.LittleEndian.Uint32(header[4:8]))
		body := pos + 8
		switch id {
		case "fmt ":
			fmtChunk := make([]byte, 16)
			if size < 16 {
				_ = f.Close()
				return nil, fmt.Errorf("音轨格式块无效")
			}
			if _, err := f.ReadAt(fmtChunk, body); err != nil {
				_ = f.Close()
				return nil, fmt.Errorf("音轨格式块无效")
			}
			format := binary.LittleEndian.Uint16(fmtChunk[0:2])
			if format != 1 { // PCM
				_ = f.Close()
				return nil, fmt.Errorf("音轨不是未压缩的 PCM 格式")
			}
			track.channels = int(binary.LittleEndian.Uint16(fmtChunk[2:4]))
			track.sampleRate = int(binary.LittleEndian.Uint32(fmtChunk[4:8]))
			track.bitsPerSample = int(binary.LittleEndian.Uint16(fmtChunk[14:16]))
		case "data":
			if track.sampleRate == 0 || track.blockAlign() == 0 {
				_ = f.Close()
				return nil, fmt.Errorf("音轨格式块缺失")
			}
			track.dataOffset = body
			track.dataBytes = size
			if track.dataBytes <= 0 || track.dataBytes > info.Size()-body {
				track.dataBytes = info.Size() - body
			}
			return track, nil
		}
		pos = body + size + size&1 // chunks are padded to an even offset
	}
	_ = f.Close()
	return nil, fmt.Errorf("音轨没有音频数据块")
}

// levels returns the RMS level of every full 100 ms window, in order. A
// trailing partial window is ignored.
func (t *wavTrack) levels() ([]float64, error) {
	windowBytes := int64(t.bytesPerSecond()*energyWindowSeconds) / t.blockAlign() * t.blockAlign()
	buf := make([]byte, windowBytes*512)
	var levels []float64
	for offset := t.dataOffset; offset < t.dataOffset+t.dataBytes; {
		n, err := t.f.ReadAt(buf, offset)
		full := n / int(windowBytes) * int(windowBytes)
		for off := 0; off < full; off += int(windowBytes) {
			levels = append(levels, windowRMS(buf[off:off+int(windowBytes)]))
		}
		offset += int64(full)
		if err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				break
			}
			return nil, err
		}
	}
	return levels, nil
}

func windowRMS(b []byte) float64 {
	var sum float64
	n := 0
	for i := 0; i+1 < len(b); i += 2 {
		v := float64(int16(binary.LittleEndian.Uint16(b[i:])))
		sum += v * v
		n++
	}
	if n == 0 {
		return 0
	}
	return math.Sqrt(sum / float64(n))
}

// detectPauses returns the quiet runs of at least minPauseSeconds. "Quiet" is
// relative to the track itself: lossy codecs never decode silence to zero, so
// the noise floor is taken from the quietest tenth of the track and a window
// is quiet under roughly twice that floor. The level is capped well below the
// loud part of the track so soft speech is never taken for a pause.
func detectPauses(levels []float64) []pauseSpan {
	if len(levels) == 0 {
		return nil
	}
	sorted := append([]float64(nil), levels...)
	sort.Float64s(sorted)
	at := func(q float64) float64 { return sorted[int(float64(len(sorted)-1)*q)] }
	threshold := math.Min(at(0.1)*2+quietFloorRMS, at(0.9)*quietToLoudRatio)
	minWindows := int(math.Ceil(minPauseSeconds / energyWindowSeconds))
	var pauses []pauseSpan
	runStart := -1
	closing := func(end int) {
		if end-runStart >= minWindows {
			pauses = append(pauses, pauseSpan{start: float64(runStart) * energyWindowSeconds, end: float64(end) * energyWindowSeconds})
		}
		runStart = -1
	}
	for i, level := range levels {
		quiet := level <= threshold
		if quiet && runStart < 0 {
			runStart = i
		}
		if !quiet && runStart >= 0 {
			closing(i)
		}
	}
	if runStart >= 0 {
		closing(len(levels))
	}
	return pauses
}

// planChunks splits [0, duration) into ceil(duration / chunkSeconds) spans of
// near-equal length. That equal split already keeps the tail from becoming a
// few-second fragment; each interior boundary is then moved, within
// chunkCutSlackSeconds of its ideal point, into the closest pause, or failing
// that the quietest valley. No span exceeds chunkSeconds + 2*chunkCutSlackSeconds.
func planChunks(duration float64, pauses []pauseSpan, levels []float64) []chunkSpan {
	count := int(math.Ceil(duration / chunkSeconds))
	if count < 1 {
		count = 1
	}
	if count == 1 {
		return []chunkSpan{{start: 0, end: duration}}
	}
	target := duration / float64(count)
	spans := make([]chunkSpan, 0, count)
	prev := 0.0
	for i := 1; i < count; i++ {
		ideal := target * float64(i)
		lo := math.Max(prev+minChunkSeconds, ideal-chunkCutSlackSeconds)
		hi := math.Min(ideal+chunkCutSlackSeconds, duration-minChunkSeconds)
		cut := chooseChunkCut(lo, hi, ideal, pauses, levels)
		spans = append(spans, chunkSpan{start: prev, end: cut})
		prev = cut
	}
	return append(spans, chunkSpan{start: prev, end: duration})
}

// chooseChunkCut picks the boundary inside [lo, hi]: the pause midpoint closest
// to ideal, else the centre of the quietest window (ties go to the one closest
// to ideal), else ideal clamped into the range.
func chooseChunkCut(lo, hi, ideal float64, pauses []pauseSpan, levels []float64) float64 {
	clamp := func(v float64) float64 { return math.Min(hi, math.Max(lo, v)) }
	best, bestDist := math.NaN(), math.Inf(1)
	for _, p := range pauses {
		mid := (p.start + p.end) / 2
		if mid < lo || mid > hi {
			continue
		}
		if d := math.Abs(mid - ideal); d < bestDist {
			best, bestDist = mid, d
		}
	}
	if !math.IsNaN(best) {
		return best
	}
	first := int(math.Ceil(lo / energyWindowSeconds))
	last := int(math.Floor(hi / energyWindowSeconds))
	if first < 0 {
		first = 0
	}
	if last > len(levels)-1 {
		last = len(levels) - 1
	}
	valley, valleyLevel, valleyDist := math.NaN(), math.Inf(1), math.Inf(1)
	for i := first; i <= last; i++ {
		level := levels[i]
		dist := math.Abs((float64(i)+0.5)*energyWindowSeconds - ideal)
		if level < valleyLevel || (level == valleyLevel && dist < valleyDist) {
			valley, valleyLevel, valleyDist = (float64(i)+0.5)*energyWindowSeconds, level, dist
		}
	}
	if !math.IsNaN(valley) {
		return valley
	}
	return clamp(ideal)
}

// hash returns the SHA-256 of the PCM samples in [start, end) seconds.
func (t *wavTrack) hash(start, end float64) (string, error) {
	offset, length := t.byteRange(start, end)
	h := sha256.New()
	if err := t.copy(h, offset, length); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// cut writes [start, end) seconds as a standalone WAV file with a canonical
// 44-byte header.
func (t *wavTrack) cut(dst string, start, end float64) error {
	offset, length := t.byteRange(start, end)
	header := make([]byte, 44)
	copy(header, "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(36+length))
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], uint16(t.channels))
	binary.LittleEndian.PutUint32(header[24:28], uint32(t.sampleRate))
	binary.LittleEndian.PutUint32(header[28:32], uint32(t.bytesPerSecond()))
	binary.LittleEndian.PutUint16(header[32:34], uint16(t.blockAlign()))
	binary.LittleEndian.PutUint16(header[34:36], uint16(t.bitsPerSample))
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(length))

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	abort := func(err error) error {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := out.Write(header); err != nil {
		return abort(err)
	}
	if err := t.copy(out, offset, length); err != nil {
		return abort(err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// copy streams length bytes from offset of the file into dst.
func (t *wavTrack) copy(dst io.Writer, offset, length int64) error {
	buf := make([]byte, 512*1024)
	for length > 0 {
		chunk := min(int64(len(buf)), length)
		n, err := t.f.ReadAt(buf[:chunk], offset)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return werr
			}
			offset += int64(n)
			length -= int64(n)
		}
		if err != nil {
			if err == io.EOF && length == 0 {
				return nil
			}
			return err
		}
	}
	return nil
}

// ---- ASR cache signature ----

type asrSignatureInput struct {
	Version  string `json:"version"`
	Model    string `json:"model"`
	Language string `json:"language"`
	Device   string `json:"device"`
	Compute  string `json:"compute"`
	PCM      string `json:"pcm"`
}

// asrCacheSignature identifies everything a cached chunk depends on: the
// worker request shape, the model files, the recognition settings and the
// exact audio of this chunk.
func asrCacheSignature(cfg Config, model, pcmHash string) string {
	payload, _ := json.Marshal(asrSignatureInput{
		Version:  ASRVersion,
		Model:    model,
		Language: cfg.Language,
		Device:   cfg.Device,
		Compute:  cfg.ComputeType,
		PCM:      pcmHash,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// modelFingerprint identifies the model files in use without hashing the
// 1.5 GB weights: directory, model.bin size and mtime, plus a hash of its
// first 64 KB.
func modelFingerprint(modelDir string) string {
	abs, err := filepath.Abs(modelDir)
	if err != nil {
		abs = modelDir
	}
	desc := abs
	binPath := filepath.Join(abs, "model.bin")
	if info, err := os.Stat(binPath); err == nil {
		desc += fmt.Sprintf("|%d|%d", info.Size(), info.ModTime().UnixNano())
		if f, err := os.Open(binPath); err == nil {
			head := make([]byte, 64*1024)
			n, _ := io.ReadFull(f, head)
			_ = f.Close()
			desc += "|" + hex.EncodeToString(fileHash(head[:n]))
		}
	}
	return hex.EncodeToString(fileHash([]byte(desc)))
}

func fileHash(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}
