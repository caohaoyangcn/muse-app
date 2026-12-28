// Package subtitle turns a favorite's audio track into Japanese and Simplified
// Chinese subtitle sidecars next to the source video.
//
// The heavy speech recognition runs in the existing faster-whisper virtual
// environment as a subprocess (worker/asr_worker.py). LLM proofreading and
// translation reuse the app's OpenAI-compatible provider through
// backend/llm. Timestamps are owned by this package: the model only ever
// edits text, so a bad reply can never shift a cue.
package subtitle

import (
	"context"
	"runtime"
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

// PromptVersion is persisted with every generated subtitle so a future prompt
// change can identify (and re-run) old results without touching the ASR cache.
const PromptVersion = "subtitle-v1"

// Run outcomes reported back to the task executor.
const (
	OutcomeSucceeded = "succeeded"
	OutcomePartial   = "partial"
	OutcomeFailed    = "failed"
	OutcomeCancelled = "cancelled"
)

// Config is the runtime configuration of the subtitle pipeline. The defaults
// point at the faster-whisper environment already present on this machine; a
// missing interpreter or model directory falls back to something the user can
// still diagnose from the task error message.
type Config struct {
	// PythonPath is the venv interpreter that has faster-whisper installed.
	PythonPath string `json:"pythonPath"`
	// ModelDir is the CTranslate2 model directory (or a Hugging Face model id).
	ModelDir    string `json:"modelDir"`
	Device      string `json:"device"`
	ComputeType string `json:"computeType"`
	Language    string `json:"language"`
	// TranslateZh generates the Simplified Chinese sidecar through the LLM.
	TranslateZh bool `json:"translateZh"`
	// WriteSidecar copies generated subtitles next to the source video so
	// external players pick them up automatically.
	WriteSidecar bool `json:"writeSidecar"`
	// LLMEnabled runs Japanese proofreading and Chinese translation.
	LLMEnabled bool `json:"llmEnabled"`
}

// DefaultConfig returns the pipeline defaults: Japanese ASR, LLM proofreading
// and Simplified Chinese translation, and sidecars written next to the video.
func DefaultConfig() Config {
	python := `D:\AI\faster-whisper\venv\Scripts\python.exe`
	if runtime.GOOS != "windows" {
		python = "python3"
	}
	model := `D:\AI\faster-whisper\models\models--Systran--faster-whisper-large-v3\snapshots\edaa852ec7e145841d8ffdb056a99866b5f0a478`
	if runtime.GOOS != "windows" {
		model = "large-v3"
	}
	return Config{
		PythonPath:   python,
		ModelDir:     model,
		Device:       "cuda",
		ComputeType:  "int8_float16",
		Language:     "ja",
		TranslateZh:  true,
		WriteSidecar: true,
		LLMEnabled:   true,
	}
}

// Normalize fills empty fields with defaults and trims whitespace.
func (c Config) Normalize() Config {
	d := DefaultConfig()
	if strings.TrimSpace(c.PythonPath) == "" {
		c.PythonPath = d.PythonPath
	}
	if strings.TrimSpace(c.ModelDir) == "" {
		c.ModelDir = d.ModelDir
	}
	if strings.TrimSpace(c.Device) == "" {
		c.Device = d.Device
	}
	if strings.TrimSpace(c.ComputeType) == "" {
		c.ComputeType = d.ComputeType
	}
	if strings.TrimSpace(c.Language) == "" {
		c.Language = d.Language
	}
	c.PythonPath = strings.TrimSpace(c.PythonPath)
	c.ModelDir = strings.TrimSpace(c.ModelDir)
	c.Device = strings.TrimSpace(c.Device)
	c.ComputeType = strings.TrimSpace(c.ComputeType)
	c.Language = strings.TrimSpace(c.Language)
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
	HasJA    bool   `json:"hasJa"`
	HasZh    bool   `json:"hasZh"`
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
	ID         int64
	Path       string
	FileName   string
	Title      string
	Code       string
	Actors     []string
	DurationMs int64
	FileSize   int64
	Remote     bool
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
type Line struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	JA    string  `json:"ja"`
	ZH    string  `json:"zh,omitempty"`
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
