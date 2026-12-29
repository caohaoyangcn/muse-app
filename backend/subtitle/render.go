package subtitle

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// utf8BOM makes Windows players (MPC-HC, PotPlayer) decode SRT as UTF-8
// instead of falling back to the system ANSI code page (GBK), which turns
// Chinese and Japanese cues into mojibake. Infuse, VLC and mpv ignore it.
const utf8BOM = "\uFEFF"

// RenderSRT renders the plain Chinese fallback track. SRT cannot carry font
// styling, so the styled bilingual output lives in RenderASS; this file stays
// next to it for players without ASS support. Empty lines (for example cues
// the LLM flagged as non-speech) are skipped and renumbered.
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

// ParseSRT reads an existing Simplified Chinese SRT file back into timed cues
// so historical subtitles (generated before bilingual ASS output existed) can
// be translated into Japanese and upgraded without running ASR again. Timestamps
// stay owned by Muse; malformed blocks are skipped instead of aborting the file.
func ParseSRT(data []byte) []Line {
	text := strings.TrimPrefix(string(data), utf8BOM)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	blocks := strings.Split(text, "\n\n")
	lines := make([]Line, 0, len(blocks))
	for _, block := range blocks {
		raw := strings.Split(strings.TrimSpace(block), "\n")
		if len(raw) == 0 {
			continue
		}
		idx := 0
		if _, err := strconv.Atoi(strings.TrimSpace(raw[0])); err == nil {
			idx = 1
		}
		if idx >= len(raw) {
			continue
		}
		timing := strings.TrimSpace(raw[idx])
		arrow := strings.Index(timing, "-->")
		if arrow < 0 {
			continue
		}
		start, okStart := parseSRTTime(timing[:arrow])
		end, okEnd := parseSRTTime(timing[arrow+3:])
		if !okStart || !okEnd || end <= start {
			continue
		}
		parts := make([]string, 0, len(raw)-idx-1)
		for _, row := range raw[idx+1:] {
			if row = strings.TrimSpace(row); row != "" {
				parts = append(parts, row)
			}
		}
		zh := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
		if zh == "" {
			continue
		}
		lines = append(lines, Line{Start: start, End: end, ZH: zh})
	}
	return lines
}

func parseSRTTime(raw string) (float64, bool) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return 0, false
	}
	stamp := strings.Replace(fields[0], ",", ".", 1)
	parts := strings.Split(stamp, ":")
	if len(parts) != 3 {
		return 0, false
	}
	hours, errH := strconv.Atoi(parts[0])
	minutes, errM := strconv.Atoi(parts[1])
	seconds, errS := strconv.ParseFloat(parts[2], 64)
	if errH != nil || errM != nil || errS != nil || hours < 0 || minutes < 0 || minutes >= 60 || seconds < 0 || seconds >= 60 {
		return 0, false
	}
	return float64(hours*3600+minutes*60) + seconds, true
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

// RenderASS renders the bilingual styled subtitle consumed by PotPlayer,
// MPC-HC, VLC, mpv and Infuse. The Simplified Chinese text is the primary
// style (larger, bolder) and the polished Japanese text sits directly beneath
// it in the secondary style. Only the style named by style is used; unknown
// values fall back to the default 暖金典雅 look so an old or hand-edited
// config can never produce an invalid script.
func RenderASS(lines []Line, style string) string {
	variant := assVariantFor(style)
	var b strings.Builder
	b.WriteString(utf8BOM)
	b.WriteString("[Script Info]\n")
	b.WriteString("Title: Muse Video Bilingual Subtitles\n")
	b.WriteString("ScriptType: v4.00+\n")
	b.WriteString("WrapStyle: 0\n")
	b.WriteString("ScaledBorderAndShadow: yes\n")
	b.WriteString("YCbCr Matrix: TV.709\n")
	b.WriteString("PlayResX: 1920\n")
	b.WriteString("PlayResY: 1080\n\n")
	b.WriteString("[V4+ Styles]\n")
	b.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	b.WriteString(assStyleLine("ZH", variant.zh))
	b.WriteString(assStyleLine("JA", variant.ja))
	b.WriteString("\n[Events]\n")
	b.WriteString("Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	for _, line := range lines {
		text := assCueText(line, variant)
		if text == "" {
			continue
		}
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,ZH,,0,0,0,,%s\n", assTime(line.Start), assTime(line.End), text)
	}
	return b.String()
}

// assStyleSpec holds the ASS fields that differ between the five visual
// variants. Sizes and offsets are in the 1920x1080 script coordinate space.
type assStyleSpec struct {
	size           float64
	primary        string
	primaryOpacity float64
	bold           bool
	spacing        float64
	borderStyle    int
	outline        float64
	shadow         float64
	outlineColor   string
	outlineOpacity float64
	shadowColor    string
	shadowOpacity  float64
	marginV        int
	blur           float64 // libass \blur tag; 0 leaves outlines crisp
}

