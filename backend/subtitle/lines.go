package subtitle

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLineRunes is the soft upper bound for one Japanese display cue. Japanese
// subtitles are comfortable at 15–20 full-width characters per line; longer
// ASR segments are split at punctuation or word boundaries.
const MaxLineRunes = 20

// hallucinationMarkers are stock Whisper phrases emitted over music / silence.
// They are matched after whitespace normalization and case folding for ASCII.
var hallucinationMarkers = []string{
	"ご視聴ありがとうございました",
	"ご視聴いただきありがとうございます",
	"チャンネル登録",
	"高評価",
	"おやすみなさい",
	"また次の動画で",
	"字幕は自動",
	"字幕提供",
	// Instruction-style text that Whisper sometimes echoes back over music or
	// long non-speech stretches instead of transcribing the audio.
	"句読点を含めて書き起こ",
	"文字起こしです",
	"字幕をご覧いただきありがとうございます",
	"mature",
	"subtitle",
	"amara.org",
	"thanks for watching",
	"thank you for watching",
	"please subscribe",
}

// CleanSegments drops non-speech hallucinations and low-confidence noise before
// any text reaches the LLM.
func CleanSegments(in []Segment) []Segment {
	out := make([]Segment, 0, len(in))
	prevText := ""
	for _, seg := range in {
		text := normalizeText(seg.Text)
		if text == "" || !hasSpeechRunes(text) {
			continue
		}
		lower := strings.ToLower(text)
		hallucinated := false
		for _, marker := range hallucinationMarkers {
			if strings.Contains(lower, marker) {
				hallucinated = true
				break
			}
		}
		if hallucinated {
			continue
		}
		// Whisper's silence/looping guardrails. no_speech_prob alone is not
		// reliable once VAD filtering is on (it often sits ~0.85 even for clear
		// speech), so a high value only counts together with a weak logprob.
		// Zero values from hand-built fixtures are treated as unknown.
		if seg.NoSpeechProb >= 0.75 && seg.AvgLogprob != 0 && seg.AvgLogprob < -0.55 {
			continue
		}
		if seg.AvgLogprob != 0 && seg.AvgLogprob < -1.1 {
			continue
		}
		if seg.CompressionRatio > 2.8 {
			continue
		}
		if hasRepetition(text) {
			continue
		}
		if text == prevText {
			continue
		}
		if seg.End <= seg.Start {
			seg.End = seg.Start + 0.8
		}
		seg.Text = text
		out = append(out, seg)
		prevText = text
	}
	return out
}

func normalizeText(text string) string {
	text = strings.ReplaceAll(text, "\u3000", " ")
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Trim(text, " -—–―‐")
	return text
}

func hasSpeechRunes(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Han, r) {
			return true
		}
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}

// hasRepetition catches loops such as "あああああ" or "はいはいはいはい".
func hasRepetition(text string) bool {
	runes := []rune(text)
	if len(runes) < 6 {
		return false
	}
	consecutive := 1
	for i := 1; i < len(runes); i++ {
		if runes[i] == runes[i-1] {
			consecutive++
			if consecutive >= 5 {
				return true
			}
		} else {
			consecutive = 1
		}
	}
	for period := 1; period <= 4; period++ {
		if len(runes) < period*4 {
			continue
		}
		matches := 0
		for i := period; i < len(runes); i++ {
			if runes[i] == runes[i-period] {
				matches++
			}
		}
		if float64(matches)/float64(len(runes)-period) >= 0.9 {
			return true
		}
	}
	return false
}

// BuildLines converts cleaned ASR segments into timestamped display cues. Each
// segment is split at sentence punctuation or word boundaries so the LLM edits
// one line at a time and never owns a timestamp.
func BuildLines(segments []Segment, maxRunes int) []Line {
	if maxRunes < 6 {
		maxRunes = MaxLineRunes
	}
	lines := make([]Line, 0, len(segments))
	for _, seg := range segments {
		for _, piece := range splitSegment(seg, maxRunes) {
			piece.JA = normalizeText(piece.JA)
			if piece.JA == "" {
				continue
			}
			if piece.Start < 0 {
				piece.Start = 0
			}
			if piece.End <= piece.Start {
				piece.End = piece.Start + 0.8
			}
			lines = append(lines, piece)
		}
	}
	// Resolve overlaps in one pass: a later cue never starts before an earlier
	// one ends by more than a short breath.
	for i := 0; i < len(lines); i++ {
		if i > 0 && lines[i].Start < lines[i-1].End {
			if lines[i-1].End-lines[i].Start <= 1.2 {
				lines[i].Start = lines[i-1].End
			} else {
				lines[i-1].End = lines[i].Start
			}
		}
		if lines[i].End <= lines[i].Start {
			lines[i].End = lines[i].Start + 0.4
		}
	}
	for i := 0; i+1 < len(lines); i++ {
		if lines[i].End > lines[i+1].Start-0.02 {
			next := lines[i+1].Start - 0.02
			if next > lines[i].Start+0.2 {
				lines[i].End = next
			}
		}
	}
	return lines
}

