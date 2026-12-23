package javdb

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"muse-app/backend/llm"
)

const (
	maxCandidates = 30
	maxComments   = 5
)

type reviewJudge interface {
	JudgeReviews(context.Context, string, []llm.ReviewCandidate) ([]bool, error)
}

type filterOptions struct {
	commentsEnabled bool
	ruleFilter      bool
	llmReview       bool
}

type filterResult struct {
	comments  []Comment
	status    string
	llmUsed   bool
	llmFailed bool
}

var noisePattern = regexp.MustCompile(`(?i)(求(资源|片源|种子|链接|磁力|字幕|下载|无码|中字)|(在哪|哪里|怎么)(里)?(看|下载|找)|有没有(链接|资源|种子)|谢谢(分享|楼主)|感谢(分享|楼主)|打卡|签到|沙发|前排|留名|收藏了|管理员|加群|私信|广告|打不开|登录不了|账号异常|网站挂了|页面错误)`)

var contentPattern = regexp.MustCompile(`(?i)(好看|不错|推荐|失望|剧情|演技|表演|画面|画质|声音|音效|节奏|镜头|片长|故事|内容|角色|期待|喜欢|精彩|无聊|真实|自然|颜值|身材|服装|场景|氛围|有感觉|面白|おすすめ|最高|好き|嫌い|演技|内容|展開|画質|期待|見応え)`)

var urlPattern = regexp.MustCompile(`(?i)(https?://\S+|magnet:\?\S+|ed2k://\S+)`)

func filterCandidates(ctx context.Context, title string, candidates []Candidate, options filterOptions, judge reviewJudge) filterResult {
	if !options.commentsEnabled {
		return filterResult{status: CommentsDisabled}
	}
	if len(candidates) > maxCandidates {
		candidates = candidates[:maxCandidates]
	}
	if len(candidates) == 0 {
		return filterResult{comments: []Comment{}, status: CommentsEmpty}
	}

	kept := make([]Comment, 0, len(candidates))
	keptText := make([]string, 0, len(candidates))
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		content := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(candidate.Content, "\u200b", ""), "\ufeff", ""))
		if content == "" {
			continue
		}
		key := strings.ToLower(strings.Join(strings.Fields(content), " "))
		if _, exists := seen[key]; exists {
			continue
		}
		if options.ruleFilter && !looksLikeContentReview(content) {
			continue
		}
		seen[key] = struct{}{}
		kept = append(kept, Comment{
			Author:      strings.TrimSpace(candidate.Author),
			Content:     content,
			UsefulCount: max(candidate.UsefulCount, 0),
			PostedAt:    strings.TrimSpace(candidate.PostedAt),
		})
		keptText = append(keptText, content)
	}
	if len(kept) == 0 {
		return filterResult{comments: []Comment{}, status: CommentsFiltered}
	}

	result := filterResult{status: CommentsReady}
	if options.llmReview && judge != nil {
		inputs := make([]llm.ReviewCandidate, len(keptText))
		for index, content := range keptText {
			inputs[index] = llm.ReviewCandidate{ID: index + 1, Content: content}
		}
		relevant, err := judge.JudgeReviews(ctx, title, inputs)
		if err != nil {
			if !errors.Is(err, llm.ErrNotConfigured) {
				result.llmFailed = true
			}
		} else {
			result.llmUsed = true
			selected := make([]Comment, 0, len(kept))
			for index, ok := range relevant {
				if index < len(kept) && ok {
					selected = append(selected, kept[index])
				}
			}
			kept = selected
		}
	}
	if len(kept) == 0 {
		result.status = CommentsFiltered
		return result
	}
	if len(kept) > maxComments {
		kept = kept[:maxComments]
	}
	result.comments = kept
	return result
}

func looksLikeContentReview(content string) bool {
	runes := []rune(content)
	if len(runes) < 4 {
		return false
	}
	withoutURLs := strings.TrimSpace(urlPattern.ReplaceAllString(content, ""))
	if len([]rune(withoutURLs)) < 4 {
		return false
	}
	if noisePattern.MatchString(content) {
		return false
	}
	letters := 0
	varied := make(map[rune]struct{})
	for _, char := range withoutURLs {
		if unicode.IsLetter(char) || unicode.IsNumber(char) {
			letters++
		}
		if !unicode.IsSpace(char) && !unicode.IsPunct(char) && !unicode.IsSymbol(char) {
			varied[unicode.ToLower(char)] = struct{}{}
		}
	}
	if letters < 4 || len(varied) < 3 {
		return false
	}
	if len([]rune(withoutURLs)) < 12 {
		return contentPattern.MatchString(content)
	}
	return true
}
