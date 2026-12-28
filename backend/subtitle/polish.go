package subtitle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"muse-app/backend/llm"
)

// llmBatchSize is how many display cues go into one LLM request. Eighty lines
// stays comfortably inside the model's output budget while amortizing the
// system prompt over a meaningful chunk of a film.
const llmBatchSize = 80

// LLMItem is one line returned by the model. Index is the 1-based position in
// the batch sent to the model. Stage 1 fills JA; stage 2 fills ZH.
type LLMItem struct {
	I  int    `json:"i"`
	JA string `json:"ja"`
	ZH string `json:"zh"`
}

func appendVideoContext(b *strings.Builder, src *VideoSource) {
	if src == nil {
		return
	}
	var ctx []string
	if src.Code != "" {
		ctx = append(ctx, "番号："+src.Code)
	}
	if src.Title != "" {
		ctx = append(ctx, "片名："+src.Title)
	}
	if len(src.Actors) > 0 {
		ctx = append(ctx, "演员："+strings.Join(src.Actors, "、"))
	}
	if len(ctx) > 0 {
		b.WriteString("影片上下文（仅用于判断人名与专有名词，不要据此补写台词）：" + strings.Join(ctx, "；") + "\n")
	}
}

// polishSystemPrompt is the Japanese-only proofreading stage. It deliberately
// does not ask for Chinese: keeping the two jobs separate makes the model
// clean the ASR text first, and lets the translation stage only see polished
// Japanese.
func polishSystemPrompt(src *VideoSource) string {
	var b strings.Builder
	b.WriteString("你是专业的日语字幕听写校对员。输入是日语成人影片语音识别（ASR）得到的按行编号的字幕草稿，")
	b.WriteString("其中可能有同音字、漏字、错误假名、错误助词、错误专有名词、标点缺失，以及把喘息、拟声、背景音乐或模型提示词误识别成文字的无意义行。\n")
	b.WriteString("请只校对日语，不要翻译成中文，不要输出中文。要求：\n")
	b.WriteString("1. 只修正明显的同音字、假名、助词、专有名词与标点，使其成为自然的日语口语字幕；保留原意、语气和省略，不扩写、不删减、不审查、不净化内容。无法确定时保留原文。")
	b.WriteString("不要根据影片上下文或上一行补写台词。\n")
	b.WriteString("2. 以下行必须把 ja 输出为空字符串 \"\"：\n")
	b.WriteString("   - 明显不是人声的行：纯喘息、拟声词、乱码重复、背景音乐；\n")
	b.WriteString("   - ASR 幻觉或套话：ご視聴ありがとうございました、チャンネル登録、高評価、字幕提供、句読点を含めて書き起こしてください、文字起こしです 等；\n")
	b.WriteString("   - 语音识别指令、提示词回声、字幕制作说明或与该行音频无关的元文本。\n")
	b.WriteString("3. 严格按输入行数返回 JSON 数组，每个元素为 {\"i\": 输入编号, \"ja\": \"校对后的日语\"}。")
	b.WriteString("编号必须与输入完全一致，顺序一致；只输出 JSON 数组，不要输出 zh 字段、解释或 Markdown 代码块。\n")
	appendVideoContext(&b, src)
	return b.String()
}

// translateSystemPrompt is the Chinese translation stage. It receives only
// Japanese already cleaned by polishSystemPrompt and must preserve line
// alignment so timestamps stay owned by the Go pipeline.
func translateSystemPrompt(src *VideoSource) string {
	var b strings.Builder
	b.WriteString("你是专业的日译中字幕翻译员。输入是按行编号、已经校对过的日语成人影片字幕。\n")
	b.WriteString("请逐行翻译成自然、口语化、忠实的简体中文字幕：\n")
	b.WriteString("1. 保留原意、语气、人名与称呼，不审查、不净化、不扩写，不添加原文没有的信息。\n")
	b.WriteString("2. 不合并、不拆分、不删除行；每个输入编号必须对应一个输出元素。\n")
	b.WriteString("3. 严格按输入行数返回 JSON 数组，每个元素为 {\"i\": 输入编号, \"zh\": \"简体中文译文\"}。")
	b.WriteString("编号必须与输入完全一致，顺序一致；只输出 JSON 数组，不要输出 ja 字段、解释或 Markdown 代码块。\n")
	appendVideoContext(&b, src)
	return b.String()
}

