package subtitle

import (
	"strings"
	"testing"
)

func vocalisationCue(start float64, ja string) Line {
	return Line{Start: start, End: start + 0.8, JA: ja}
}

// keptTexts is the test oracle: which cue texts survive the filter.
func runFilter(t *testing.T, lines []Line) []string {
	t.Helper()
	kept, _ := FilterVocalisations(lines)
	out := make([]string, 0, len(kept))
	for _, line := range kept {
		out = append(out, line.JA)
	}
	return out
}

func TestFilterVocalisationsKeepsRealDialogue(t *testing.T) {
	dialogue := []string{
		"はい、そうですね",
		"うーん、どうかな",
		"いいよ",
		"おい、ちょっと待って",
		"へー、そうなんだ",
		"あーいい",
		"イエーイ",
		"ううん、違うよ",
	}
	lines := make([]Line, 0, len(dialogue)+2)
	for i, ja := range dialogue {
		lines = append(lines, vocalisationCue(float64(i)*2, ja))
	}
	// Light laughter next to moans stays protected too.
	lines = append(lines, vocalisationCue(20, "はは"), vocalisationCue(22, "ふふ"))

	got := runFilter(t, lines)
	if len(got) != len(lines) {
		t.Fatalf("real dialogue was dropped: got %v", got)
	}
}

func TestFilterVocalisationsDropsMoanRun(t *testing.T) {
	lines := []Line{
		vocalisationCue(0, "あー…"),
		vocalisationCue(1.2, "はぁ…"),
		vocalisationCue(2.4, "んっ"),
		vocalisationCue(3.6, "ふぅ…"),
		vocalisationCue(10, "今日はいい天気ですね"),
	}
	got := runFilter(t, lines)
	if len(got) != 1 || got[0] != "今日はいい天気ですね" {
		t.Fatalf("moan run should be dropped, kept %v", got)
	}
}

func TestFilterVocalisationsDropsRepeatedTokensInOneCue(t *testing.T) {
	lines := []Line{
		vocalisationCue(0, "あっ、あー、あぁ"),
		vocalisationCue(5, "はい"),
	}
	got := runFilter(t, lines)
	if len(got) != 1 || got[0] != "はい" {
		t.Fatalf("single cue with repeated moan tokens should be dropped, kept %v", got)
	}
}

func TestFilterVocalisationsDropsKatakanaAndTildeMoans(t *testing.T) {
	lines := []Line{
		vocalisationCue(0, "アー…"),
		vocalisationCue(1.5, "ハァ〜"),
		vocalisationCue(3.0, "ンッ"),
	}
	if got := runFilter(t, lines); len(got) != 0 {
		t.Fatalf("katakana/tilde moans should be dropped, kept %v", got)
	}
}

func TestFilterVocalisationsProtectsQuestionAndAnswer(t *testing.T) {
	lines := []Line{
		vocalisationCue(0, "いいですか？"),
		vocalisationCue(1.0, "うん"),
		vocalisationCue(2.0, "え？"),
		vocalisationCue(2.8, "あー"),
	}
	if got := runFilter(t, lines); len(got) != 4 {
		t.Fatalf("questions and the answer right after them must stay, kept %v", got)
	}
}

func TestFilterVocalisationsPureUnRunThreshold(t *testing.T) {
	four := make([]Line, 0, 4)
	for i := 0; i < 4; i++ {
		four = append(four, vocalisationCue(float64(i)*1.5, "うん"))
	}
	if got := runFilter(t, four); len(got) != 4 {
		t.Fatalf("four うん without speaker proof must stay, kept %v", got)
	}

	five := append(four, vocalisationCue(6.0, "うん"))
	if got := runFilter(t, five); len(got) != 0 {
		t.Fatalf("five うん in a row should be dropped, kept %v", got)
	}
}

func TestFilterVocalisationsDenseWindowDropsIsolatedMoans(t *testing.T) {
	// Gaps above 8s keep each cue in its own run, so pass 1 keeps them; the
	// ±30s density window should still clean the neighbourhood up.
	var lines []Line
	for i := 0; i < 5; i++ {
		lines = append(lines, vocalisationCue(float64(i)*9.0, "あー"))
	}
	if got := runFilter(t, lines); len(got) != 0 {
		t.Fatalf("dense isolated moans should be dropped, kept %v", got)
	}
}

func TestFilterVocalisationsKeepsSparseIsolatedMoans(t *testing.T) {
	lines := []Line{
		vocalisationCue(0, "あー"),
		vocalisationCue(60, "そうですね"),
		vocalisationCue(120, "はぁ"),
		vocalisationCue(180, "また会いましょう"),
	}
	if got := runFilter(t, lines); len(got) != 4 {
		t.Fatalf("sparse isolated moans must stay, kept %v", got)
	}
}

func TestFilterVocalisationsNeverDropsContinuationFragments(t *testing.T) {
	lines := []Line{
		{Start: 0, End: 0.8, JA: "あーあーあー", ContinuesIntoNext: true},
		{Start: 0.8, End: 1.6, JA: "はぁはぁ", ContinuesFromPrev: true},
	}
	if got := runFilter(t, lines); len(got) != 2 {
		t.Fatalf("split-sentence fragments must never be dropped, kept %v", got)
	}
}

func TestFilterVocalisationsKeepsInputOrder(t *testing.T) {
	lines := []Line{
		vocalisationCue(0, "おはようございます"),
		vocalisationCue(1, "あー"),
		vocalisationCue(2, "あー"),
		vocalisationCue(3, "あー"),
		vocalisationCue(4, "行きましょう"),
	}
	got := runFilter(t, lines)
	want := "おはようございます|行きましょう"
	joined := strings.Join(got, "|")
	if joined != want {
		t.Fatalf("order broken: got %q want %q", joined, want)
	}
}

func TestClassifyVocalisationText(t *testing.T) {
	tests := []struct {
		ja     string
		want   vocalisationClass
		tokens int
	}{
		{"え？", vocQuestion, 0},
		{"は？", vocQuestion, 0},
		{"あー", vocMoanCore, 1},
		{"あ〜ん", vocMoanCore, 1},
		{"んっ", vocMoanCore, 1},
		{"はぁはぁ", vocMoanCore, 1},
		{"あっあー", vocMoanCore, 1},
		{"うん", vocUn, 1},
		{"うん、うん", vocUn, 2},
		{"え", vocE, 1},
		{"えー", vocE, 1},
		{"お", vocMoanO, 1},
		{"やっ", vocMoanO, 1},
		{"はい", vocOther, 1},
		{"うーん", vocOther, 1},
		{"はは", vocOther, 1},
		{"あー、気持ちいい", vocOther, 2},
		{"", vocOther, 0},
	}
	for _, tt := range tests {
		gotClass, gotTokens := classifyVocalisationText(tt.ja)
		if gotClass != tt.want || gotTokens != tt.tokens {
			t.Errorf("classifyVocalisationText(%q) = (%s, %d), want (%s, %d)",
				tt.ja, gotClass, gotTokens, tt.want, tt.tokens)
		}
	}
}