type assVariant struct {
	zh assStyleSpec
	ja assStyleSpec
}

const assFont = "Microsoft YaHei"

// assVariants mirrors the five approved style variants in
// docs/design/changes/bilingual-subtitle-styles/interaction.html.
var assVariants = map[string]assVariant{
	StyleClassic: {
		zh: assStyleSpec{size: 58, primary: "#FFFFFF", primaryOpacity: 1, bold: true, spacing: 0.5, borderStyle: 1, outline: 2.5, shadow: 2.2, outlineColor: "#000000", outlineOpacity: 0.88, shadowColor: "#000000", shadowOpacity: 0.55, marginV: 64},
		ja: assStyleSpec{size: 34, primary: "#ECECEC", primaryOpacity: 1, bold: false, spacing: 0.5, borderStyle: 1, outline: 1.8, shadow: 1.6, outlineColor: "#000000", outlineOpacity: 0.88, shadowColor: "#000000", shadowOpacity: 0.55, marginV: 64},
	},
	StylePlate: {
		zh: assStyleSpec{size: 56, primary: "#FFFFFF", primaryOpacity: 1, bold: true, spacing: 0.6, borderStyle: 3, outline: 12, shadow: 0, outlineColor: "#080B12", outlineOpacity: 0.62, shadowColor: "#000000", shadowOpacity: 0, marginV: 56},
		ja: assStyleSpec{size: 33, primary: "#D9DCE3", primaryOpacity: 1, bold: false, spacing: 0.7, borderStyle: 3, outline: 12, shadow: 0, outlineColor: "#080B12", outlineOpacity: 0.62, shadowColor: "#000000", shadowOpacity: 0, marginV: 56},
	},
	StyleWarm: {
		zh: assStyleSpec{size: 58, primary: "#FFF8EC", primaryOpacity: 1, bold: true, spacing: 0.6, borderStyle: 1, outline: 1.6, shadow: 2.2, outlineColor: "#120C06", outlineOpacity: 0.82, shadowColor: "#000000", shadowOpacity: 0.55, marginV: 64},
		ja: assStyleSpec{size: 34, primary: "#E8C98E", primaryOpacity: 1, bold: false, spacing: 2.7, borderStyle: 1, outline: 1.4, shadow: 1.4, outlineColor: "#120C06", outlineOpacity: 0.82, shadowColor: "#000000", shadowOpacity: 0.45, marginV: 64},
	},
	StylePop: {
		zh: assStyleSpec{size: 62, primary: "#FFFFFF", primaryOpacity: 1, bold: true, spacing: 0.8, borderStyle: 1, outline: 3.5, shadow: 2.4, outlineColor: "#000000", outlineOpacity: 1, shadowColor: "#000000", shadowOpacity: 0.85, marginV: 56},
		ja: assStyleSpec{size: 38, primary: "#FFE066", primaryOpacity: 1, bold: true, spacing: 0.8, borderStyle: 1, outline: 2.4, shadow: 1.8, outlineColor: "#000000", outlineOpacity: 1, shadowColor: "#000000", shadowOpacity: 0.85, marginV: 56},
	},
	StyleSoft: {
		zh: assStyleSpec{size: 58, primary: "#FFFFFF", primaryOpacity: 1, bold: true, spacing: 0.5, borderStyle: 1, outline: 1.2, shadow: 4.2, outlineColor: "#000000", outlineOpacity: 0.35, shadowColor: "#000000", shadowOpacity: 0.75, marginV: 68, blur: 3.5},
		ja: assStyleSpec{size: 34, primary: "#D4D7DE", primaryOpacity: 1, bold: false, spacing: 1.4, borderStyle: 1, outline: 1.0, shadow: 3.2, outlineColor: "#000000", outlineOpacity: 0.35, shadowColor: "#000000", shadowOpacity: 0.65, marginV: 68, blur: 3.0},
	},
}

func assVariantFor(style string) assVariant {
	if v, ok := assVariants[strings.ToLower(strings.TrimSpace(style))]; ok {
		return v
	}
	return assVariants[DefaultStyle]
}

func assStyleLine(name string, spec assStyleSpec) string {
	bold := 0
	if spec.bold {
		bold = -1
	}
	return fmt.Sprintf(
		"Style: %s,%s,%s,%s,&H000000FF,%s,%s,%d,0,0,0,100,100,%s,0,%d,%s,%s,2,60,60,%d,1\n",
		name, assFont, assNum(spec.size),
		assColor(spec.primary, spec.primaryOpacity),
		assColor(spec.outlineColor, spec.outlineOpacity),
		assColor(spec.shadowColor, spec.shadowOpacity),
		bold, assNum(spec.spacing), spec.borderStyle,
		assNum(spec.outline), assNum(spec.shadow), spec.marginV,
	)
}

