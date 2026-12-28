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

const (
	// maxCueSeconds is the safety cap for how long one cue may stay on screen.
	// Whisper word timestamps can land on separate VAD chunks minutes apart, so
	// a single short phrase must never own a multi-minute display interval.
	maxCueSeconds = 8.0
	// maxWordGapSeconds separates words into independent speech clusters. A
	// larger pause means the words were not spoken as one continuous cue, even
	// if Whisper merged them into one ASR segment.
	maxWordGapSeconds = 2.0
)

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
			capCueDuration(&piece)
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
		capCueDuration(&lines[i])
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
// word timestamps whenever available and proportional timing otherwise.
func splitSegment(seg Segment, maxRunes int) []Line {
	text := normalizeText(seg.Text)
	if text == "" {
		return nil
	}
	if len(seg.Words) > 0 {
		if lines := splitByWords(seg, maxRunes); len(lines) > 0 {
			return lines
		}
	}
	return splitProportional(text, seg.Start, seg.End, maxRunes)
}

type wordUnit struct {
	text        string
	start       float64
	end         float64
	probability float64
	runes       int
}

type wordCluster struct {
	units []wordUnit
}

func (c wordCluster) start() float64 {
	start := c.units[0].start
	for _, u := range c.units[1:] {
		if u.start < start {
			start = u.start
		}
	}
	return start
}

func (c wordCluster) end() float64 {
	end := c.units[0].end
	for _, u := range c.units[1:] {
		if u.end > end {
			end = u.end
		}
	}
	return end
}

func (c wordCluster) runes() int {
	total := 0
	for _, u := range c.units {
		total += u.runes
	}
	return total
}

func (c wordCluster) speechDuration() float64 {
	total := 0.0
	for _, u := range c.units {
		if u.end > u.start {
			total += u.end - u.start
		}
	}
	return total
}

func (c wordCluster) avgProbability() float64 {
	total := 0.0
	for _, u := range c.units {
		total += u.probability
	}
	return total / float64(len(c.units))
}

// isTinyFragment reports a one- or two-character blip that cannot stand as its
// own subtitle. Whisper's word alignment often pins such a fragment to an
// unrelated VAD chunk far from the rest of the phrase; it is folded into the
// neighbouring cluster so it keeps its characters without appearing alone
// minutes away.
func (c wordCluster) isTinyFragment() bool {
	if c.runes() > 2 {
		return false
	}
	return c.speechDuration() < 0.8 || c.avgProbability() < 0.35
}

// splitByWords groups word timestamps into display lines. Words separated by a
// real pause become separate clusters, and tiny alignment fragments are folded
// back into the adjacent phrase before lines are split by length and duration.
func splitByWords(seg Segment, maxRunes int) []Line {
	units := make([]wordUnit, 0, len(seg.Words))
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
		start, end := w.Start, w.End
		if end <= start {
			end = start + 0.2
		}
		units = append(units, wordUnit{
			text:        part,
			start:       start,
			end:         end,
			probability: w.Probability,
			runes:       utf8.RuneCountInString(part),
		})
	}
	if len(units) == 0 {
		return nil
	}
	clusters := absorbTinyFragments(clusterUnits(units))
	if len(clusters) == 0 {
		return nil
	}
	segText := normalizeText(seg.Text)
	if len(clusters) == 1 && utf8.RuneCountInString(segText) <= maxRunes {
		line := Line{Start: clusters[0].start(), End: clusters[0].end(), JA: segText}
		clampLineTiming(&line, seg)
		return []Line{line}
	}
	var lines []Line
	for _, cluster := range clusters {
		lines = append(lines, splitCluster(cluster, maxRunes)...)
	}
	if len(lines) == 0 {
		return splitProportional(segText, seg.Start, seg.End, maxRunes)
	}
	for i := range lines {
		clampLineTiming(&lines[i], seg)
	}
	return lines
}

func clusterUnits(units []wordUnit) []wordCluster {
	clusters := make([]wordCluster, 0, 1)
	for _, u := range units {
		if len(clusters) == 0 || u.start-clusters[len(clusters)-1].end() > maxWordGapSeconds {
			clusters = append(clusters, wordCluster{units: []wordUnit{u}})
			continue
		}
		last := &clusters[len(clusters)-1]
		last.units = append(last.units, u)
	}
	return clusters
}