func llmUserPrompt(lines []Line) string {
	var b strings.Builder
	fmt.Fprintf(&b, "请处理以下 %d 行字幕草稿：\n", len(lines))
	for i, line := range lines {
		fmt.Fprintf(&b, "%d. %s\n", i+1, strings.TrimSpace(line.JA))
	}
	return b.String()
}

// parseLLMBatch extracts and validates the JSON array returned by the model.
// A reply is accepted only when it covers every input index exactly once.
func parseLLMBatch(raw string, n int) ([]LLMItem, error) {
	text := strings.TrimSpace(raw)
	text = strings.TrimPrefix(text, "\ufeff")
	// Strip a Markdown code fence if the model ignored the "no fence" rule.
	if start := strings.Index(text, "```"); start >= 0 {
		if end := strings.Index(text[start+3:], "```"); end >= 0 {
			inner := text[start+3 : start+3+end]
			inner = strings.TrimPrefix(inner, "json")
			inner = strings.TrimPrefix(inner, "JSON")
			text = strings.TrimSpace(inner)
		}
	}
	first := strings.Index(text, "[")
	last := strings.LastIndex(text, "]")
	if first < 0 || last < first {
		if looksLikeRefusal(text) {
			return nil, errors.New("LLM 拒绝了该批次")
		}
		return nil, errors.New("回复里没有 JSON 数组")
	}
	payload := text[first : last+1]
	var items []LLMItem
	if err := json.Unmarshal([]byte(payload), &items); err != nil {
		return nil, fmt.Errorf("JSON 解析失败：%w", err)
	}
	if len(items) != n {
		return nil, fmt.Errorf("返回 %d 行，期望 %d 行", len(items), n)
	}
	// Accept an unindexed array positionally; otherwise require 1..n.
	allZero := true
	for _, item := range items {
		if item.I != 0 {
			allZero = false
			break
		}
	}
	byIndex := make([]LLMItem, n)
	seen := make([]bool, n)
	for pos, item := range items {
		idx := item.I
		if allZero {
			idx = pos + 1
		}
		if idx < 1 || idx > n {
			return nil, fmt.Errorf("行号 %d 越界", idx)
		}
		if seen[idx-1] {
			return nil, fmt.Errorf("行号 %d 重复", idx)
		}
		seen[idx-1] = true
		byIndex[idx-1] = item
	}
	for i, ok := range seen {
		if !ok {
			return nil, fmt.Errorf("缺少行号 %d", i+1)
		}
	}
	nonEmpty := 0
	for _, item := range byIndex {
		if cleanField(item.JA) != "" || cleanField(item.ZH) != "" {
			nonEmpty++
		}
	}
	if nonEmpty == 0 && looksLikeRefusal(text) {
		return nil, errors.New("LLM 拒绝了该批次")
	}
	return byIndex, nil
}

