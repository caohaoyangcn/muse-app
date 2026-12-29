package subtitle

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFormatChineseCueWrapsLongLineIntoTwoBalancedLines(t *testing.T) {
	got := formatChineseCue("今天天气非常好我们一起去公园散步然后吃晚饭吧")
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("long Chinese cue was not wrapped into two lines: %q", got)
	}
	for i, line := range lines {
		if n := utf8.RuneCountInString(line); n > int(zhLineMaxUnits) {
			t.Fatalf("line %d has %d runes (max %v): %q", i, n, zhLineMaxUnits, line)
		}
		if strings.HasPrefix(line, "，") || strings.HasPrefix(line, "。") || strings.HasPrefix(line, "？") || strings.HasPrefix(line, "、") {
			t.Fatalf("line %d starts with punctuation: %q", i, line)
		}
	}
	if joined := strings.Join(lines, ""); joined != "今天天气非常好我们一起去公园散步然后吃晚饭吧" {
		t.Fatalf("wrapping changed the text: %q", joined)
	}
}

func TestFormatChineseCueNormalizesPunctuationAndDigits(t *testing.T) {
	got := formatChineseCue("你好，世界。这是１２３４５？！")
	if strings.Contains(got, "，") {
		t.Fatalf("Chinese comma was not normalized: %q", got)
	}
	if !strings.Contains(got, "12345") {
		t.Fatalf("full-width digits were not converted: %q", got)
	}
	if strings.Contains(got, "。") {
		t.Fatalf("Chinese period was not removed: %q", got)
	}
	if !strings.Contains(got, "？") || strings.Contains(got, "！") {
		t.Fatalf("terminal marks were not normalized: %q", got)
	}
}

func TestFormatChineseCueKeepsASCIITokenTogether(t *testing.T) {
	got := wrapZHSubtitleText("请务必记住ABCDEFGHIJKLMNOP这个非常重要的单词")
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("expected two wrapped lines, got %q", got)
	}
	for _, line := range lines {
		if strings.Contains(line, "ABC") && !strings.Contains(line, "ABCDEFGHIJKLMNOP") {
			t.Fatalf("ASCII token was split across lines: %q", got)
		}
	}
	// The token must survive intact on exactly one side.
	if strings.Count(got, "ABCDEFGHIJKLMNOP") != 1 {
		t.Fatalf("ASCII token was damaged: %q", got)
	}
}

func TestFormatChineseCuePreservesDualDialogueLines(t *testing.T) {
	got := formatChineseCue("— 你好，世界。\n— 我很好。")
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("dual dialogue lines were not kept: %q", got)
	}
	if !strings.HasPrefix(lines[0], "—") || !strings.HasPrefix(lines[1], "—") {
		t.Fatalf("dual dialogue dash was lost: %q", got)
	}
	if strings.Contains(got, "，") || strings.Contains(got, "。") {
		t.Fatalf("dual dialogue punctuation was not normalized: %q", got)
	}
}

func TestRenderSRTWrapsChineseCueInsideOneBlock(t *testing.T) {
	lines := []Line{{Start: 1, End: 3, JA: "長い台詞", ZH: "今天天气非常好我们一起去公园散步然后吃晚饭吧"}}
	srt := RenderSRT(lines, "zh")
	if !strings.Contains(srt, "今天天气非常好") || strings.Count(srt, "-->") != 1 {
		t.Fatalf("unexpected srt: %q", srt)
	}
	block := strings.Split(strings.TrimPrefix(srt, utf8BOM), "\r\n\r\n")[0]
	if strings.Count(block, "\r\n") != 3 {
		// index line + time line + two text lines = 4 lines split into 3 separators
		t.Fatalf("wrapped cue should keep both lines in one SRT block: %q", block)
	}
}