func absorbTinyFragments(clusters []wordCluster) []wordCluster {
	for len(clusters) > 1 {
		tiny := -1
		for i := range clusters {
			if clusters[i].isTinyFragment() {
				tiny = i
				break
			}
		}
		if tiny < 0 {
			break
		}
		switch {
		case tiny == 0:
			clusters[1] = attachBefore(clusters[0], clusters[1])
			clusters = clusters[1:]
		case tiny == len(clusters)-1:
			clusters[tiny-1] = attachAfter(clusters[tiny-1], clusters[tiny])
			clusters = clusters[:tiny]
		default:
			gapPrev := clusters[tiny].start() - clusters[tiny-1].end()
			gapNext := clusters[tiny+1].start() - clusters[tiny].end()
			if gapPrev <= gapNext {
				clusters[tiny-1] = attachAfter(clusters[tiny-1], clusters[tiny])
			} else {
				clusters[tiny+1] = attachBefore(clusters[tiny], clusters[tiny+1])
			}
			clusters = append(clusters[:tiny], clusters[tiny+1:]...)
		}
	}
	return clusters
}

// attachBefore folds fragment's characters and duration immediately before
// main, keeping the combined phrase contiguous at main's real speech time.
func attachBefore(fragment, main wordCluster) wordCluster {
	duration := fragment.speechDuration()
	if duration <= 0 {
		duration = 0.2
	}
	if len(fragment.units) == 1 {
		u := fragment.units[0]
		u.end = main.start()
		u.start = u.end - duration
		if u.start < 0 {
			u.start = 0
		}
		fragment.units[0] = u
	} else {
		shift := main.start() - fragment.end()
		for i := range fragment.units {
			fragment.units[i].start += shift
			fragment.units[i].end += shift
			if fragment.units[i].start < 0 {
				fragment.units[i].start = 0
			}
		}
	}
	units := make([]wordUnit, 0, len(fragment.units)+len(main.units))
	units = append(units, fragment.units...)
	units = append(units, main.units...)
	return wordCluster{units: units}
}

// attachAfter folds fragment's characters and duration immediately after main.
func attachAfter(main, fragment wordCluster) wordCluster {
	duration := fragment.speechDuration()
	if duration <= 0 {
		duration = 0.2
	}
	if len(fragment.units) == 1 {
		u := fragment.units[0]
		u.start = main.end()
		u.end = u.start + duration
		fragment.units[0] = u
	} else {
		shift := main.end() - fragment.start()
		for i := range fragment.units {
			fragment.units[i].start += shift
			fragment.units[i].end += shift
		}
	}
	units := make([]wordUnit, 0, len(main.units)+len(fragment.units))
	units = append(units, main.units...)
	units = append(units, fragment.units...)
	return wordCluster{units: units}
}

func splitCluster(cluster wordCluster, maxRunes int) []Line {
	var lines []Line
	var b strings.Builder
	var curStart, curEnd float64
	curRunes := 0
	flush := func() {
		text := strings.TrimSpace(b.String())
		if text != "" {
			line := Line{Start: curStart, End: curEnd, JA: text}
			capCueDuration(&line)
			lines = append(lines, line)
		}
		b.Reset()
		curRunes = 0
		curStart, curEnd = 0, 0
	}
	for _, u := range cluster.units {
		if curRunes > 0 {
			if curRunes+u.runes > maxRunes ||
				u.start-curEnd > maxWordGapSeconds ||
				u.end-curStart > maxCueSeconds {
				flush()
			}
		}
		if curRunes == 0 {
			curStart, curEnd = u.start, u.end
		} else if u.end > curEnd {
			curEnd = u.end
		}
		b.WriteString(u.text)
		curRunes += u.runes
		if curRunes >= maxRunes/2 && endsSentence(b.String()) {
			flush()
		}
	}
	flush()
	return lines
}

func clampLineTiming(line *Line, seg Segment) {
	if line.Start < seg.Start {
		line.Start = seg.Start
	}
	if line.End > seg.End && seg.End > line.Start {
		line.End = seg.End
	}
	if line.End <= line.Start {
		line.End = line.Start + 0.3
	}
	capCueDuration(line)
}

func capCueDuration(line *Line) {
	if line.End-line.Start > maxCueSeconds {
		line.End = line.Start + maxCueSeconds
	}
}

func splitProportional(text string, start, end float64, maxRunes int) []Line {
	runes := []rune(text)
	total := len(runes)
	if total == 0 {
		return nil
	}
	parts := (total + maxRunes - 1) / maxRunes
	if parts <= 1 {
		line := Line{Start: start, End: end, JA: text}
		capCueDuration(&line)
		return []Line{line}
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
		line := Line{Start: start + per*float64(i), End: start + per*float64(i+1), JA: chunk}
		capCueDuration(&line)
		lines = append(lines, line)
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
