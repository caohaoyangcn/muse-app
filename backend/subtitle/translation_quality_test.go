package subtitle

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBuildLinesSplitsLongSentenceAtClauseBoundary(t *testing.T) {
	seg := Segment{Start: 0, End: 6, Text: "雨が降っているから、試合は中止です"}
	lines := BuildLines([]Segment{seg}, 12)
	if len(lines) != 2 {
		t.Fatalf("expected clause split into two cues, got %+v", lines)
	}
	if lines[0].JA != "雨が降っているから、" || lines[1].JA != "試合は中止です" {
		t.Fatalf("clause boundary was not respected: %+v", lines)
	}
	if !lines[0].ContinuesIntoNext || !lines[1].ContinuesFromPrev {
		t.Fatalf("split clause fragments were not linked: %+v", lines)
	}
	if lines[0].End > lines[1].Start || lines[0].End <= lines[0].Start || lines[1].End <= lines[1].Start {
		t.Fatalf("timing invalid or overlapping: %+v", lines)
	}
	if lines[0].End-lines[0].Start <= lines[1].End-lines[1].Start {
		t.Fatalf("comma clause should receive more time weight than the shorter tail: %+v", lines)
	}
}

func TestBuildLinesUnpunctuatedSentenceRespectsMaxRunes(t *testing.T) {
	text := "あいうえおかきくけこさしすせそたちつてと"
	seg := Segment{Start: 10, End: 18, Text: text}
	lines := BuildLines([]Segment{seg}, 10)
	if len(lines) != 2 {
		t.Fatalf("expected two bounded cues, got %+v", lines)
	}
	for i, line := range lines {
		if n := utf8.RuneCountInString(line.JA); n > 10 {
			t.Fatalf("line %d has %d runes: %q", i, n, line.JA)
		}
		if i > 0 && line.Start < lines[i-1].End-0.0001 {
			t.Fatalf("line %d overlaps previous: %+v", i, lines)
		}
	}
	if lines[0].JA+lines[1].JA != text {
		t.Fatalf("text was lost during split: %+v", lines)
	}
}

func TestSplitJapaneseSentencesIgnoresBracketedPunctuation(t *testing.T) {
	got := splitJapaneseSentences("「本当？まだ」そうですか。次です。")
	if len(got) != 2 {
		t.Fatalf("got %d sentences, want 2: %q", len(got), got)
	}
	if got[0] != "「本当？まだ」そうですか。" || got[1] != "次です。" {
		t.Fatalf("unexpected sentences: %q", got)
	}
}

func TestApplyPolishBatchBreaksContinuationWhenMiddleDropped(t *testing.T) {
	lines := []Line{
		{Start: 0, End: 1, JA: "長い文の前半", ContinuesIntoNext: true},
		{Start: 1, End: 2, JA: "あっ", ContinuesFromPrev: true, ContinuesIntoNext: true},
		{Start: 2, End: 3, JA: "後半です", ContinuesFromPrev: true},
	}
	items := []LLMItem{
		{I: 1, JA: "長い文の前半"},
		{I: 2, JA: ""},
		{I: 3, JA: "後半です"},
	}
	out, dropped := applyPolishBatch(lines, items)
	if dropped != 1 || len(out) != 2 {
		t.Fatalf("dropped=%d len=%d, want 1 and 2", dropped, len(out))
	}
	if out[0].ContinuesIntoNext || out[1].ContinuesFromPrev {
		t.Fatalf("dropped middle line must break the continuation chain: %+v", out)
	}
}

func TestLLMUserPromptMarksContinuationFragments(t *testing.T) {
	lines := []Line{
		{Start: 0, End: 1, JA: "雨が降っているから、", ContinuesIntoNext: true},
		{Start: 1, End: 2, JA: "試合は中止です", ContinuesFromPrev: true},
	}
	got := llmUserPrompt(lines)
	if !strings.Contains(got, "1. [下句继续] 雨が降っているから、") {
		t.Fatalf("first fragment missing cont marker: %q", got)
	}
	if !strings.Contains(got, "2. [接上句] 試合は中止です") {
		t.Fatalf("second fragment missing cont marker: %q", got)
	}
}

