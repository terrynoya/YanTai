package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"noveleditor/server/internal/config"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Client struct {
	Provider    string
	BaseURL     string
	APIKey      string
	Model       string
	MaxTokens   int
	Temperature float64
	HTTP        *http.Client
}

func New(cfg config.LLM) *Client {
	return &Client{
		Provider:    cfg.Provider,
		BaseURL:     cfg.BaseURL,
		APIKey:      cfg.APIKey,
		Model:       cfg.Model,
		MaxTokens:   cfg.MaxTokens,
		Temperature: cfg.Temperature,
		HTTP:        &http.Client{Timeout: 0},
	}
}

func (c *Client) Enabled() bool {
	return c != nil && strings.TrimSpace(c.APIKey) != "" && strings.TrimSpace(c.BaseURL) != ""
}

func (c *Client) Stream(ctx context.Context, messages []Message, onDelta func(string) error) (string, error) {
	if !c.Enabled() {
		return stubStream(ctx, messages, onDelta)
	}
	payload := map[string]any{
		"model":    c.Model,
		"stream":   true,
		"messages": messages,
	}
	if c.MaxTokens > 0 {
		payload["max_tokens"] = c.MaxTokens
	}
	if c.Temperature > 0 {
		payload["temperature"] = c.Temperature
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("模型接口 %d: %s", resp.StatusCode, truncate(string(b), 400))
	}
	var out strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta.Content
		if delta == "" {
			continue
		}
		out.WriteString(delta)
		if err := onDelta(delta); err != nil {
			return out.String(), err
		}
	}
	return out.String(), sc.Err()
}

func stubStream(ctx context.Context, messages []Message, onDelta func(string) error) (string, error) {
	var instruction string
	if n := len(messages); n > 0 {
		instruction = messages[n-1].Content
	}
	text := "【离线预览】config.yaml 中 llm.api_key 为空，未调用 DeepSeek。\n\n夜色压着窗纸。被框选进引用篮的设定已随请求到达服务端，由服务端重新读库，而不是信任前端原文。\n\n" +
		"作者指令摘要：\n" + truncate(instruction, 280) + "\n\n灯塔的风比潮水更早抵达。他站在栏杆内侧，听见自己的心跳和远处的潮，一时分不清哪边更急。"
	var out strings.Builder
	for _, r := range []rune(text) {
		select {
		case <-ctx.Done():
			return out.String(), ctx.Err()
		default:
		}
		s := string(r)
		out.WriteString(s)
		if err := onDelta(s); err != nil {
			return out.String(), err
		}
		time.Sleep(8 * time.Millisecond)
	}
	return out.String(), nil
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	rs := []rune(s)
	return string(rs[:n]) + "…"
}
