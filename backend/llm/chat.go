package llm

import (
	"context"
	"fmt"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// ChatOptions controls one generic chat-completions request. The subtitle
// pipeline uses it for batch proofreading and translation; title translation
// keeps its own dedicated helpers so its prompts stay untouched.
type ChatOptions struct {
	MaxTokens       int
	Temperature     float64
	Timeout         time.Duration
	ReasoningEffort string // e.g. "none" on hybrid reasoning models
}

// Chat sends one system + user message pair to the configured provider and
// returns the assistant text. The configuration is read on every call, so
// editing the provider in Settings applies to the next subtitle batch.
func (c *Client) Chat(ctx context.Context, system, user string, opts ChatOptions) (string, error) {
	cfg, err := c.loadConfig()
	if err != nil {
		return "", err
	}
	if !cfg.Usable() {
		return "", ErrNotConfigured
	}
	clientConfig := openai.DefaultConfig(cfg.APIKey)
	clientConfig.BaseURL = cfg.BaseURL
	clientConfig.HTTPClient = c.httpClient
	client := openai.NewClientWithConfig(clientConfig)

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultBatchTimeout
	}
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	messages := make([]openai.ChatCompletionMessage, 0, 2)
	if strings.TrimSpace(system) != "" {
		messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleSystem, Content: system})
	}
	messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: user})

	request := openai.ChatCompletionRequest{
		Model:       cfg.Model,
		Messages:    messages,
		Temperature: float32(opts.Temperature),
		//nolint:staticcheck // OpenAI-compatible gateways in use accept max_tokens; max_completion_tokens is not universal.
		MaxTokens: opts.MaxTokens,
	}
	if opts.ReasoningEffort != "" {
		request.ReasoningEffort = opts.ReasoningEffort
	}
	response, err := client.CreateChatCompletion(requestCtx, request)
	if err != nil {
		return "", describeError(err)
	}
	if len(response.Choices) == 0 {
		return "", fmt.Errorf("LLM 没有返回内容")
	}
	return response.Choices[0].Message.Content, nil
}

// DefaultBatchTimeout bounds one generic chat request when the caller leaves
// Timeout zero.
const DefaultBatchTimeout = 5 * time.Minute

// Model returns the currently configured model name, or an empty string when
// the settings cannot be read. It is display/version metadata only.
func (c *Client) Model() string {
	cfg, err := c.loadConfig()
	if err != nil {
		return ""
	}
	return cfg.Model
}