func TestTranslateBatchRepairsEchoKanaAndMissing(t *testing.T) {
	svc := NewService(nil, t.TempDir(), "", nil, nil)
	svc.llmRetryDelay = 0
	fake := &fakeChat{}
	fake.fn = func(prompt string) (string, error) {
		if strings.Contains(prompt, "上一次译文存在问题") {
			return `[{"i":1,"zh":"今天"},{"i":2,"zh":"你好"},{"i":3,"zh":"你好吗"}]`, nil
		}
		return `[{"i":1,"zh":"今日は"},{"i":2,"zh":"こんにちは"},{"i":3,"zh":""}]`, nil
	}
	svc.chat = fake
	lines := []Line{
		{Start: 0, End: 1, JA: "今日は"},
		{Start: 1, End: 2, JA: "こんにちは"},
		{Start: 2, End: 3, JA: "元気ですか"},
	}
	out, warn, err := svc.translateBatch(context.Background(), nil, lines)
	if err != nil || warn != "" {
		t.Fatalf("translateBatch: out=%+v warn=%q err=%v", out, warn, err)
	}
	want := []string{"今天", "你好", "你好吗"}
	for i := range want {
		if out[i].ZH != want[i] {
			t.Fatalf("line %d ZH=%q, want %q (out=%+v)", i, out[i].ZH, want[i], out)
		}
	}
	if fake.calls != 2 {
		t.Fatalf("calls=%d, want initial batch plus one repair batch", fake.calls)
	}
}

func TestTranslateRepairRejectsSourceEchoAndWarns(t *testing.T) {
	svc := NewService(nil, t.TempDir(), "", nil, nil)
	svc.llmRetryDelay = 0
	fake := &fakeChat{}
	fake.fn = func(prompt string) (string, error) {
		return `[{"i":1,"zh":"今日は"}]`, nil
	}
	svc.chat = fake
	lines := []Line{{Start: 0, End: 1, JA: "今日は"}}
	out, warn, err := svc.translateBatch(context.Background(), nil, lines)
	if err != nil {
		t.Fatalf("translateBatch error: %v", err)
	}
	if out[0].ZH != "今日は" {
		t.Fatalf("echo repair must not be accepted as an improvement: %+v", out[0])
	}
	if !strings.Contains(warn, "疑似未翻译") {
		t.Fatalf("unresolved echo must be reported as a warning, got %q", warn)
	}
	if fake.calls != 3 {
		t.Fatalf("calls=%d, want initial plus two repair stages", fake.calls)
	}
}

func TestTranslationQualityChecks(t *testing.T) {
	if isSourceEcho("先生", "先生") {
		t.Fatal("shared short kanji noun must not be treated as an echo")
	}
	if !isSourceEcho("今日は", "今日は") {
		t.Fatal("Japanese with kana copied verbatim must be an echo")
	}
	if hasResidualKana("你好吗") {
		t.Fatal("plain Chinese must not contain residual kana")
	}
	if !hasResidualKana("你好です") {
		t.Fatal("kana inside translation must be detected")
	}
	if acceptRepair("今日は", "今天", "今日は") {
		t.Fatal("an echo candidate must never replace a real translation")
	}
	if !acceptRepair("今日は", "今日は", "今天") {
		t.Fatal("a real translation must be accepted over an echo")
	}
	if acceptRepair("こんにちは", "你好", "你好こんにちは") {
		t.Fatal("a candidate that reintroduces kana must not replace a clean line")
	}
}

