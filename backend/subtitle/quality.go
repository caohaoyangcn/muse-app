package subtitle

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Translation quality checks run after every translate batch. They catch the
// failures that are otherwise invisible in the SRT: an empty translation, the
// model copying the Japanese source, or leaving kana inside a Chinese line.

// kanaRe matches fullwidth hiragana/katakana and halfwidth katakana but not
// the middle dot ・ or the prolonged sound mark ー (which can appear in
// legitimate loanword punctuation).
var kanaRe = regexp.MustCompile(`[\x{3041}-\x{3096}\x{309D}-\x{309F}\x{30A1}-\x{30FA}\x{30FD}-\x{30FF}\x{FF66}-\x{FF9F}]`)

// latinRe catches short verbatim copies such as ASR noise "You" that have no
// kana and are too short for the generic rune-count threshold.
var latinRe = regexp.MustCompile(`[A-Za-z]`)

// compareStripRe drops punctuation, symbols, and whitespace before comparing
// source and translation for an untranslated echo.
var compareStripRe = regexp.MustCompile(`[\s\p{P}\p{S}_]+`)

// isSourceEcho reports whether the "translation" is just the Japanese line
// copied back. Shared short kanji nouns such as 先生 / 部長 can validly match
// in Chinese; any kana, Latin word or longer identical string indicates an
// echo.
func isSourceEcho(ja, zh string) bool {
	src := compareStripRe.ReplaceAllString(ja, "")
	dst := compareStripRe.ReplaceAllString(zh, "")
	if src == "" || dst == "" || src != dst {
		return false
	}
	if utf8.RuneCountInString(src) < 2 {
		return false
	}
	return kanaRe.MatchString(src) || latinRe.MatchString(src) || utf8.RuneCountInString(src) >= 5
}

// hasResidualKana reports kana left in a Chinese translation; no Chinese
// subtitle should contain them.
func hasResidualKana(zh string) bool {
	return kanaRe.MatchString(zh)
}

// cueTranslationIssue returns a short label when a translated line still has a
// problem, or "" when it looks acceptable. missing covers lines whose reply
// was empty even if the fallback Japanese happens to look like Chinese.
func cueTranslationIssue(ja, zh string, missing bool) string {
	if strings.TrimSpace(zh) == "" || missing {
		return "empty"
	}
	if isSourceEcho(ja, zh) {
		return "echo"
	}
	if hasResidualKana(zh) {
		return "kana"
	}
	return ""
}

// acceptRepair rejects repair candidates that are worse than what they would
// replace: an untranslated echo is never accepted, and a clean line is never
// overwritten with one that reintroduces kana.
func acceptRepair(ja, prev, cand string) bool {
	cand = cleanSubtitleField(cand)
	if cand == "" {
		return false
	}
	if isSourceEcho(ja, cand) {
		return false
	}
	if hasResidualKana(cand) && !hasResidualKana(prev) {
		return false
	}
	return true
}
