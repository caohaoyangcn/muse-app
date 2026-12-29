package subtitle

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// utf8BOM makes Windows players (MPC-HC, PotPlayer) decode SRT as UTF-8
// instead of falling back to the system ANSI code page (GBK), which turns
// Chinese and Japanese cues into mojibake. Infuse, VLC and mpv ignore it.
const utf8BOM = "\uFEFF"

// RenderSRT renders cues for one language ("zh" is the only emitted subtitle
// language; "ja" is kept for tests and internal rendering). Empty lines (for
// example cues the LLM flagged as non-speech) are skipped and renumbered.
func RenderSRT(lines []Line, lang string) string {
	var b strings.Builder
	b.WriteString(utf8BOM)
	index := 0
	for _, line := range lines {
		text := cueText(line, lang)
		if text == "" {
			continue
		}
		index++
		text = strings.ReplaceAll(text, "\n", "\r\n")
		fmt.Fprintf(&b, "%d\r\n%s --> %s\r\n%s\r\n\r\n", index, srtTime(line.Start), srtTime(line.End), text)
	}
	return b.String()
}

// RenderVTT renders WebVTT for browser <track> playback on the LAN page.
func RenderVTT(lines []Line, lang string) string {
	var b strings.Builder
	b.WriteString("WEBVTT\r\n\r\n")
	for _, line := range lines {
		text := cueText(line, lang)
		if text == "" {
			continue
		}
		text = strings.ReplaceAll(text, "\n", "\r\n")
		fmt.Fprintf(&b, "%s --> %s\r\n%s\r\n\r\n", vttTime(line.Start), vttTime(line.End), text)
	}
	return b.String()
}

func cueText(line Line, lang string) string {
	if lang == "zh" {
		return formatChineseCue(strings.TrimSpace(line.ZH))
	}
	text := strings.TrimSpace(line.JA)
	if lang != "ja" {
		text = strings.TrimSpace(line.JA)
	}
	// Japanese/internal cues stay a single line: collapse any stray newlines.
	text = strings.Join(strings.Fields(text), " ")
	return text
}

func splitMillis(seconds float64) (int, int, int, int) {
	if seconds < 0 {
		seconds = 0
	}
	total := int(seconds*1000 + 0.5)
	ms := total % 1000
	total /= 1000
	s := total % 60
	total /= 60
	m := total % 60
	h := total / 60
	return h, m, s, ms
}

func srtTime(seconds float64) string {
	h, m, s, ms := splitMillis(seconds)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

func vttTime(seconds float64) string {
	h, m, s, ms := splitMillis(seconds)
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, ms)
}

// writeAtomic writes a file through a temp sibling and rename, so a crash or
// a killed process never leaves a truncated subtitle next to the video.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// SidecarPath returns the language-tagged sidecar subtitle path next to the
// source video. lang is "ja" or "zh"; e.g. "SSIS-001.ja.srt".
func SidecarPath(videoPath, fileName, lang string) string {
	return sidecarBase(videoPath, fileName) + "." + lang + ".srt"
}

// defaultSidecarPath returns the untagged sidecar path. Every player (Infuse,
// MPC-HC, VLC, PotPlayer, mpv) auto-loads "<video>.srt" without having to
// decode a language suffix, so it carries the preferred Simplified Chinese
// track.
func defaultSidecarPath(videoPath, fileName string) string {
	return sidecarBase(videoPath, fileName) + ".srt"
}

func sidecarBase(videoPath, fileName string) string {
	if strings.TrimSpace(fileName) == "" {
		fileName = filepath.Base(videoPath)
	}
	ext := filepath.Ext(fileName)
	if ext == "" {
		ext = filepath.Ext(videoPath)
	}
	base := strings.TrimSuffix(fileName, ext)
	return filepath.Join(filepath.Dir(videoPath), base)
}

// sidecarTarget pairs one sidecar path with the language rendered into it.
type sidecarTarget struct {
	path string
	lang string
}

// sidecarTargets decides which sidecars to write next to the video. Only the
// untagged "<video>.srt" containing Simplified Chinese is emitted: players such
// as MPC-HC prefer a language-tagged .ja.srt when it exists, so Muse must never
// write one. legacy lists old Muse sidecar names (including the former Japanese
// track) to remove so a stale file never competes with the Chinese one.
func sidecarTargets(videoPath, fileName string, hasZh bool) (targets []sidecarTarget, legacy []string) {
	taggedJA := SidecarPath(videoPath, fileName, "ja")
	taggedZH := SidecarPath(videoPath, fileName, "zh")
	if hasZh {
		return []sidecarTarget{
			{path: defaultSidecarPath(videoPath, fileName), lang: "zh"},
		}, []string{taggedJA, taggedZH}
	}
	return nil, []string{defaultSidecarPath(videoPath, fileName), taggedJA, taggedZH}
}
