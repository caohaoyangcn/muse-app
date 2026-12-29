package subtitle

import (
	"regexp"
	"strings"
	"unicode"
)

// Chinese subtitle typography adapted from the Netflix Chinese Timed Text
// Style Guide rules: normalise full-width digits and punctuation, drop inline
// commas/periods, then wrap a long line at the cheapest balanced break so a
// line never starts with closing punctuation or splits an ASCII word/number.
const (
	zhLineMaxUnits       = 16.0
	asciiAlnumWeight     = 0.55
	asciiOtherWeight     = 0.35
	zhLineOverflowWeight = 100.0
)

const (
	zhBreakAfterFree = "！？…”’）】》〉」』"
	zhBreakBeforeBad = "！？…、”’）】》〉」』ー～—"
	zhBreakAfterBad  = "“‘「『（【《〈("
	zhBreakAfterBan  = "、"
)

var (
	markupTagRe        = regexp.MustCompile(`(?i)</?\s*(?:i|b|u|em|strong|font)(?:\s[^>]*)?>|\{\\[^}]*\}`)
	zhEllipsisSourceRe = regexp.MustCompile(`(?:[…⋯‥]|\.{3,}|。{2,}|・{3,}|·{3,})+`)
	zhTerminalComboRe  = regexp.MustCompile(`[？！]{2,}`)
	zhTrailingCommaRe  = regexp.MustCompile(`、+$`)
	zhSpaceRunRe       = regexp.MustCompile(`[ \t　]+`)
	zhHalfwidthQuoteRe = regexp.MustCompile(`"([^"\n]*)"`)
)

// formatChineseCue turns one translated cue into display text: normalised
// punctuation plus at most two balanced lines. Dual-speaker dialogue lines
// (starting with an em dash) are kept as two intact lines.
func formatChineseCue(text string) string {
	raw := strings.TrimSpace(strings.ReplaceAll(stripContinuationMarkers(text), `\n`, "\n"))
	if raw == "" {
		return ""
	}
	rawLines := splitNonEmptyLines(raw)
	if len(rawLines) == 2 && startsWithDialogueDash(rawLines[0]) && startsWithDialogueDash(rawLines[1]) {
		formatted := make([]string, 0, 2)
		for _, line := range rawLines {
			if norm := normalizeZHSubtitleText(line); norm != "" {
				formatted = append(formatted, norm)
			}
		}
		return strings.Join(formatted, "\n")
	}
	return wrapZHSubtitleText(normalizeZHSubtitleText(raw))
}

func splitNonEmptyLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func startsWithDialogueDash(line string) bool {
	for _, dash := range []string{"—", "―", "-"} {
		if strings.HasPrefix(line, dash) {
			return true
		}
	}
	return false
}

// normalizeZHSubtitleText removes markup, converts full-width digits, unifies
// ellipses and terminal marks, replaces comma/period with a space (Netflix
// Chinese style), and converts paired half-width quotes.
func normalizeZHSubtitleText(text string) string {
	normalized := markupTagRe.ReplaceAllString(text, "")
	normalized = convertFullwidthDigits(normalized)
	normalized = zhEllipsisSourceRe.ReplaceAllString(normalized, "…")
	normalized = strings.ReplaceAll(normalized, "?", "？")
	normalized = strings.ReplaceAll(normalized, "!", "！")
	normalized = zhTerminalComboRe.ReplaceAllStringFunc(normalized, func(m string) string {
		for _, r := range m {
			return string(r)
		}
		return ""
	})
	normalized = replaceChineseCommasAndPeriods(normalized)
	normalized = zhHalfwidthQuoteRe.ReplaceAllString(normalized, "“$1”")
	normalized = strings.ReplaceAll(normalized, `\n`, "\n")
	rawLines := strings.Split(normalized, "\n")
	out := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		cleaned := zhSpaceRunRe.ReplaceAllString(line, " ")
		cleaned = strings.TrimSpace(cleaned)
		cleaned = strings.TrimSpace(zhTrailingCommaRe.ReplaceAllString(cleaned, ""))
		if cleaned != "" {
			out = append(out, cleaned)
		}
	}
	return strings.Join(out, "\n")
}

