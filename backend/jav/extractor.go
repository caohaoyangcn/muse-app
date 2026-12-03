package jav

import (
	"path/filepath"
	"regexp"
	"strings"
)

// The trailing `(?:[^0-9a-z]|$)` is what keeps a part marker from being read
// out of a longer token: "ABC-123-4K" and "ABC-123 1080p" carry no part, while
// "ABC-123-1" and "ABC-123_2" do. Go's regexp (RE2) has no lookahead, so the
// boundary character is captured instead — it can never be a letter, and every
// code candidate starts with one, so no later candidate is swallowed by it.
//
// A part is either a bare number ("abc-123-2") or a single letter
// ("abc-123-A", "abc-123A"). The letter branch is what keeps an A/B/C episode
// set from looking like two copies of one work; a longer token ("-hd",
// "-uncensored") fails the boundary and stays part of the name.
var codePattern = regexp.MustCompile(`(?i)([a-z]{2,6})[-_ ]?([0-9]{2,5})(?:[-_. ]+([0-9]{1,3})([^0-9a-z]|$)|[-_. ]*([a-z])([^0-9a-z]|$))?`)
var fc2CodePattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])FC2(?:[-_ ]?PPV)?(?:[-_ ]*|\)\()([0-9]{6,10})(?:[-_. ]+([0-9]{1,3})([^0-9a-z]|$)|[-_. ]*([a-z])([^0-9a-z]|$))?`)
var fc2MarkerPattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])FC2(?:[-_ ]?PPV)?(?:\b|[-_ ])`)

var ignoredPrefixes = map[string]struct{}{
	"VIDEO": {}, "MOVIE": {}, "SAMPLE": {}, "HOLIDAY": {}, "SEASON": {},
	"EPISODE": {}, "RESOLUTION": {}, "PART": {}, "DISC": {}, "VOL": {},
}

// NameCode is one 番号 candidate found in a file name, plus the part marker the
// name attaches to it.
//
// Part is the 上下集 marker written right after the code: a bare number
// ("ABC-123-1.mp4", "ABC-123_2.mp4" → "1", "2") or a single letter
// ("ABC-123-A.mp4", "ABC-123A.mp4" → "A"). It is what keeps episodes apart from
// duplicate copies — two files sharing a code but carrying different parts are
// two works, not the same work twice.
type NameCode struct {
	Code string
	Part string
}

// ExtractNameCodes returns stable, de-duplicated 番号 candidates from a file
// name, in the order the scraper tries them, each with its part marker. A
// candidate only takes a part marker when that marker is not itself part of a
// longer token, so "IPX-633 1080p" and "ABC-123-4K" have none.
//
// The marker may be a bare number ("abc-123-1", "abc-123_2") or a single letter
// ("abc-123-A", "abc-123A"). Textual markers like "abc-123 part1" are
// deliberately left alone: reading a part where there is none splits one work
// into phantom episodes and hides a real duplicate forever, while the opposite
// mistake is visible and one click to dismiss.
func ExtractNameCodes(fileName string) []NameCode {
	base := strings.TrimSuffix(filepath.Base(fileName), filepath.Ext(fileName))
	if fc2Match := fc2CodePattern.FindStringSubmatchIndex(base); fc2Match != nil {
		number := strings.TrimLeft(base[fc2Match[2]:fc2Match[3]], "0")
		if number == "" {
			number = "0"
		}
		if len(number) >= 6 && len(number) <= 7 {
			return []NameCode{{Code: "FC2-" + number, Part: partFromMatch(base, fc2Match, 4)}}
		}
	}
	if fc2MarkerPattern.MatchString(base) {
		return []NameCode{}
	}
	matches := codePattern.FindAllStringSubmatchIndex(base, -1)
	seen := make(map[string]struct{}, len(matches))
	out := make([]NameCode, 0, len(matches))
	for _, m := range matches {
		prefix := strings.ToUpper(base[m[2]:m[3]])
		if _, ignored := ignoredPrefixes[prefix]; ignored {
			continue
		}
		number := base[m[4]:m[5]]
		if len(number) >= 4 {
			number = strings.TrimLeft(number, "0")
			if number == "" {
				number = "0"
			}
		}
		candidate := NameCode{
			Code: strings.ToUpper(prefix + "-" + number),
			Part: partFromMatch(base, m, 6),
		}
		key := candidate.Code + "\x00" + candidate.Part
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			out = append(out, candidate)
		}
	}
	return out
}

// partFromMatch reads the part marker captured by codePattern/fc2CodePattern.
// numericAt is the first index of the numeric part group; the letter group
// follows the numeric one and its boundary, four slots later. Only one of the
// two alternatives can match for a given candidate.
func partFromMatch(base string, m []int, numericAt int) string {
	if m[numericAt] >= 0 {
		return partValue(base, m[numericAt], m[numericAt+1], m[numericAt+2], m[numericAt+3], false)
	}
	letterAt := numericAt + 4
	if letterAt+3 < len(m) && m[letterAt] >= 0 {
		return partValue(base, m[letterAt], m[letterAt+1], m[letterAt+2], m[letterAt+3], true)
	}
	return ""
}

// partValue applies the boundary rules to one captured marker. start/end
// delimit the marker itself and boundaryStart/boundaryEnd the character that
// followed it. A marker followed by "." and another digit is rejected:
// "abc-123 5.1ch.mkv" names an audio layout, not episode 5, and treating it as
// one would split a work's copies into phantom episodes.
func partValue(base string, start, end, boundaryStart, boundaryEnd int, letter bool) string {
	if start < 0 || boundaryStart < 0 {
		return ""
	}
	if boundaryEnd-boundaryStart == 1 && base[boundaryStart] == '.' && boundaryEnd < len(base) && isASCIIDigit(base[boundaryEnd]) {
		return ""
	}
	part := base[start:end]
	if letter {
		return strings.ToUpper(part)
	}
	return normalizePart(part)
}

func isASCIIDigit(c byte) bool { return c >= '0' && c <= '9' }

// ExtractCodes returns stable, de-duplicated code candidates from a file name.
func ExtractCodes(fileName string) []string {
	candidates := ExtractNameCodes(fileName)
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		out = append(out, candidate.Code)
	}
	return out
}

// normalizePart canonicalises a captured part marker so "01" and "1" name the
// same episode.
func normalizePart(part string) string {
	if part == "" {
		return ""
	}
	trimmed := strings.TrimLeft(part, "0")
	if trimmed == "" {
		return "0"
	}
	return trimmed
}