func TestBuildLinesHoldsShortCuesLongEnoughToRead(t *testing.T) {
	// Whisper collapsed this whole question into 40 ms of word timestamps.
	collapsed := Segment{Start: 4411.74, End: 4411.78, Text: "お腹は?", Words: []Word{
		{Start: 4411.74, End: 4411.78, Word: "お"},
		{Start: 4411.78, End: 4411.78, Word: "腹は?"},
	}}
	lines := BuildLines([]Segment{collapsed}, MaxLineRunes)
	if len(lines) != 1 || lines[0].End-lines[0].Start < minCueSeconds-1e-9 {
		t.Fatalf("a collapsed cue should stay on screen for %v s, got %+v", minCueSeconds, lines)
	}

	// The hold reaches to the next cue but never past it, and leaves the start
	// where the word was spoken.
	lines = BuildLines([]Segment{collapsed, {Start: 4412.0, End: 4414.0, Text: "お腹いっぱいです"}}, MaxLineRunes)
	if len(lines) != 2 || lines[0].Start != 4411.74 || lines[0].End > 4412.0-0.02+1e-9 ||
		lines[0].End <= collapsed.End || lines[0].End-lines[0].Start >= minCueSeconds {
		t.Fatalf("the hold must stop short of the next cue: %+v", lines)
	}

	// Back-to-back cues: the hold must never run into the next cue, even when
	// the two are exactly adjacent and there is no silence to extend into.
	lines = BuildLines([]Segment{
		{Start: 10, End: 10.05, Text: "はい", Words: []Word{{Start: 10, End: 10.05, Word: "はい"}}},
		{Start: 10.05, End: 14, Text: "それでは始めましょう", Words: []Word{{Start: 10.05, End: 12, Word: "それでは"}, {Start: 12, End: 14, Word: "始めましょう"}}},
	}, MaxLineRunes)
	if len(lines) != 2 || lines[0].End > lines[1].Start+1e-9 {
		t.Fatalf("the hold must not overlap the next cue: %+v", lines)
	}
	for i := 0; i+1 < len(lines); i++ {
		if lines[i].End > lines[i+1].Start+1e-9 {
			t.Fatalf("cue %d overlaps the next one: %+v", i, lines)
		}
	}

	// A cue that is already long is not touched.
	lines = BuildLines([]Segment{{Start: 10, End: 16, Text: "今日はいい天気ですね。"}}, MaxLineRunes)
	if len(lines) != 1 || lines[0].End-lines[0].Start > maxCueSeconds+1e-9 {
		t.Fatalf("long cues must keep their timing: %+v", lines)
	}
}

func TestCachedReplyKeepsCurrentCueTiming(t *testing.T) {
	// A reply cached by an earlier run carries that run's timings, here an
	// end time that runs into the next cue. Only its text may be reused.
	requested := []Line{
		{Start: 93.74, End: 94.30, JA: "それに"},
		{Start: 94.32, End: 97.35, JA: "プライベートの話にまで踏み込みすぎです"},
	}
	cached := []Line{
		{Start: 93.74, End: 94.74, JA: "それに、", ZH: "而且"},
		{Start: 94.32, End: 97.35, JA: "プライベートの話にまで踏み込みすぎです", ZH: "连私人话题都介入得太多了"},
	}
	got := retimeCachedLines(cached, requested)
	if got[0].Start != 93.74 || got[0].End != 94.30 || got[0].ZH != "而且" || got[0].JA != "それに、" {
		t.Fatalf("cached text must survive with the current timing: %+v", got[0])
	}
	if got[1].End > got[1].Start+maxCueSeconds || got[1].Start != 94.32 || got[1].ZH != cached[1].ZH {
		t.Fatalf("unchanged cues must be left alone: %+v", got[1])
	}

	// A reply that legitimately dropped trailing lines still maps the ones it kept.
	got = retimeCachedLines(cached[:1], requested)
	if len(got) != 1 || got[0].End != 94.30 {
		t.Fatalf("a shorter cached reply must keep its length and take the timing: %+v", got)
	}
}
