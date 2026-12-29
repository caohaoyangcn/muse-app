package settings

import (
	"fmt"
	"strconv"

	"muse-app/backend/subtitle"
)

const (
	keySubtitlePythonPath   = "subtitle_python_path"
	keySubtitleModelID      = "subtitle_model_id"
	keySubtitleModelDir     = "subtitle_model_dir"
	keySubtitleDevice       = "subtitle_device"
	keySubtitleComputeType  = "subtitle_compute_type"
	keySubtitleLanguage     = "subtitle_language"
	keySubtitleTranslateZh  = "subtitle_translate_zh"
	keySubtitleWriteSidecar = "subtitle_write_sidecar"
	keySubtitleStyle        = "subtitle_style"
	// keySubtitleLLMEnabled is the legacy subtitle LLM switch; new saves use
	// the unified LLM purpose (llm_subtitle_polish) instead.
	keySubtitleLLMEnabled     = "subtitle_llm_enabled"
	keySubtitleDownloadSource = "subtitle_download_source"
	keySubtitleConcurrency    = "subtitle_concurrency"
)

// SubtitleConfig reads the subtitle pipeline configuration. Missing keys fall
// back to the product defaults so existing installations gain the lazy model
// download flow without a migration.
func (s *Store) SubtitleConfig() (subtitle.Config, error) {
	defaults := subtitle.DefaultConfig()
	cfg := defaults

	readString := func(key string, target *string) error {
		raw, err := s.get(key)
		if err != nil {
			return err
		}
		if raw != "" {
			*target = raw
		}
		return nil
	}
	readBool := func(key string, target *bool) error {
		value, err := s.boolSetting(key, *target)
		if err != nil {
			return err
		}
		*target = value
		return nil
	}
	readInt := func(key string, target *int) error {
		raw, err := s.get(key)
		if err != nil {
			return err
		}
		if raw == "" {
			return nil
		}
		// A corrupt or out-of-range value falls back to the default rather than
		// breaking the settings page; saving from the UI replaces it.
		value, err := strconv.Atoi(raw)
		if err != nil || value < subtitle.MinConcurrency || value > subtitle.MaxConcurrency {
			return nil
		}
		*target = value
		return nil
	}

	readers := []error{
		readString(keySubtitlePythonPath, &cfg.PythonPath),
		readString(keySubtitleModelID, &cfg.ModelID),
		readString(keySubtitleModelDir, &cfg.ModelDir),
		readString(keySubtitleDevice, &cfg.Device),
		readString(keySubtitleComputeType, &cfg.ComputeType),
		readString(keySubtitleLanguage, &cfg.Language),
		readString(keySubtitleStyle, &cfg.Style),
		readString(keySubtitleDownloadSource, &cfg.DownloadSource),
		readBool(keySubtitleTranslateZh, &cfg.TranslateZh),
		readBool(keySubtitleWriteSidecar, &cfg.WriteSidecar),
		readInt(keySubtitleConcurrency, &cfg.Concurrency),
	}
	for _, err := range readers {
		if err != nil {
			return subtitle.DefaultConfig(), err
		}
	}
	return cfg.Normalize(), nil
}

// SetSubtitleConfig validates and persists the subtitle configuration. Invalid
// values (unknown model id, device or source) are rejected before any write.
func (s *Store) SetSubtitleConfig(cfg subtitle.Config) error {
	if err := subtitle.ValidateConfig(cfg); err != nil {
		return err
	}
	normalized := cfg.Normalize()
	if err := s.set(keySubtitlePythonPath, normalized.PythonPath); err != nil {
		return err
	}
	if err := s.set(keySubtitleModelID, normalized.ModelID); err != nil {
		return err
	}
	if err := s.set(keySubtitleModelDir, normalized.ModelDir); err != nil {
		return err
	}
	if err := s.set(keySubtitleDevice, normalized.Device); err != nil {
		return err
	}
	if err := s.set(keySubtitleComputeType, normalized.ComputeType); err != nil {
		return err
	}
	if err := s.set(keySubtitleLanguage, normalized.Language); err != nil {
		return err
	}
	if err := s.set(keySubtitleStyle, normalized.Style); err != nil {
		return err
	}
	if err := s.set(keySubtitleDownloadSource, normalized.DownloadSource); err != nil {
		return err
	}
	if err := s.setBool(keySubtitleTranslateZh, normalized.TranslateZh); err != nil {
		return fmt.Errorf("保存字幕翻译开关失败：%w", err)
	}
	if err := s.setBool(keySubtitleWriteSidecar, normalized.WriteSidecar); err != nil {
		return fmt.Errorf("保存字幕同目录开关失败：%w", err)
	}
	if err := s.set(keySubtitleConcurrency, strconv.Itoa(normalized.Concurrency)); err != nil {
		return fmt.Errorf("保存字幕并发数失败：%w", err)
	}
	return nil
}