func looksLikeRefusal(text string) bool {
	lower := strings.ToLower(text)
	for _, phrase := range []string{"抱歉", "无法", "不能提供", "sorry", "cannot", "can't assist", "i can't", "i cannot"} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func cleanField(text string) string {
	text = strings.ReplaceAll(text, "\u3000", " ")
	text = strings.Join(strings.Fields(text), " ")
	return strings.TrimSpace(text)
}

// applyPolishBatch merges one Japanese-only reply back onto the timed lines.
// Dropped lines are removed from the output; translation happens later.
func applyPolishBatch(lines []Line, items []LLMItem) (out []Line, dropped int) {
	out = make([]Line, 0, len(lines))
	for i, line := range lines {
		ja := cleanField(items[i].JA)
		if ja == "" {
			dropped++
			continue
		}
		out = append(out, Line{Start: line.Start, End: line.End, JA: ja})
	}
	return out, dropped
}

// applyTranslateBatch merges one translation-only reply onto polished Japanese
// lines. Translation never drops or reorders lines; a missing translation
// leaves the polished Japanese in place and is counted as a warning.
func applyTranslateBatch(lines []Line, items []LLMItem) (out []Line, missingZh int) {
	out = make([]Line, 0, len(lines))
	for i, line := range lines {
		zh := cleanField(items[i].ZH)
		if zh == "" {
			missingZh++
		}
		out = append(out, Line{Start: line.Start, End: line.End, JA: line.JA, ZH: zh})
	}
	return out, missingZh
}

// chatBatch sends one stage request and retries once when the model replies
// with an unparseable shape. The retry repeats the exact same stage prompt.
func (s *Service) chatBatch(ctx context.Context, system, user string, n int) ([]LLMItem, error) {
	opts := llm.ChatOptions{
		MaxTokens:       max(4096, n*120),
		Temperature:     0.2,
		Timeout:         DefaultBatchTimeout,
		ReasoningEffort: "none",
	}
	raw, err := s.chat.Chat(ctx, system, user, opts)
	if err != nil {
		return nil, err
	}
	items, err := parseLLMBatch(raw, n)
	if err != nil {
		retryUser := user + "\n\n注意：上一次输出无法解析（" + err.Error() + "）。请只输出与输入行数完全相同的 JSON 数组，不要输出其它文字。"
		raw, retryErr := s.chat.Chat(ctx, system, retryUser, opts)
		if retryErr != nil {
			return nil, retryErr
		}
		items, err = parseLLMBatch(raw, n)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

// polishBatch runs stage 1: Japanese proofreading and non-speech removal.
func (s *Service) polishBatch(ctx context.Context, src *VideoSource, lines []Line) ([]Line, string, error) {
	if s.chat == nil || !s.chat.Available() {
		return lines, "", errors.New("LLM 未配置")
	}
	system := polishSystemPrompt(src)
	items, err := s.chatBatch(ctx, system, llmUserPrompt(lines), len(lines))
	if err != nil {
		return nil, "", err
	}
	out, dropped := applyPolishBatch(lines, items)
	warning := ""
	if dropped > 0 {
		warning = fmt.Sprintf("润色阶段丢弃了 %d 行非语音", dropped)
	}
	return out, warning, nil
}

// translateBatch runs stage 2: Simplified Chinese translation of polished lines.
func (s *Service) translateBatch(ctx context.Context, src *VideoSource, lines []Line) ([]Line, string, error) {
	if s.chat == nil || !s.chat.Available() {
		return lines, "", errors.New("LLM 未配置")
	}
	system := translateSystemPrompt(src)
	items, err := s.chatBatch(ctx, system, llmUserPrompt(lines), len(lines))
	if err != nil {
		return nil, "", err
	}
	out, missingZh := applyTranslateBatch(lines, items)
	warning := ""
	if missingZh > 0 {
		warning = fmt.Sprintf("%d 行缺少中文译文", missingZh)
	}
	return out, warning, nil
}

// batchCacheKey names one stage's cached result. Hashing the exact system and
// user prompts means changing the ASR text, film context, model or prompt
// version can never return a stale reply for a different input.
func batchCacheKey(stage string, batchIdx int, model, system, user string) string {
	seed := fmt.Sprintf("%s|%s|%s|%d|%s|%s", PromptVersion, model, stage, batchIdx, system, user)
	sum := sha1Hex(seed)
	return fmt.Sprintf("%s-%03d-%s.json", stage, batchIdx, sum[:12])
}

// HandleBatchTimeout returns the context timeout used for one batch request.
const HandleBatchTimeout = 5 * time.Minute
