package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	openai "github.com/sashabaranov/go-openai"
)

const maxReviewCandidates = 30

// ReviewCandidate is the narrow input the JavDB comment filter sends to the
// model. The original text is never rewritten: the model only answers whether
// it reads like an evaluation of the film itself.
type ReviewCandidate struct {
	ID      int
	Content string
}

const reviewSystemPrompt = `你是影片评论筛选器。判断每条评论是否在评价影片本身，例如剧情、表演、画面、声音、节奏、角色、观感、推荐或失望。
求资源、求链接、下载/磁链、网站/登录/账号/管理员、灌水、纯符号、广告和与影片内容无关的闲聊都应判为 false。
只判断相关性，不评价观点对错，不改写原文。只输出 JSON 数组，不要 Markdown 或解释。
数组元素格式：{"id": 输入编号, "relevant": true 或 false}，每个输入都必须有且仅有一项。`

type reviewJudgment struct {
	ID       int  `json:"id"`
	Relevant bool `json:"relevant"`
}

// JudgeReviews asks the configured OpenAI-compatible model which candidates
// are film-content reviews. A missing provider is returned as
// ErrNotConfigured; callers treat provider failures as a rule-filter fallback.
func (c *Client) JudgeReviews(
	ctx context.Context,
	title string,
	candidates []ReviewCandidate,
) ([]bool, error) {
	out := make([]bool, len(candidates))
	if len(candidates) == 0 {
		return out, nil
	}
	cfg, err := c.loadConfig()
	if err != nil {
		return out, fmt.Errorf("读取 LLM 设置失败：%w", err)
	}
	if !cfg.Usable() {
		return out, ErrNotConfigured
	}
	if len(candidates) > maxReviewCandidates {
		candidates = candidates[:maxReviewCandidates]
	}

	type payloadItem struct {
		ID      int    `json:"id"`
		Content string `json:"content"`
	}
	items := make([]payloadItem, 0, len(candidates))
	for index, candidate := range candidates {
		content := strings.TrimSpace(candidate.Content)
		if len([]rune(content)) > 1200 {
			content = string([]rune(content)[:1200])
		}
		items = append(items, payloadItem{
			ID:      index + 1,
			Content: content,
		})
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return out, fmt.Errorf("编码评论候选失败：%w", err)
	}
	userPrompt := "影片标题：" + strings.TrimSpace(title) + "\n评论候选：\n" + string(encoded)
	raw, err := c.complete(ctx, cfg, []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: reviewSystemPrompt},
		{Role: openai.ChatMessageRoleUser, Content: userPrompt},
	}, requestTimeout)
	if err != nil {
		return out, err
	}
	judgments, err := parseReviewJudgments(raw, len(items))
	if err != nil {
		return out, err
	}
	for index := range candidates {
		out[index] = judgments[index]
	}
	return out, nil
}

func parseReviewJudgments(raw string, count int) ([]bool, error) {
	start := strings.Index(raw, "[")
	end := strings.LastIndex(raw, "]")
	if start < 0 || end < start {
		return nil, errors.New("LLM 未返回评论判断数组")
	}
	var rows []reviewJudgment
	if err := json.Unmarshal([]byte(raw[start:end+1]), &rows); err != nil {
		return nil, fmt.Errorf("解析评论判断失败：%w", err)
	}
	out := make([]bool, count)
	seen := make([]bool, count)
	for _, row := range rows {
		if row.ID < 1 || row.ID > count || seen[row.ID-1] {
			continue
		}
		seen[row.ID-1] = true
		out[row.ID-1] = row.Relevant
	}
	for _, ok := range seen {
		if !ok {
			return nil, errors.New("LLM 返回的评论判断不完整")
		}
	}
	return out, nil
}