// assColor converts "#RRGGBB" plus opacity (0 transparent, 1 opaque) into the
// ASS &HAABBGGRR form.
func assColor(hex string, opacity float64) string {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	var r, g, b uint8
	if len(hex) == 6 {
		if v, err := strconv.ParseUint(hex, 16, 32); err == nil {
			r = uint8(v >> 16)
			g = uint8(v >> 8)
			b = uint8(v)
		}
	}
	opacity = math.Max(0, math.Min(1, opacity))
	alpha := uint8(math.Round((1 - opacity) * 255))
	return fmt.Sprintf("&H%02X%02X%02X%02X", alpha, b, g, r)
}

func assNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func assTime(seconds float64) string {
	if seconds < 0 {
		seconds = 0
	}
	cs := int(seconds*100 + 0.5)
	h := cs / 360000
	cs %= 360000
	m := cs / 6000
	cs %= 6000
	s := cs / 100
	cs %= 100
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func assCueText(line Line, variant assVariant) string {
	// The Chinese text gets the same typography as the SRT/VTT fallback:
	// normalised punctuation and at most two balanced lines, with the line
	// break carried into ASS as a hard break instead of being flattened
	// into a stray space.
	zh := assLines(formatChineseCue(line.ZH))
	if zh == "" {
		return ""
	}
	ja := collapseCueText(line.JA)
	var b strings.Builder
	b.WriteString(assStyleTag("ZH", variant.zh))
	b.WriteString(zh)
	// A failed translation falls back to copying the Japanese text into ZH;
	// repeating the identical line below would only add noise.
	if ja != "" && ja != collapseCueText(line.ZH) {
		b.WriteString(`\N`)
		b.WriteString(assStyleTag("JA", variant.ja))
		b.WriteString(escapeASSText(ja))
	}
	return b.String()
}

// assLines escapes every display line and joins them with ASS hard breaks.
func assLines(text string) string {
	rawLines := splitNonEmptyLines(text)
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		lines = append(lines, escapeASSText(collapseCueText(line)))
	}
	return strings.Join(lines, `\N`)
}

func assStyleTag(name string, spec assStyleSpec) string {
	if spec.blur > 0 {
		return fmt.Sprintf(`{\r%s\blur%s}`, name, assNum(spec.blur))
	}
	return fmt.Sprintf(`{\r%s}`, name)
}

func collapseCueText(text string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
}

// escapeASSText keeps literal braces and backslashes from being parsed as
// override tags or line-break escapes.
func escapeASSText(text string) string {
	text = strings.ReplaceAll(text, `\`, `\\`)
	text = strings.ReplaceAll(text, `{`, `\{`)
	text = strings.ReplaceAll(text, `}`, `\}`)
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

// defaultSidecarPath returns the untagged fallback sidecar path. Every player
// (Infuse, MPC-HC, VLC, PotPlayer, mpv) auto-loads "<video>.srt", so it keeps
// Simplified Chinese visible even when the styled bilingual ASS is unavailable.
func defaultSidecarPath(videoPath, fileName string) string {
	return sidecarBase(videoPath, fileName) + ".srt"
}

// styledSidecarPath returns the untagged "<video>.ass" path carrying the
// styled Chinese + Japanese bilingual script.
func styledSidecarPath(videoPath, fileName string) string {
	return sidecarBase(videoPath, fileName) + ".ass"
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

// sidecarTarget pairs one sidecar path with the bytes rendered into it.
type sidecarTarget struct {
	path string
	lang string
	// format is "ass" for the styled bilingual script and "srt" for the plain
	// Chinese fallback.
	format string
}

// sidecarTargets decides which sidecars to write next to the video: the
// untagged "<video>.ass" (styled bilingual, primary) and "<video>.srt"
// (Chinese-only fallback). Players such as MPC-HC prefer a language-tagged
// .ja.srt when it exists, so Muse must never write one; legacy lists old Muse
// sidecar names to remove so a stale file never competes with the new pair.
func sidecarTargets(videoPath, fileName string, hasZh bool) (targets []sidecarTarget, legacy []string) {
	taggedJA := SidecarPath(videoPath, fileName, "ja")
	taggedZH := SidecarPath(videoPath, fileName, "zh")
	assPath := styledSidecarPath(videoPath, fileName)
	srtPath := defaultSidecarPath(videoPath, fileName)
	if hasZh {
		return []sidecarTarget{
			{path: assPath, lang: "zh", format: "ass"},
			{path: srtPath, lang: "zh", format: "srt"},
		}, []string{taggedJA, taggedZH}
	}
	return nil, []string{assPath, srtPath, taggedJA, taggedZH}
}
