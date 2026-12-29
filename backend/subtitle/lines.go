package subtitle

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLineRunes is the target length for one Japanese display cue. Longer ASR
// segments are split only at real sentence or clause boundaries; a phrase
// with no boundary is kept whole rather than cut between Whisper subword
// tokens.
const MaxLineRunes = 30

const (
	// maxCueSeconds is the safety cap for how long one cue may stay on screen.
	// Whisper word timestamps can land on separate VAD chunks minutes apart, so
	// a single short phrase must never own a multi-minute display interval.
	maxCueSeconds = 8.0
	// maxCueDisplaySeconds is the split target for one sentence. A longer
	// sentence is cut at a Japanese clause boundary even when it fits the
	// character budget, because a single cue lingering for 10+ seconds is hard
	// to read.
	maxCueDisplaySeconds = 7.0
	// maxWordGapSeconds separates words into independent speech clusters. A
	// larger pause means the words were not spoken as one continuous cue, even
	// if Whisper merged them into one ASR segment.
	maxWordGapSeconds = 2.0
	// minCueSeconds is how long a cue stays on screen when the following
	// silence allows it; a dense neighbour caps it earlier.
	minCueSeconds = 1.0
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
	// A cue needs time on screen to be read. Whisper often collapses the word
	// timestamps of a short utterance ("はい", a name, a question) into a few
	// dozen milliseconds; hold such cues longer, extending only into the
	// silence that follows and never into the next cue, even when the two are
	// back to back.
	for i := range lines {
		end := lines[i].Start + minCueSeconds
		if i+1 < len(lines) {
			if next := lines[i+1].Start - 0.02; next < end {
				end = next
			}
		}
		if end > lines[i].End {
			lines[i].End = end
		}
	}
	repairContinuationChain(lines)
	return lines
}

