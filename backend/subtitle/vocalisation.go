package subtitle

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Deterministic filtering of standalone vocalisation cues (moans, gasps,
// backchannel うん/え) that faster-whisper transcribes as real lines. This is a
// Go port of jav-sub's vocalisation filter: strict positive token matching
// instead of a broad kana set, because a naive character filter would also
// discard genuine dialogue such as はい, いい, あーいい, おい, うーん, へー and
// ？ questions.

const (
	// maxVocalisationTokenLen keeps matching linear-time on unpunctuated runs.
	maxVocalisationTokenLen = 24
	// maxVocalisationRunGapSeconds bridges 5–7s pauses inside long moan chains
	// without merging unrelated scenes; jav-sub measured the drop-rate curve
	// plateauing at 8s.
	maxVocalisationRunGapSeconds = 8.0
	// minMixedVocalisationRunCues drops a run containing an explicit moan once
	// it spans this many cues.
	minMixedVocalisationRunCues = 3
	// A single cue with this many repeated moan tokens, or a pair of cues with
	// minPairCueRepeatTokens tokens between them, is also moan spam.
	minSingleCueRepeatTokens = 3
	minPairCueRepeatTokens   = 4
	// minPureBackchannelRunCues: jav-sub drops a pure うん/え run at 4 cues but
	// only after proving same-speaker continuity via diarization. We have no
	// speaker labels, so a stricter threshold is the only guard.
	minPureBackchannelRunCues = 5
	// questionAnswerGuardGapSeconds protects the first standalone うん starting
	// this close after a question: it is an affirmative answer, not spam.
	questionAnswerGuardGapSeconds = 3.5
	// Dense-window tuning: a ±30s window around a surviving isolated moan_core
	// cue drops it when the neighbourhood is already mostly dropped moans, or
	// when explicit moans are dense enough (count and share of the window).
	denseWindowHalfSeconds      = 30.0
	denseWindowMinDroppedCues   = 3
	denseWindowMinExplicitMoans = 4
	denseWindowMinExplicitRatio = 0.25
)

// vocalisationClass labels one cue for the filter. question and other are
// always protected.
type vocalisationClass string

const (
	vocQuestion vocalisationClass = "question"
	vocMoanCore vocalisationClass = "moan_core"
	vocMoanO    vocalisationClass = "moan_o"
	vocUn       vocalisationClass = "un"
	vocE        vocalisationClass = "e"
	vocOther    vocalisationClass = "other"
)

func (c vocalisationClass) runEligible() bool {
	return c == vocMoanCore || c == vocMoanO || c == vocUn || c == vocE
}

func (c vocalisationClass) explicitMoan() bool {
	return c == vocMoanCore || c == vocMoanO
}

var (
	vocalisationQuestionRe = regexp.MustCompile(`[？?]`)
	// Elongation marks normalize to ー before token splitting so う〜ん becomes
	// the protected hesitation うーん and あ〜ん becomes the matched あーん.
	vocalisationElongationRe = regexp.MustCompile(`[〜～~]`)
	vocalisationTokenSplitRe = regexp.MustCompile(
		`[\s。、，,！？!?.…・♡♥♪♫♬♩☆「」『』（）()\[\]【】\-—―]+`)

	// Laughter stays even next to moans: はは, ふふ, あはは, えへへ, うふふ.
	vocalisationLaughTokenRe = regexp.MustCompile(
		`^(?:ふ{2,}っ*|は{2,}っ*|あは{2,}っ*|えへ{2,}っ*|うふ{2,}っ*)$`)
	// うん/おん variants. Elongated hesitation (うーん, おーん) does not match
	// because ー sits between the vowel and ん.
	vocalisationBackchannelUnRe = regexp.MustCompile(`^(?:[うぅ]+ん+|[おぉ]+ん+)ー*っ*$`)
	vocalisationBackchannelERe  = regexp.MustCompile(`^[えぇ]+ー*っ*$`)
	// Explicit moans and gasps. Bare は/ふ are accepted because ASR transcribes
	// rapid panting as a single は; は？/ふ？ are question-protected and はは/
	// ふふ laughter-protected. Deliberately excluded: はい, いい, おい, おう,
	// へー, いえいえ, いや, やだ and truncated climax いっ/イッ.
	vocalisationMoanCoreTokenRe = regexp.MustCompile(`^(?:[あぁ]+ー*っ*|[うぅ]+ー*っ*|ん+[あぁうぅおぉー]*っ*|は[あぁー]*っ*|ふ[あぁうぅえぇー]*っ*|ひ[いぃゃぁー]+っ*|ひっ+|[あぁ]+ー*ん+ー*っ*|[おぉ]+ほ[おぉー]*っ*)$`)
	// Same-vowel glottal-stop repetitions written without separators, e.g.
	// あっあー or はぁはぁ; the cross-vowel あう ("meet") does not match.
	vocalisationMoanCoreRedupRe = regexp.MustCompile(`^(?:(?:[あぁ]+ー*っ)+[あぁ]+ー*っ*|(?:[うぅ]+ー*っ)+[うぅ]+ー*っ*|(?:は[あぁー]+){2,4}っ*|(?:ふ[あぁうぅー]+){2,4}っ*)$`)
	// Run-only soft gasps; never dropped when isolated. Only single い/ぃ, never
	// いい/いー/いっ/イッ.
	vocalisationMoanOTokenRe = regexp.MustCompile(`^(?:[おぉ]+ー*っ*|[やゃ][ぁー]*っ*|ひょっ|[いぃ])$`)
)

// normalizeVocalisationText prepares a matching-only copy: katakana folds to
// hiragana and elongation marks become ー. The emitted cue text is never
// modified.
func normalizeVocalisationText(text string) string {
	text = vocalisationElongationRe.ReplaceAllString(text, "ー")
	runes := []rune(text)
	for i, r := range runes {
		if r >= 0x30A1 && r <= 0x30F6 {
			runes[i] = r - 0x60
		}
	}
	return string(runes)
}

// classifyVocalisationToken labels one split token. Order matters: guards
// (negative ううん, laughter) run before the backchannel and moan patterns.
func classifyVocalisationToken(token string) vocalisationClass {
	if token == "" || utf8.RuneCountInString(token) > maxVocalisationTokenLen {
		return vocOther
	}
	if token == "ううん" { // negative answer
		return vocOther
	}
	if vocalisationLaughTokenRe.MatchString(token) {
		return vocOther
	}
	if vocalisationBackchannelUnRe.MatchString(token) {
		return vocUn
	}
	if vocalisationBackchannelERe.MatchString(token) {
		return vocE
	}
	if vocalisationMoanCoreTokenRe.MatchString(token) || vocalisationMoanCoreRedupRe.MatchString(token) {
		return vocMoanCore
	}
	if vocalisationMoanOTokenRe.MatchString(token) {
		return vocMoanO
	}
	return vocOther
}

// classifyVocalisationText labels a whole cue. Any protected token keeps the
// entire cue; otherwise the priority is moan_core > moan_o > pure un > pure e.
func classifyVocalisationText(text string) (vocalisationClass, int) {
	text = strings.TrimSpace(text)
	if text == "" {
		return vocOther, 0
	}
	if vocalisationQuestionRe.MatchString(text) {
		return vocQuestion, 0
	}
	var tokens []string
	for _, part := range vocalisationTokenSplitRe.Split(normalizeVocalisationText(text), -1) {
		if part != "" {
			tokens = append(tokens, part)
		}
	}
	if len(tokens) == 0 {
		return vocOther, 0
	}
	anyCore, anyO := false, false
	allUn, allE := true, true
	for _, tok := range tokens {
		switch classifyVocalisationToken(tok) {
		case vocOther:
			return vocOther, len(tokens)
		case vocMoanCore:
			anyCore, allUn, allE = true, false, false
		case vocMoanO:
			anyO, allUn, allE = true, false, false
		case vocUn:
			allE = false
		case vocE:
			allUn = false
		}
	}
	switch {
	case anyCore:
		return vocMoanCore, len(tokens)
	case anyO:
		return vocMoanO, len(tokens)
	case allUn:
		return vocUn, len(tokens)
	case allE:
		return vocE, len(tokens)
	}
	return vocOther, len(tokens)
}

// FilterVocalisations drops standalone moan and backchannel cues with two
// passes: gap-bounded runs first, then a ±30s density window over the
// survivors. Cue order is preserved, and split-sentence fragments (continuation
// markers) are never dropped. It returns the kept lines and the dropped count.
func FilterVocalisations(lines []Line) ([]Line, int) {
	if len(lines) == 0 {
		return lines, 0
	}
	labels := make([]vocalisationClass, len(lines))
	tokenCounts := make([]int, len(lines))
	for i := range lines {
		if lines[i].ContinuesFromPrev || lines[i].ContinuesIntoNext {
			labels[i] = vocOther
			continue
		}
		labels[i], tokenCounts[i] = classifyVocalisationText(lines[i].JA)
	}

	// Chronological traversal so overlapping cues cannot create negative gaps.
	order := make([]int, len(lines))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ia, ib := order[a], order[b]
		if lines[ia].Start != lines[ib].Start {
			return lines[ia].Start < lines[ib].Start
		}
		return lines[ia].End < lines[ib].End
	})

	// Pass 1: partition into gap-bounded runs and drop qualifying ones.
	runDropped := make(map[int]bool, len(lines))
	var run []int
	flushRun := func() {
		dropVocalisationRun(run, labels, tokenCounts, runDropped)
		run = nil
	}
	var lastQEnd *float64
	for _, idx := range order {
		if !labels[idx].runEligible() {
			flushRun()
			if labels[idx] == vocQuestion {
				end := lines[idx].End
				lastQEnd = &end
			} else {
				lastQEnd = nil
			}
			continue
		}
		// A standalone うん answering a recent question stays.
		if labels[idx] == vocUn && lastQEnd != nil && lines[idx].Start-*lastQEnd <= questionAnswerGuardGapSeconds {
			flushRun()
			lastQEnd = nil
			continue
		}
		if len(run) > 0 && lines[idx].Start-lines[run[len(run)-1]].End > maxVocalisationRunGapSeconds {
			flushRun()
		}
		run = append(run, idx)
	}
	flushRun()

	// Pass 2: a surviving isolated moan_core cue is dropped when its ±30s
	// neighbourhood is already mostly dropped moans or dense with explicit ones.
	dropped := make(map[int]bool, len(runDropped))
	for idx := range runDropped {
		dropped[idx] = true
	}
	lo, hi := 0, 0
	winExplicit, winDropped := 0, 0
	countIn := func(idx int, sign int) {
		if labels[idx].explicitMoan() {
			winExplicit += sign
		}
		if runDropped[idx] {
			winDropped += sign
		}
	}
	for pos := 0; pos < len(order); pos++ {
		idx := order[pos]
		center := lines[idx].Start
		for hi < len(order) && lines[order[hi]].Start <= center+denseWindowHalfSeconds {
			countIn(order[hi], 1)
			hi++
		}
		for lo < hi && lines[order[lo]].Start < center-denseWindowHalfSeconds {
			countIn(order[lo], -1)
			lo++
		}
		if dropped[idx] || labels[idx] != vocMoanCore {
			continue
		}
		winTotal := hi - lo
		if winDropped >= denseWindowMinDroppedCues ||
			(winExplicit >= denseWindowMinExplicitMoans &&
				float64(winExplicit)/float64(max(winTotal, 1)) >= denseWindowMinExplicitRatio) {
			dropped[idx] = true
		}
	}

	if len(dropped) == 0 {
		return lines, 0
	}
	kept := make([]Line, 0, len(lines)-len(dropped))
	for i := range lines {
		if !dropped[i] {
			kept = append(kept, lines[i])
		}
	}
	return kept, len(dropped)
}

// dropVocalisationRun applies the pass-1 thresholds to one gap-bounded run.
func dropVocalisationRun(run []int, labels []vocalisationClass, tokenCounts []int, dropped map[int]bool) {
	if len(run) == 0 {
		return
	}
	hasExplicit := false
	allUn, allE := true, true
	totalTokens := 0
	for _, idx := range run {
		if labels[idx].explicitMoan() {
			hasExplicit = true
		}
		totalTokens += tokenCounts[idx]
		if labels[idx] != vocUn {
			allUn = false
		}
		if labels[idx] != vocE {
			allE = false
		}
	}
	dropAll := false
	switch {
	case hasExplicit && (len(run) >= minMixedVocalisationRunCues ||
		(len(run) == 1 && totalTokens >= minSingleCueRepeatTokens) ||
		(len(run) == 2 && totalTokens >= minPairCueRepeatTokens)):
		dropAll = true
	case allUn && len(run) >= minPureBackchannelRunCues:
		dropAll = true
	case allE && len(run) >= minPureBackchannelRunCues:
		dropAll = true
	}
	if dropAll {
		for _, idx := range run {
			dropped[idx] = true
		}
	}
}