// splitSegment turns one ASR segment into one or more display lines, using
// word timestamps when available and proportional timing otherwise.
func splitSegment(seg Segment, maxRunes int) []Line {
	text := normalizeText(seg.Text)
	if text == "" {
		return nil
	}
	if utf8.RuneCountInString(text) <= maxRunes {
		return []Line{{Start: seg.Start, End: seg.End, JA: text}}
	}
	if len(seg.Words) > 0 {
		if lines := splitByWords(seg, maxRunes); len(lines) > 0 {
			return lines
		}
	}
	return splitProportional(text, seg.Start, seg.End, maxRunes)
}

// splitByWords groups word timestamps into lines of at most maxRunes. It
// prefers a break right after sentence punctuation once a line is at least
// half full.
func splitByWords(seg Segment, maxRunes int) []Line {
	type unit struct {
		text  string
		start float64
		end   float64
	}
	units := make([]unit, 0, len(seg.Words))
	for _, w := range seg.Words {
		part := normalizeText(w.Word)
		if part == "" {
			continue
		}
		// Whisper sometimes attaches the leading space to the word; keep it
		// for Latin text, drop it for CJK where it would look like a gap.
		if !strings.Contains(part, " ") {
			if stripped := strings.TrimSpace(w.Word); stripped != "" {
				part = stripped
			}
		}
		units = append(units, unit{text: part, start: w.Start, end: w.End})
	}
	if len(units) == 0 {
		return nil
	}
	var lines []Line
	var b strings.Builder
	var curStart, curEnd float64
	curRunes := 0
	flush := func() {
		text := strings.TrimSpace(b.String())
		if text != "" {
			lines = append(lines, Line{Start: curStart, End: curEnd, JA: text})
		}
		b.Reset()
		curRunes = 0
		curStart, curEnd = 0, 0
	}
	for _, u := range units {
		r := utf8.RuneCountInString(u.text)
		if curRunes > 0 && curRunes+r > maxRunes {
			flush()
		}
		if curRunes == 0 {
			curStart = u.start
		}
		curEnd = u.end
		b.WriteString(u.text)
		curRunes += r
		if curRunes >= maxRunes/2 && endsSentence(b.String()) {
			flush()
		}
	}
	flush()
	if len(lines) == 0 {
		return splitProportional(normalizeText(seg.Text), seg.Start, seg.End, maxRunes)
	}
	// Clamp within the segment bounds.
	for i := range lines {
		if lines[i].Start < seg.Start {
			lines[i].Start = seg.Start
		}
		if lines[i].End > seg.End && seg.End > lines[i].Start {
			lines[i].End = seg.End
		}
		if lines[i].End <= lines[i].Start {
			lines[i].End = lines[i].Start + 0.3
		}
	}
	return lines
}

func splitProportional(text string, start, end float64, maxRunes int) []Line {
	runes := []rune(text)
	total := len(runes)
	if total == 0 {
		return nil
	}
	parts := (total + maxRunes - 1) / maxRunes
	if parts <= 1 {
		return []Line{{Start: start, End: end, JA: text}}
	}
	if end <= start {
		end = start + 0.8*float64(parts)
	}
	per := float64(end-start) / float64(parts)
	lines := make([]Line, 0, parts)
	for i := 0; i < parts; i++ {
		lo := i * maxRunes
		hi := lo + maxRunes
		if hi > total {
			hi = total
		}
		chunk := strings.TrimSpace(string(runes[lo:hi]))
		if chunk == "" {
			continue
		}
		lines = append(lines, Line{Start: start + per*float64(i), End: start + per*float64(i+1), JA: chunk})
	}
	return lines
}

func endsSentence(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	switch last {
	case '。', '！', '？', '!', '?', '…', '、', '，', ',':
		return true
	}
	return false
}
