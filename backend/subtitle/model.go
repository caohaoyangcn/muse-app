// Package subtitle turns a favorite's audio track into bilingual subtitles:
// Simplified Chinese is the primary line and the polished Japanese text sits
// below it as a smaller secondary line in the styled ASS output. A plain
// Chinese SRT/VTT is written alongside as a fallback for players without ASS
// support.
//
// The heavy speech recognition runs in the existing faster-whisper virtual
// environment as a subprocess (worker/asr_worker.py). LLM proofreading and
// translation reuse the app's OpenAI-compatible provider through
// backend/llm. Timestamps are owned by this package: the model only ever
// edits text, so a bad reply can never shift a cue.
package subtitle

import (
	"context"
	"strings"
	"time"

	"muse-app/backend/llm"
)

// RelativeDir is the folder under the Muse data directory that owns generated
// subtitles, their raw ASR cache and reusable LLM batch results.
const RelativeDir = "subtitles"

// Status values of the per-video subtitle record.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusReady     = "ready"
	StatusPartial   = "partial"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// ASRVersion identifies the speech-recognition request shape. Changing worker
// flags or hallucination handling must bump it so cached chunks from the old
// configuration are not reused. v3 adds silence-aligned chunk boundaries and
// the per-chunk cache signature.
const ASRVersion = "asr-v3"

// PromptVersion is persisted with every generated subtitle so a future prompt
// change can identify (and re-run) old results without touching the ASR cache.
const PromptVersion = "subtitle-v4"

// Run outcomes reported back to the task executor.
const (
	OutcomeSucceeded = "succeeded"
	OutcomePartial   = "partial"
	OutcomeFailed    = "failed"
	OutcomeCancelled = "cancelled"
)

// Config is the runtime configuration of the subtitle pipeline. Models are
// downloaded on demand into the Muse data directory; ModelDir is only an
// optional user override pointing at an existing local CTranslate2 model.
type Config struct {
	// PythonPath is the interpreter with faster-whisper installed. Empty asks
	// the service to look for python on PATH.
	PythonPath string `json:"pythonPath"`
	// ModelID selects one catalog model under subtitles/models/<id>/.
	ModelID string `json:"modelId"`
	// ModelDir is an optional custom CTranslate2 model directory. When set it
	// overrides ModelID so an offline copy of a model can be used.
	ModelDir    string `json:"modelDir"`
	Device      string `json:"device"`
	ComputeType string `json:"computeType"`
	Language    string `json:"language"`
	// TranslateZh runs the LLM translation stage. Subtitles are only emitted
	// in Simplified Chinese, so turning this off produces no subtitle files.
	TranslateZh bool `json:"translateZh"`
	// WriteSidecar copies generated subtitles next to the source video so
	// external players pick them up automatically.
	WriteSidecar bool `json:"writeSidecar"`
	// Style selects the embedded ASS look of the bilingual subtitle (see
	// Style* constants). It never changes cue text or timestamps.
	Style string `json:"style"`
	// DownloadSource chooses where lazy model downloads come from.
	DownloadSource string `json:"downloadSource"`
	// Concurrency is how many subtitle tasks may run at once, matching the cap
	// on resident speech-recognition workers. It is user-configurable because
	// the safe value depends on the GPU's available VRAM and the model size.
	Concurrency int `json:"concurrency"`
}

const (
	// DefaultConcurrency keeps three turbo workers loaded: fast enough to keep
	// the GPU busy while leaving VRAM headroom on an 8 GB card. Five workers
	// were observed to hit allocation failures on the same hardware.
	DefaultConcurrency = 3
	MinConcurrency     = 1
	MaxConcurrency     = 8
)

// DefaultConfig returns the fresh-install defaults: the recommended
// large-v3-turbo model downloaded on demand, automatic GPU/CPU selection,
// Japanese ASR, LLM proofreading/translation into Simplified Chinese and the
// Chinese sidecar next to the video.
func DefaultConfig() Config {
	return Config{
		PythonPath:     "",
		ModelID:        DefaultModelID,
		ModelDir:       "",
		Device:         "auto",
		ComputeType:    "auto",
		Language:       "ja",
		TranslateZh:    true,
		WriteSidecar:   true,
		Style:          DefaultStyle,
		DownloadSource: SourceAuto,
		Concurrency:    DefaultConcurrency,
	}
}

// Normalize fills empty or unknown fields with defaults and trims whitespace.
func (c Config) Normalize() Config {
	d := DefaultConfig()
	c.PythonPath = strings.TrimSpace(c.PythonPath)
	c.ModelID = strings.TrimSpace(c.ModelID)
	c.ModelDir = strings.TrimSpace(c.ModelDir)
	c.Device = strings.ToLower(strings.TrimSpace(c.Device))
	c.ComputeType = strings.ToLower(strings.TrimSpace(c.ComputeType))
	c.Language = strings.TrimSpace(c.Language)
	c.Style = strings.ToLower(strings.TrimSpace(c.Style))
	c.DownloadSource = strings.ToLower(strings.TrimSpace(c.DownloadSource))

	if c.ModelID == "" {
		c.ModelID = d.ModelID
	}
	if c.Device == "" {
		c.Device = d.Device
	}
	if c.ComputeType == "" {
		c.ComputeType = d.ComputeType
	}
	if c.Language == "" {
		c.Language = d.Language
	}
	if c.Style == "" {
		c.Style = d.Style
	}
	if c.DownloadSource == "" {
		c.DownloadSource = d.DownloadSource
	}
	if c.Concurrency == 0 {
		c.Concurrency = d.Concurrency
	}
	return c
}

