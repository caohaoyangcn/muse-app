package javdb

import (
	"context"
	"errors"
	"testing"

	"muse-app/backend/llm"
)

type stubReviewJudge struct {
	relevant []bool
	err      error
	calls    int
}

func (j *stubReviewJudge) JudgeReviews(context.Context, string, []llm.ReviewCandidate) ([]bool, error) {
	j.calls++
	return append([]bool(nil), j.relevant...), j.err
}

func TestFilterCandidatesKeepsRelevantOrderAndLimitsFive(t *testing.T) {
	candidates := []Candidate{
		{Content: "求资源，哪位有链接谢谢", UsefulCount: 200},
		{Content: "演员的表演很自然，剧情推进也有说服力。", UsefulCount: 12},
		{Content: "好看", UsefulCount: 99},
		{Content: "演员的表演很自然，剧情推进也有说服力。", UsefulCount: 11},
		{Content: "画面质感很好，镜头和配乐配合得舒服。", UsefulCount: 98},
		{Content: "角色之间的对手戏很有化学反应，值得重看。", UsefulCount: 97},
		{Content: "中段节奏有点慢，不过结尾收得不错。", UsefulCount: 96},
		{Content: "故事完整，场景和服装都很用心。", UsefulCount: 95},
		{Content: "音效很克制，整体观感自然不刻意。", UsefulCount: 94},
	}
	result := filterCandidates(context.Background(), "测试影片", candidates, filterOptions{
		commentsEnabled: true, ruleFilter: true,
	}, nil)
	if result.status != CommentsReady {
		t.Fatalf("status = %q, want ready", result.status)
	}
	if len(result.comments) != maxComments {
		t.Fatalf("comments = %d, want %d", len(result.comments), maxComments)
	}
	if result.comments[0].Content != "演员的表演很自然，剧情推进也有说服力。" {
		t.Fatalf("first comment = %q, candidate order was not preserved", result.comments[0].Content)
	}
	if result.comments[4].Content != "故事完整，场景和服装都很用心。" {
		t.Fatalf("last comment = %q", result.comments[4].Content)
	}
}

func TestFilterCandidatesUsesLLMButKeepsOrder(t *testing.T) {
	judge := &stubReviewJudge{relevant: []bool{false, true, true}}
	result := filterCandidates(context.Background(), "测试影片", []Candidate{
		{Content: "这是一部剧情完整、表演自然的影片。"},
		{Content: "镜头和配乐很舒服，整体节奏不错。"},
		{Content: "角色设定有趣，结尾让人印象深刻。"},
	}, filterOptions{commentsEnabled: true, ruleFilter: true, llmReview: true}, judge)
	if judge.calls != 1 {
		t.Fatalf("judge calls = %d, want 1", judge.calls)
	}
	if !result.llmUsed || result.llmFailed {
		t.Fatalf("llm flags = used:%v failed:%v", result.llmUsed, result.llmFailed)
	}
	if len(result.comments) != 2 || result.comments[0].Content != "镜头和配乐很舒服，整体节奏不错。" ||
		result.comments[1].Content != "角色设定有趣，结尾让人印象深刻。" {
		t.Fatalf("comments = %#v, want the two selected comments in input order", result.comments)
	}
}

func TestFilterCandidatesFallsBackToRulesWhenLLMFails(t *testing.T) {
	judge := &stubReviewJudge{err: errors.New("provider timeout")}
	result := filterCandidates(context.Background(), "测试影片", []Candidate{
		{Content: "剧情很完整，演员的表演也很自然。"},
		{Content: "求资源，谁有下载链接"},
	}, filterOptions{commentsEnabled: true, ruleFilter: true, llmReview: true}, judge)
	if result.status != CommentsReady || len(result.comments) != 1 {
		t.Fatalf("fallback result = %#v, want one rule-filtered comment", result)
	}
	if !result.llmFailed || result.llmUsed {
		t.Fatalf("llm flags = used:%v failed:%v, want fallback", result.llmUsed, result.llmFailed)
	}
}

func TestFilterCandidatesHonoursDisabledComments(t *testing.T) {
	result := filterCandidates(context.Background(), "测试影片", []Candidate{
		{Content: "演员的表演很自然，剧情推进也有说服力。"},
	}, filterOptions{commentsEnabled: false, ruleFilter: true, llmReview: true}, nil)
	if result.status != CommentsDisabled || len(result.comments) != 0 {
		t.Fatalf("disabled result = %#v", result)
	}
}
