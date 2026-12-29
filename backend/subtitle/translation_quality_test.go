package subtitle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func TestBuildLinesKeepsUnpunctuatedSentenceWhole(t *testing.T) {
	text := "あいうえおかきくけこさしすせそたちつてと"
	seg := Segment{Start: 10, End: 18, Text: text}
	lines := BuildLines([]Segment{seg}, 10)
	if len(lines) != 1 {
		t.Fatalf("unpunctuated phrase had no safe boundary and must stay one cue: %+v", lines)
	}
	if lines[0].JA != text {
		t.Fatalf("text was lost: %+v", lines[0])
	}
}

func TestBuildLinesDoesNotCutInsideWhisperSubwordToken(t *testing.T) {
	// The old overflow fallback emitted at the last token boundary, splitting
	// 乳首 into 乳 and 首 because the line was one rune over the target.
	text := "マジでめっちゃ敏感になるこれほら行くよ乳首"
	words := []Word{
		{Start: 965.79, End: 966.1, Word: "マジで"},
		{Start: 966.1, End: 966.5, Word: "めっちゃ"},
		{Start: 966.5, End: 967.0, Word: "敏感"},
		{Start: 967.0, End: 967.4, Word: "になる"},
		{Start: 967.4, End: 967.7, Word: "これ"},
		{Start: 967.7, End: 968.1, Word: "ほら"},
		{Start: 968.1, End: 968.6, Word: "行くよ"},
		{Start: 968.87, End: 969.01, Word: "乳"},
		{Start: 969.01, End: 969.13, Word: "首"},
	}
	lines := BuildLines([]Segment{{Start: 965.79, End: 969.13, Text: text, Words: words}}, 20)
	if len(lines) != 1 || lines[0].JA != text {
		t.Fatalf("line must not be cut inside 乳首: %+v", lines)
	}

	// おとなしそう is likewise a phrase with no clause boundary and must not
	// be split into おとな / しそう just because it exceeds the target.
	wordText := "はいみなちゃんこんにちはこんにちはおとなしそう"
	wordLines := BuildLines([]Segment{{
		Start: 10.94, End: 16.59, Text: wordText,
		Words: []Word{
			{Start: 10.94, End: 11.14, Word: "はい"},
			{Start: 11.14, End: 11.42, Word: "み"},
			{Start: 11.42, End: 11.5, Word: "な"},
			{Start: 11.5, End: 11.7, Word: "ちゃん"},
			{Start: 11.7, End: 12.64, Word: "こんにちは"},
			{Start: 12.68, End: 13.6, Word: "こんにちは"},
			{Start: 13.6, End: 14.66, Word: "お"},
			{Start: 15.77, End: 15.99, Word: "と"},
			{Start: 15.99, End: 16.13, Word: "な"},
			{Start: 16.13, End: 16.27, Word: "し"},
			{Start: 16.27, End: 16.59, Word: "そう"},
		},
	}}, 20)
	if len(wordLines) != 1 || wordLines[0].JA != wordText {
		t.Fatalf("line must not be cut inside おとなしそう: %+v", wordLines)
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
	if !isSourceEcho("You", "You") {
		t.Fatal("short Latin source copied verbatim must be an echo")
	}
	if isSourceEcho("AVは", "AV") {
		t.Fatal("a short acronym translation that differs from the source is not an echo")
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

func TestContinuationMarkersAreStrippedFromLLMOutputsAndRenders(t *testing.T) {
	polished, dropped := applyPolishBatch(
		[]Line{{Start: 0, End: 2, JA: "マジで", ContinuesIntoNext: true}},
		[]LLMItem{{I: 1, JA: "[下句继续] マジで"}},
	)
	if dropped != 0 || len(polished) != 1 || polished[0].JA != "マジで" {
		t.Fatalf("polish output kept a continuation marker: %+v", polished)
	}
	translated, missing := applyTranslateBatch(
		[]Line{{Start: 0, End: 2, JA: "[下句继续] マジで", ContinuesIntoNext: true}},
		[]LLMItem{{I: 1, ZH: "[接上句] 真的"}},
	)
	if missing != 0 || len(translated) != 1 || translated[0].ZH != "真的" || strings.Contains(translated[0].JA, "下句继续") {
		t.Fatalf("translation output kept a continuation marker: %+v", translated)
	}

	ass := RenderASS([]Line{{Start: 0, End: 2, JA: "[接上句] 首", ZH: "头"}}, DefaultStyle)
	srt := RenderSRT([]Line{{Start: 0, End: 2, JA: "[接上句] 首", ZH: "[下句继续] 头"}}, "zh")
	if strings.Contains(ass, "接上句") || strings.Contains(srt, "下句继续") {
		t.Fatalf("continuation marker leaked into rendered subtitles: ass=%q srt=%q", ass, srt)
	}

	cache := filepath.Join(t.TempDir(), "translate-000.json")
	if err := os.WriteFile(cache, []byte(`[{"start":0,"end":2,"ja":"[下句继续] マジで","zh":"[接上句] 真的"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	cached, ok := loadLLMBatchCache(cache, 1)
	if !ok || len(cached) != 1 || cached[0].JA != "マジで" || cached[0].ZH != "真的" {
		t.Fatalf("cached reply kept continuation markers: %+v ok=%v", cached, ok)
	}
}

func TestTranslateRepairIncludesNeighbourContext(t *testing.T) {
	svc := NewService(nil, t.TempDir(), "", nil, nil)
	svc.llmRetryDelay = 0
	fake := &fakeChat{}
	var prompt string
	fake.fn = func(p string) (string, error) {
		prompt = p
		return `[{"i":1,"zh":"那个"}]`, nil
	}
	svc.chat = fake
	out := []Line{
		{Start: 0, End: 1, JA: "前の文です"},
		{Start: 1, End: 2, JA: "ええと"},
		{Start: 2, End: 3, JA: "次の文です"},
	}
	missing := make([]bool, len(out))
	svc.repairChunk(context.Background(), nil, out, []int{1}, missing, "test")
	if out[1].ZH != "那个" {
		t.Fatalf("repair did not replace the suspect translation: %+v", out)
	}
	if !strings.Contains(prompt, "前の文です") || !strings.Contains(prompt, "次の文です") {
		t.Fatalf("repair prompt is missing neighbouring context: %q", prompt)
	}
}
