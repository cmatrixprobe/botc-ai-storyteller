// Package llm OpenAI 兼容 LLM 客户端，自动检测 Gemini
//
// [OUT] agent/autodm（LLM 调用）
// [OUT] agent/core（编排器 LLM 调用）
// [OUT] agent/subagent（子代理 LLM 调用）
// [POS] LLM 调用层，统一 OpenAI/Gemini API 接口

package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const maxLLMResponseBytes = 1 << 20

// Config holds LLM client configuration.
type Config struct {
	Provider   string
	BaseURL    string
	APIKey     string
	Model      string
	Timeout    time.Duration
	HTTPSProxy string
}

// circuitBreaker trips open after 3 consecutive upstream failures and fails fast for 60s.
type circuitBreaker struct {
	mu           sync.Mutex
	failures     int
	openUntil    time.Time
	threshold    int
	openDuration time.Duration
}

func newCircuitBreaker() *circuitBreaker {
	return &circuitBreaker{threshold: 3, openDuration: 60 * time.Second}
}

func (cb *circuitBreaker) allow() bool {
	if cb == nil {
		return true
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if cb.openUntil.IsZero() {
		return true
	}
	if time.Now().After(cb.openUntil) {
		cb.openUntil = time.Time{}
		cb.failures = 0
		return true
	}
	return false
}

func (cb *circuitBreaker) recordSuccess() {
	if cb == nil {
		return
	}
	cb.mu.Lock()
	cb.failures = 0
	cb.openUntil = time.Time{}
	cb.mu.Unlock()
}

func (cb *circuitBreaker) recordFailure() {
	if cb == nil {
		return
	}
	cb.mu.Lock()
	cb.failures++
	if cb.failures >= cb.threshold {
		cb.openUntil = time.Now().Add(cb.openDuration)
	}
	cb.mu.Unlock()
}

func isTransientTransportErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Timeout()
	}
	return false
}

// Provider defines the interface for LLM providers.
type Provider interface {
	Chat(ctx context.Context, messages []Message, tools []Tool) (*ChatResponse, error)
	SimpleChat(ctx context.Context, systemPrompt, userMessage string) (string, error)
	Model() string
}

// Client provides LLM API access (OpenAI-compatible).
type Client struct {
	cfg        Config
	httpClient *http.Client
	cb         *circuitBreaker
}

// NewClient creates a new LLM client.
// It selects Gemini based on explicit Provider or BaseURL.
func NewClient(cfg Config) Provider {
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.BaseURL == "" {
		if strings.EqualFold(cfg.Provider, "gemini") {
			cfg.BaseURL = "https://generativelanguage.googleapis.com/v1beta"
		} else {
			cfg.BaseURL = "https://api.openai.com/v1"
		}
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")

	useNativeGemini := strings.EqualFold(cfg.Provider, "gemini") ||
		(isGemini(cfg.BaseURL) && !strings.Contains(cfg.BaseURL, "/openai"))
	if useNativeGemini {
		return NewGeminiClient(GeminiConfig{
			APIKey:     cfg.APIKey,
			BaseURL:    cfg.BaseURL,
			Model:      cfg.Model,
			Timeout:    cfg.Timeout,
			HTTPSProxy: cfg.HTTPSProxy,
		})
	}

	httpClient := &http.Client{
		Timeout: cfg.Timeout,
	}
	if cfg.HTTPSProxy != "" {
		if u, err := url.Parse(cfg.HTTPSProxy); err == nil {
			httpClient.Transport = &http.Transport{
				Proxy: http.ProxyURL(u),
			}
		}
	}

	return &Client{
		cfg:        cfg,
		httpClient: httpClient,
		cb:         newCircuitBreaker(),
	}
}

func isGemini(url string) bool {
	return strings.Contains(url, "generativelanguage.googleapis.com")
}

// Message represents a chat message.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall represents a tool call.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// FunctionCall represents a function call.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool represents a tool definition.
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction defines a function tool.
type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ChatRequest is the request payload.
type ChatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Tools       []Tool    `json:"tools,omitempty"`
	Stream      bool      `json:"stream,omitempty"`
	Temperature float64   `json:"temperature,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
}

// ChatResponse is the response payload.
type ChatResponse struct {
	ID      string `json:"id"`
	Choices []struct {
		Index        int     `json:"index"`
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

// Chat sends a chat completion request.
func (c *Client) Chat(ctx context.Context, messages []Message, tools []Tool) (*ChatResponse, error) {
	if !c.cb.allow() {
		return nil, fmt.Errorf("LLM circuit breaker open")
	}
	req := ChatRequest{
		Model:       c.cfg.Model,
		Messages:    messages,
		Tools:       tools,
		MaxTokens:   2048,
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	endpoint := c.cfg.BaseURL + "/chat/completions"

	var resp *http.Response
	var respBody []byte
	const maxRetries = 2
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		httpReq, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("create request: %w", err)
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if c.cfg.APIKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
		}

		resp, err = c.httpClient.Do(httpReq)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !isTransientTransportErr(err) || attempt == maxRetries {
				c.cb.recordFailure()
				return nil, fmt.Errorf("http request (attempt %d): %w", attempt+1, err)
			}
			continue
		}
		respBody, err = io.ReadAll(io.LimitReader(resp.Body, maxLLMResponseBytes))
		resp.Body.Close()
		if err != nil {
			c.cb.recordFailure()
			return nil, fmt.Errorf("read response: %w", err)
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			if attempt == maxRetries {
				c.cb.recordFailure()
				return nil, fmt.Errorf("API error %d (after %d retries): %s", resp.StatusCode, maxRetries, string(respBody))
			}
			continue
		}
		break
	}

	if resp.StatusCode != http.StatusOK {
		c.cb.recordFailure()
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBody))
	}

	var chatResp ChatResponse
	if err := json.Unmarshal(respBody, &chatResp); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}
	c.cb.recordSuccess()
	return &chatResp, nil
}

// SimpleChat is a convenience method for text-only chat.
func (c *Client) SimpleChat(ctx context.Context, systemPrompt, userMessage string) (string, error) {
	messages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userMessage},
	}

	resp, err := c.Chat(ctx, messages, nil)
	if err != nil {
		return "", err
	}

	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no response from LLM")
	}

	return resp.Choices[0].Message.Content, nil
}

// Model returns the configured model name.
func (c *Client) Model() string {
	return c.cfg.Model
}
