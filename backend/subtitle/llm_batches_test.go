package subtitle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"muse-app/backend/llm"
)

// batchChat is a concurrency-safe ChatClient for the batch tests: it answers
// proofreading and translation requests from the numbered draft lines in the
// prompt, and lets a test delay or fail selected batches.
type batchChat struct {
	mu       sync.Mutex
	inFlight int
	peak     int
	delay    func(batch int, polish bool) time.Duration
	fail     func(batch int, polish bool) bool
}

func (c *batchChat) Chat(ctx context.Context, system, user string, _ llm.ChatOptions) (string, error) {
	polish := strings.Contains(system, "日语字幕听写校对员")
	batch := batchNumber(user)
	c.mu.Lock()
	c.inFlight++
	if c.inFlight > c.peak {
		c.peak = c.inFlight
	}
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.inFlight--
		c.mu.Unlock()
	}()
	if c.delay != nil {
		if d := c.delay(batch, polish); d > 0 {
			select {
			case <-time.After(d):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
	}
	if c.fail != nil && c.fail(batch, polish) {
		return "", errors.New("upstream down")
	}
	return batchReply(user, polish), nil
}

func (c *batchChat) Available() bool { return true }
func (c *batchChat) Model() string   { return "test-model" }

func (c *batchChat) peakInFlight() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peak
}

var numberedDraft = regexp.MustCompile(`(?m)^(\d+)\. (.+)$`)

// batchNumber reads the batch index out of line labels such as "b2-l17".
func batchNumber(user string) int {
	m := numberedDraft.FindStringSubmatch(user)
	if m == nil {
		return -1
	}
	rest, ok := strings.CutPrefix(m[2], "b")
	if !ok {
		return -1
	}
	prefix, _, _ := strings.Cut(rest, "-")
	n, err := strconv.Atoi(prefix)
	if err != nil {
		return -1
	}
	return n
}

func batchReply(user string, polish bool) string {
	matches := numberedDraft.FindAllStringSubmatch(user, -1)
	items := make([]map[string]any, 0, len(matches))
	for k, m := range matches {
		item := map[string]any{"i": k + 1}
		if polish {
			item["ja"] = m[2]
		} else {
			item["zh"] = "译:" + m[2]
		}
		items = append(items, item)
	}
	data, _ := json.Marshal(items)
	return string(data)
}

func batchTestLines(batches int) []Line {
	lines := make([]Line, 0, batches*llmBatchSize)
	for b := 0; b < batches; b++ {
		for i := 0; i < llmBatchSize; i++ {
			n := len(lines)
			lines = append(lines, Line{Start: float64(n), End: float64(n + 1), JA: fmt.Sprintf("b%d-l%d", b, i)})
		}
	}
	return lines
}

func newBatchTestService(t *testing.T, chat ChatClient) *Service {
	t.Helper()
	svc := NewService(nil, t.TempDir(), "", nil, nil)
	svc.llmRetryDelay = 0
	svc.SetChatClient(chat)
	return svc
}

func TestRunLLMBatchesKeepsLineOrderWhenBatchesFinishOutOfOrder(t *testing.T) {
	// The first batch answers last; the lines must still come out in input
	// order, exactly as if the batches had run one by one.
	chat := &batchChat{delay: func(batch int, polish bool) time.Duration {
		if polish && batch == 0 {
			return 300 * time.Millisecond
		}
		return 0
	}}
	svc := newBatchTestService(t, chat)
	lines := batchTestLines(3)
	var progress []string
	out, hasZh, failures, warnings, cancelled := svc.runLLMBatches(context.Background(), 7, &VideoSource{}, lines, t.TempDir(), "test-model", true,
		func(_, total int, message string) { progress = append(progress, message) })

	if cancelled || failures != 0 || len(warnings) != 0 || !hasZh {
		t.Fatalf("cancelled=%v failures=%d warnings=%v hasZh=%v", cancelled, failures, warnings, hasZh)
	}
	if len(out) != len(lines) {
		t.Fatalf("got %d lines, want %d", len(out), len(lines))
	}
	for i, line := range out {
		if line.JA != lines[i].JA || line.ZH != "译:"+lines[i].JA {
			t.Fatalf("line %d = %+v, want %s translated in place", i, line, lines[i].JA)
		}
	}
	if peak := chat.peakInFlight(); peak < 2 || peak > llmBatchConcurrency {
		t.Fatalf("peak in-flight LLM requests = %d, want 2..%d", peak, llmBatchConcurrency)
	}
	if len(progress) != 3 || progress[2] != "已完成 3/3 批" {
		t.Fatalf("progress = %v, want three completion updates", progress)
	}
}

func TestRunLLMBatchesReportsWarningsInBatchOrder(t *testing.T) {
	// Batch 1 fails fast in proofreading, batch 2 fails later in translation:
	// both warnings must still be listed in batch order with their own counts.
	chat := &batchChat{
		delay: func(batch int, polish bool) time.Duration {
			if batch == 2 {
				return 100 * time.Millisecond
			}
			return 0
		},
		fail: func(batch int, polish bool) bool {
			return (batch == 1 && polish) || (batch == 2 && !polish)
		},
	}
	svc := newBatchTestService(t, chat)
	lines := batchTestLines(3)
	out, hasZh, failures, warnings, cancelled := svc.runLLMBatches(context.Background(), 7, &VideoSource{}, lines, t.TempDir(), "test-model", true, nil)

	if cancelled || !hasZh {
		t.Fatalf("cancelled=%v hasZh=%v", cancelled, hasZh)
	}
	if failures != 2 {
		t.Fatalf("failures = %d, want 2", failures)
	}
	if len(warnings) != 2 ||
		!strings.HasPrefix(warnings[0], "第 2 批日语润色失败") ||
		!strings.HasPrefix(warnings[1], "第 3 批中文翻译失败") {
		t.Fatalf("warnings = %v, want batch 2 polish failure then batch 3 translate failure", warnings)
	}
	if len(out) != len(lines) {
		t.Fatalf("got %d lines, want %d", len(out), len(lines))
	}
	// The failed translation keeps the polished Japanese as Chinese fallback,
	// and the successful batches keep their translations.
	for i, line := range out {
		wantZh := "译:" + lines[i].JA
		if i/llmBatchSize == 2 {
			wantZh = lines[i].JA
		}
		if line.JA != lines[i].JA || line.ZH != wantZh {
			t.Fatalf("line %d = %+v, want ja=%s zh=%s", i, line, lines[i].JA, wantZh)
		}
	}
}

func TestRunLLMBatchesStopsPromptlyWhenCancelled(t *testing.T) {
	chat := &batchChat{delay: func(int, bool) time.Duration { return 10 * time.Second }}
	svc := newBatchTestService(t, chat)
	lines := batchTestLines(3)
	ctx, cancel := context.WithCancel(context.Background())
	type outcome struct {
		out       []Line
		cancelled bool
	}
	done := make(chan outcome, 1)
	go func() {
		out, _, _, _, cancelled := svc.runLLMBatches(ctx, 7, &VideoSource{}, lines, t.TempDir(), "test-model", true, nil)
		done <- outcome{out: out, cancelled: cancelled}
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case res := <-done:
		if !res.cancelled || len(res.out) != 0 {
			t.Fatalf("cancelled=%v lines=%d, want cancelled with no lines", res.cancelled, len(res.out))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runLLMBatches did not stop after the context was cancelled")
	}
}