// repairContinuationChain clears continuation markers that no longer point at
// an adjacent cue. Overlap resolution can reorder or shorten cues; a marker
// must only survive when the paired cue is still directly next to it.
func repairContinuationChain(lines []Line) {
	for i := range lines {
		if lines[i].ContinuesFromPrev && (i == 0 || !lines[i-1].ContinuesIntoNext) {
			lines[i].ContinuesFromPrev = false
		}
		if lines[i].ContinuesIntoNext && (i+1 >= len(lines) || !lines[i+1].ContinuesFromPrev) {
			lines[i].ContinuesIntoNext = false
		}
	}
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

func concatUnits(units []wordUnit) string {
	var b strings.Builder
	for _, u := range units {
		b.WriteString(u.text)
	}
	return b.String()
}

func unitsSpan(units []wordUnit) (start, end float64) {
	start, end = units[0].start, units[0].end
	for _, u := range units[1:] {
		if u.start < start {
			start = u.start
		}
		if u.end > end {
			end = u.end
		}
	}
	return start, end
}

func unitsRunes(units []wordUnit) int {
	total := 0
	for _, u := range units {
		total += u.runes
	}
	return total
}

// clauseBreakIndex returns the unit index after the last Japanese clause
// boundary inside units, or 0 when there is no usable cut. Cuts must leave at
// least four characters on both sides so tiny fragments are not created.
func clauseBreakIndex(units []wordUnit) int {
	if len(units) < 2 {
		return 0
	}
	totalRunes := unitsRunes(units)
	var b strings.Builder
	runes := 0
	best := 0
	for i, u := range units {
		if i == len(units)-1 {
			break
		}
		b.WriteString(u.text)
		runes += u.runes
		if runes < 4 || totalRunes-runes < 4 {
			continue
		}
		trimmed := strings.TrimSpace(b.String())
		if endsSentence(trimmed) || endsClauseConnective(trimmed) {
			best = i + 1
		}
	}
	return best
}

func endsClauseConnective(text string) bool {
	for _, suffix := range []string{
		"けれども", "けれど", "だけど", "けど", "から", "ので", "のに", "たら", "なら", "ても", "でも",
		"し、", "て、", "で、", "が、", "、",
	} {
		if strings.HasSuffix(text, suffix) {
			return true
		}
	}
	return false
}

// splitCluster cuts one continuous word cluster into display cues. A line is
// only emitted when it ends a sentence or exceeds maxRunes and contains a
// Japanese clause boundary; overflow without a boundary keeps accumulating so
// Whisper subword tokens are never cut apart in the middle of a phrase.
func splitCluster(cluster wordCluster, maxRunes int) []Line {
	var lines []Line
	emit := func(units []wordUnit) {
		if len(units) == 0 {
			return
		}
		text := strings.TrimSpace(concatUnits(units))
		if text == "" {
			return
		}
		start, end := unitsSpan(units)
		line := Line{Start: start, End: end, JA: text}
		capCueDuration(&line)
		if len(lines) > 0 {
			linkContinuation(&lines[len(lines)-1], &line)
		}
		lines = append(lines, line)
	}

	var buf []wordUnit
	for _, u := range cluster.units {
		buf = append(buf, u)
		text := concatUnits(buf)
		if unitsRunes(buf) >= maxRunes/2 && endsSentence(text) {
			emit(buf)
			buf = nil
			continue
		}
		if !lineOverTarget(buf, maxRunes) {
			continue
		}
		for len(buf) > 1 {
			cut := clauseBreakIndex(buf)
			if cut <= 0 || cut >= len(buf) {
				break
			}
			head := append([]wordUnit(nil), buf[:cut]...)
			tail := append([]wordUnit(nil), buf[cut:]...)
			emit(head)
			buf = tail
			if !lineOverTarget(buf, maxRunes) {
				break
			}
		}
	}
	emit(buf)
	return lines
}

// lineOverTarget reports whether a pending cue has exceeded the target length
// or display duration. Exceeding the target is only acted on when a real
// clause boundary exists inside the buffer.
func lineOverTarget(units []wordUnit, maxRunes int) bool {
	if len(units) == 0 {
		return false
	}
	start, end := unitsSpan(units)
	return unitsRunes(units) > maxRunes || end-start > maxCueSeconds
}

// linkContinuation marks two adjacent cues as fragments of one sentence when
// the earlier cue did not end with sentence-final punctuation.
func linkContinuation(prev, next *Line) {
	if endsWithSentenceTerminator(prev.JA) {
		return
	}
	prev.ContinuesIntoNext = true
	next.ContinuesFromPrev = true
}

func endsWithSentenceTerminator(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	switch last {
	case '。', '！', '？', '!', '?', '…':
		return true
	}
	return false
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

var clauseConnectiveRe = regexp.MustCompile(`(?:けれども|けれど|だけど|けど|から|ので|のに|たら|なら|ても|でも|し、|て、|で、|が、|、)`)

var bracketPairs = map[rune]rune{
	'「': '」',
	'『': '』',
	'（': '）',
	'(': ')',
	'【': '】',
	'“': '”',
}

func isBracketCloser(r rune) bool {
	for _, closer := range bracketPairs {
		if r == closer {
			return true
		}
	}
	return false
}

// bracketDepths returns the matched-bracket nesting depth before each rune.
// Unmatched opening brackets stay at depth 0 so a stray ASR 「 never blocks
// sentence or clause splitting for the rest of the turn.
func bracketDepths(runes []rune) []int {
	n := len(runes)
	delta := make([]int, n+1)
	type openBracket struct {
		closer rune
		index  int
	}
	var stack []openBracket
	for idx, ch := range runes {
		if closer, ok := bracketPairs[ch]; ok {
			stack = append(stack, openBracket{closer: closer, index: idx})
			continue
		}
		if !isBracketCloser(ch) {
			continue
		}
		for pos := len(stack) - 1; pos >= 0; pos-- {
			if stack[pos].closer == ch {
				openIdx := stack[pos].index
				stack = stack[:pos]
				delta[openIdx+1]++
				delta[idx+1]--
				break
			}
		}
	}
	depths := make([]int, n+1)
	cur := 0
	for i := 0; i <= n; i++ {
		cur += delta[i]
		depths[i] = cur
	}
	return depths
}

func isDecorationOnly(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return true
	}
	for _, r := range trimmed {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// splitJapaneseSentences splits a turn into complete sentences at top-level
// 。！？ boundaries, ignoring punctuation inside matched brackets.
func splitJapaneseSentences(text string) []string {
	src := strings.TrimSpace(text)
	if src == "" {
		return nil
	}
	runes := []rune(src)
	depths := bracketDepths(runes)
	var cuts []int
	cuts = append(cuts, 0)
	for i := 0; i < len(runes); {
		ch := runes[i]
		if strings.ContainsRune("。！？!?", ch) && depths[i+1] == 0 {
			j := i + 1
			for j < len(runes) && strings.ContainsRune("。！？!?…〜～ー」』）)”", runes[j]) {
				j++
			}
			if 0 < j && j < len(runes) {
				cuts = append(cuts, j)
			}
			i = j
			continue
		}
		i++
	}
	cuts = append(cuts, len(runes))
	out := make([]string, 0, len(cuts)-1)
	for k := 0; k < len(cuts)-1; k++ {
		part := strings.TrimSpace(string(runes[cuts[k]:cuts[k+1]]))
		if part != "" && !isDecorationOnly(part) {
			out = append(out, part)
		}
	}
	return out
}

// clauseCutCandidates returns rune positions after top-level clause connectives
// that leave at least four characters on both sides.
func clauseCutCandidates(src string) []int {
	runes := []rune(src)
	depths := bracketDepths(runes)
	total := len(runes)
	seen := make(map[int]struct{})
	for _, loc := range clauseConnectiveRe.FindAllStringIndex(src, -1) {
		end := utf8.RuneCountInString(src[:loc[1]])
		for end < total && strings.ContainsRune("、，,", runes[end]) {
			end++
		}
		if end < 4 || end > total-4 || depths[end] != 0 {
			continue
		}
		seen[end] = struct{}{}
	}
	out := make([]int, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Ints(out)
	return out
}

// forceSplitPiece bounds an unpunctuated run to maxRunes per piece, preferring
// whitespace, punctuation, or a hiragana-to-kanji transition near the end.
func forceSplitPiece(text string, maxRunes int) []string {
	remaining := []rune(strings.TrimSpace(text))
	var out []string
	for len(remaining) > maxRunes {
		lo := maxRunes - 4
		if lo < 1 {
			lo = 1
		}
		hi := maxRunes
		if hi > len(remaining)-1 {
			hi = len(remaining) - 1
		}
		cut := 0
		for idx := hi; idx >= lo; idx-- {
			prev := remaining[idx-1]
			next := remaining[idx]
			soft := unicode.IsSpace(prev) || strings.ContainsRune("、。！？!?…・,.;:", prev)
			scriptChange := isHiragana(prev) && !isHiragana(next) && !strings.ContainsRune("。！？!?…〜～ー」』）)”", next)
			if soft || scriptChange {
				cut = idx
				break
			}
		}
		if cut == 0 {
			// No safe boundary near the limit: keep the whole run rather than
			// guessing a cut between characters.
			break
		}
		if head := strings.TrimSpace(string(remaining[:cut])); head != "" {
			out = append(out, head)
		}
		remaining = []rune(strings.TrimSpace(string(remaining[cut:])))
	}
	if len(remaining) > 0 {
		out = append(out, strings.TrimSpace(string(remaining)))
	}
	return out
}

func isHiragana(r rune) bool {
	return r >= '\u3041' && r <= '\u3096'
}

// splitLongJapaneseSentence splits an overlong single sentence at safe Japanese
// clause boundaries, picking cuts near equal-length milestones.
func splitLongJapaneseSentence(text string, durationS float64, maxChars int, maxDisplayS float64) []string {
	src := strings.TrimSpace(text)
	if src == "" {
		return nil
	}
	runeLen := utf8.RuneCountInString(src)
	if runeLen <= maxChars && durationS <= maxDisplayS {
		return []string{src}
	}
	charChunks := max(1, (runeLen+maxChars-1)/maxChars)
	durChunks := 1
	if maxDisplayS > 0 {
		durChunks = max(1, int(math.Ceil(durationS/maxDisplayS)))
	}
	targetParts := max(charChunks, durChunks)
	if targetParts <= 1 {
		return forceSplitPiece(src, maxChars)
	}
	cands := clauseCutCandidates(src)
	if len(cands) == 0 {
		return forceSplitPiece(src, maxChars)
	}
	idealStep := float64(runeLen) / float64(targetParts)
	var chosen []int
	lastCut := 0
	for k := 1; k < targetParts; k++ {
		goal := idealStep * float64(k)
		best := -1
		bestDist := math.Inf(1)
		for _, c := range cands {
			if c < lastCut+5 || runeLen-c < 5 {
				continue
			}
			if dist := math.Abs(float64(c) - goal); dist < bestDist {
				bestDist = dist
				best = c
			}
		}
		if best < 0 {
			break
		}
		if best-lastCut > int(float64(maxChars)*1.6) {
			earlier := -1
			for _, c := range cands {
				if c >= lastCut+5 && c-lastCut <= int(float64(maxChars)*1.25) && runeLen-c >= 5 {
					if c > earlier {
						earlier = c
					}
				}
			}
			if earlier > 0 {
				best = earlier
			}
		}
		chosen = append(chosen, best)
		lastCut = best
	}
	if len(chosen) == 0 {
		return forceSplitPiece(src, maxChars)
	}
	runes := []rune(src)
	points := append([]int{0}, chosen...)
	points = append(points, len(runes))
	var bounded []string
	for i := 0; i < len(points)-1; i++ {
		part := strings.TrimSpace(string(runes[points[i]:points[i+1]]))
		if part == "" {
			continue
		}
		bounded = append(bounded, forceSplitPiece(part, maxChars)...)
	}
	return bounded
}

func charTimingWeight(r rune) float64 {
	switch r {
	case '。', '！', '？', '!', '?':
		return 2.6
	case '、', '，':
		return 1.6
	case '…':
		return 1.5
	}
	if unicode.IsSpace(r) {
		return 0.4
	}
	if r < 128 {
		return 0.6
	}
	return 1.0
}

// allocateProportionalSpans divides a duration among text pieces by character
// weight (sentence-final punctuation pauses longer than ordinary kana) rather
// than splitting the time evenly.
func allocateProportionalSpans(parts []string, start, end float64) [][2]float64 {
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 {
		return [][2]float64{{start, end}}
	}
	totalDur := end - start
	if minDur := 0.05 * float64(len(parts)); totalDur < minDur {
		totalDur = minDur
	}
	weights := make([]float64, len(parts))
	sum := 0.0
	for i, part := range parts {
		w := 0.0
		for _, r := range part {
			w += charTimingWeight(r)
		}
		if w < 1 {
			w = 1
		}
		weights[i] = w
		sum += w
	}
	spans := make([][2]float64, len(parts))
	cursor := start
	for i, w := range weights {
		var next float64
		if i == len(parts)-1 {
			next = math.Max(cursor+0.05, end)
		} else {
			next = cursor + totalDur*(w/sum)
		}
		spans[i] = [2]float64{round4(cursor), round4(next)}
		cursor = next
	}
	return spans
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// splitProportional splits wordless ASR text into sentences first, then long
// sentences into clauses, allocating time by character weight. Clauses from the
// same sentence are flagged as continuations for the translator.
func splitProportional(text string, start, end float64, maxRunes int) []Line {
	sentences := splitJapaneseSentences(text)
	if len(sentences) == 0 {
		sentences = []string{text}
	}
	sentSpans := allocateProportionalSpans(sentences, start, end)
	var lines []Line
	for si, sentence := range sentences {
		span := sentSpans[si]
		clauses := splitLongJapaneseSentence(sentence, span[1]-span[0], maxRunes, maxCueDisplaySeconds)
		if len(clauses) == 0 {
			continue
		}
		clauseSpans := allocateProportionalSpans(clauses, span[0], span[1])
		group := make([]Line, 0, len(clauses))
		for ci, clause := range clauses {
			line := Line{Start: clauseSpans[ci][0], End: clauseSpans[ci][1], JA: clause}
			capCueDuration(&line)
			group = append(group, line)
		}
		for i := 1; i < len(group); i++ {
			group[i-1].ContinuesIntoNext = true
			group[i].ContinuesFromPrev = true
		}
		lines = append(lines, group...)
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