func convertFullwidthDigits(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r >= '０' && r <= '９' {
			b.WriteByte(byte('0' + (r - '０')))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// replaceChineseCommasAndPeriods replaces ，。 with spaces and ASCII commas
// unless the comma sits between two digits (e.g. 1,000).
func replaceChineseCommasAndPeriods(text string) string {
	runes := []rune(text)
	var b strings.Builder
	for i, r := range runes {
		switch r {
		case '，', '。':
			b.WriteRune(' ')
		case ',':
			prevDigit := i > 0 && runes[i-1] >= '0' && runes[i-1] <= '9'
			nextDigit := i+1 < len(runes) && runes[i+1] >= '0' && runes[i+1] <= '9'
			if prevDigit && nextDigit {
				b.WriteRune(r)
			} else {
				b.WriteRune(' ')
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func zhRune(s string, r rune) bool {
	return strings.ContainsRune(s, r)
}

func zhBreakCost(runes []rune, pos int) float64 {
	prev := runes[pos-1]
	next := runes[pos]
	if zhRune(zhBreakBeforeBad, next) || zhRune(zhBreakAfterBad, prev) {
		return 4.0
	}
	if isASCIIAlnum(prev) && isASCIIAlnum(next) {
		return 6.0
	}
	if zhRune(zhBreakAfterBan, prev) {
		return 4.0
	}
	if zhRune(zhBreakAfterFree, prev) || unicode.IsSpace(prev) {
		return 0.0
	}
	return 1.0
}

func isASCIIAlnum(r rune) bool {
	return r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

func zhDisplayWeight(r rune) float64 {
	if r < 128 {
		if isASCIIAlnum(r) {
			return asciiAlnumWeight
		}
		return asciiOtherWeight
	}
	return 1.0
}

// wrapZHSubtitleText breaks a long Chinese line into at most two balanced
// lines of ~16 full-width units each.
func wrapZHSubtitleText(text string) string {
	flat := zhSpaceRunRe.ReplaceAllString(strings.ReplaceAll(text, "\n", " "), " ")
	flat = strings.TrimSpace(flat)
	if flat == "" {
		return ""
	}
	runes := []rune(flat)
	weights := make([]float64, len(runes))
	totalUnits := 0.0
	for i, r := range runes {
		w := zhDisplayWeight(r)
		weights[i] = w
		totalUnits += w
	}
	if totalUnits <= zhLineMaxUnits {
		return flat
	}
	bestPos := -1
	bestCost := 1e18
	prefixUnits := 0.0
	for pos := 1; pos < len(runes); pos++ {
		leftW := weights[pos-1]
		prefixUnits += leftW
		topUnits := prefixUnits
		if unicode.IsSpace(runes[pos-1]) {
			topUnits -= leftW
		}
		botUnits := totalUnits - prefixUnits
		if unicode.IsSpace(runes[pos]) {
			botUnits -= weights[pos]
		}
		cost := zhBreakCost(runes, pos)
		if topUnits > botUnits {
			cost += (topUnits - botUnits) * 0.6
		} else {
			cost += (botUnits - topUnits) * 0.15
		}
		if topUnits <= 2.0 || botUnits <= 2.0 {
			cost += 8.0
		}
		if topUnits > zhLineMaxUnits {
			cost += (topUnits - zhLineMaxUnits) * zhLineOverflowWeight
		}
		if botUnits > zhLineMaxUnits {
			cost += (botUnits - zhLineMaxUnits) * zhLineOverflowWeight
		}
		if cost < bestCost {
			bestCost = cost
			bestPos = pos
		}
	}
	if bestPos <= 0 {
		return flat
	}
	top := strings.TrimSpace(zhTrailingCommaRe.ReplaceAllString(strings.TrimSpace(string(runes[:bestPos])), ""))
	bottom := strings.TrimSpace(string(runes[bestPos:]))
	if top == "" || bottom == "" {
		return flat
	}
	return top + "\n" + bottom
}
