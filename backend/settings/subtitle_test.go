package settings

import (
	"testing"

	"muse-app/backend/subtitle"
)

func TestSubtitleConfigDefaults(t *testing.T) {
	s := newStore(t)
	cfg, err := s.SubtitleConfig()
	if err != nil {
		t.Fatalf("SubtitleConfig: %v", err)
	}
	if cfg.ModelID != subtitle.DefaultModelID || cfg.Device != "auto" || cfg.DownloadSource != subtitle.SourceAuto {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if !cfg.TranslateZh || !cfg.WriteSidecar {
		t.Fatalf("output switches should default on: %+v", cfg)
	}
	if cfg.Style != subtitle.StyleWarm {
		t.Fatalf("default style = %q, want %q", cfg.Style, subtitle.StyleWarm)
	}
	if cfg.Concurrency != subtitle.DefaultConcurrency {
		t.Fatalf("default concurrency = %d, want %d", cfg.Concurrency, subtitle.DefaultConcurrency)
	}
}

func TestSubtitleConfigRoundTripAndValidation(t *testing.T) {
	s := newStore(t)
	want := subtitle.Config{
		PythonPath:     `D:\AI\faster-whisper\venv\Scripts\python.exe`,
		ModelID:        "small",
		ModelDir:       `H:\models\custom`,
		Device:         "cpu",
		ComputeType:    "int8",
		Language:       "ja",
		TranslateZh:    false,
		WriteSidecar:   false,
		Style:          subtitle.StyleClassic,
		DownloadSource: subtitle.SourceModelScope,
		Concurrency:    2,
	}
	if err := s.SetSubtitleConfig(want); err != nil {
		t.Fatalf("SetSubtitleConfig: %v", err)
	}
	got, err := s.SubtitleConfig()
	if err != nil {
		t.Fatalf("SubtitleConfig: %v", err)
	}
	if got != want {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, want)
	}

	if err := s.SetSubtitleConfig(subtitle.Config{ModelID: "bogus"}); err == nil {
		t.Fatal("unknown model id must be rejected")
	}
	after, err := s.SubtitleConfig()
	if err != nil {
		t.Fatal(err)
	}
	if after != want {
		t.Fatalf("rejected write must leave previous config intact: %+v", after)
	}
}