// Record is the durable per-video subtitle state. Generated files live under
// the Muse data directory; SidecarFiles lists the extra copies written next to
// the video so deleting the subtitle can remove exactly the files it created.
type Record struct {
	VideoID int64  `json:"videoId"`
	Status  string `json:"status"`
	// Language is the ASR source language ("ja").
	Language string `json:"language"`
	// HasJA and JARelativePath remain for older database/JSON compatibility.
	// Muse only emits Simplified Chinese subtitles; new runs write false/empty
	// and startup cleanup clears values left by older versions.
	HasJA bool `json:"hasJa"`
	HasZh bool `json:"hasZh"`
	// HasASS reports whether the styled bilingual zh.ass exists on disk. It is
	// computed on read and never persisted, so historical records generated
	// before ASS output keep HasZh=true with HasASS=false until backfilled.
	HasASS bool `json:"hasAss"`
	// DurationMs is the probed audio length used for progress percentages.
	DurationMs int64 `json:"durationMs"`
	// SegmentCount is the number of emitted subtitle cues.
	SegmentCount int `json:"segmentCount"`
	// JARelativePath / ZhRelativePath are relative to the Muse data dir.
	JARelativePath string   `json:"jaPath,omitempty"`
	ZhRelativePath string   `json:"zhPath,omitempty"`
	SidecarFiles   []string `json:"sidecarFiles,omitempty"`
	SourceSize     int64    `json:"sourceSize,omitempty"`
	SourceMTime    int64    `json:"sourceMtime,omitempty"`
	ASRModel       string   `json:"asrModel,omitempty"`
	ASRVersion     string   `json:"asrVersion,omitempty"`
	LLMModel       string   `json:"llmModel,omitempty"`
	PromptVersion  string   `json:"promptVersion,omitempty"`
	Progress       float64  `json:"progress"` // 0..1 across the whole pipeline
	Step           string   `json:"step,omitempty"`
	Message        string   `json:"message,omitempty"`
	Error          string   `json:"error,omitempty"`
	CreatedAt      int64    `json:"createdAt"`
	UpdatedAt      int64    `json:"updatedAt"`
	FinishedAt     int64    `json:"finishedAt,omitempty"`
}

// VideoSource is the subset of a favorite the subtitle pipeline needs. The API
// façade supplies it so this package never reads the videos table directly.
type VideoSource struct {
	ID            int64
	Path          string
	FileName      string
	Title         string
	OriginalTitle string
	TitleZh       string
	Code          string
	Actors        []string
	Tags          []string
	Studio        string
	Series        string
	ReleaseUnix   int64
	DurationMs    int64
	FileSize      int64
	Remote        bool
}

// Segment is one ASR segment with the confidence fields used for filtering.
type Segment struct {
	Start            float64 `json:"start"`
	End              float64 `json:"end"`
	Text             string  `json:"text"`
	AvgLogprob       float64 `json:"avgLogprob,omitempty"`
	NoSpeechProb     float64 `json:"noSpeechProb,omitempty"`
	CompressionRatio float64 `json:"compressionRatio,omitempty"`
	Words            []Word  `json:"words,omitempty"`
}

// Word is one word-level timestamp inside a segment.
type Word struct {
	Start       float64 `json:"start"`
	End         float64 `json:"end"`
	Word        string  `json:"word"`
	Probability float64 `json:"probability,omitempty"`
}

// Line is one display cue: locked timestamps plus the Japanese text and its
// Simplified Chinese translation. The LLM edits JA / ZH only.
// ContinuesFromPrev / ContinuesIntoNext mark adjacent cues that came from
// splitting one long Japanese sentence at a clause boundary. They are passed
// to the translator so each fragment is translated as a half sentence that
// connects to its neighbour instead of being completed on its own.
type Line struct {
	Start             float64 `json:"start"`
	End               float64 `json:"end"`
	JA                string  `json:"ja"`
	ZH                string  `json:"zh,omitempty"`
	ContinuesFromPrev bool    `json:"contPrev,omitempty"`
	ContinuesIntoNext bool    `json:"contNext,omitempty"`
}

// Reporter receives progress from a running task. The executor adapts it to
// the unified task kernel.
type Reporter interface {
	Progress(done, total int, unit, step, message, current string) error
}

// ChatClient is the subset of the LLM client the subtitle pipeline uses.
type ChatClient interface {
	Chat(ctx context.Context, system, user string, opts llm.ChatOptions) (string, error)
	Available() bool
	Model() string
}

// RunResult is what one subtitle task attempt reports to its executor.
type RunResult struct {
	Outcome   string
	ErrorCode string
	Error     string
	Message   string
	Retryable bool
}

// Succeeded reports whether the attempt produced the complete expected output.
func (r RunResult) Succeeded() bool {
	return r.Outcome == OutcomeSucceeded || r.Outcome == OutcomePartial
}

// DefaultBatchTimeout bounds one LLM correction + translation request.
const DefaultBatchTimeout = 5 * time.Minute
