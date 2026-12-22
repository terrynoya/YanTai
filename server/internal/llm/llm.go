package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"noveleditor/server/internal/config"
)

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function ToolCallFn   `json:"function"`
}

type ToolCallFn struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Tool struct {
	Type     string   `json:"type"`
	Function ToolSpec `json:"function"`
}

type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type ChatResult struct {
	Content      string
	ToolCalls    []ToolCall
	FinishReason string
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

func (c *Client) Chat(ctx context.Context, messages []Message, tools []Tool) (ChatResult, error) {
	if !c.Enabled() {
		return stubChat(messages, tools), nil
	}
	payload := map[string]any{
		"model":    c.Model,
		"stream":   false,
		"messages": messages,
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = "auto"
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
		return ChatResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return ChatResult{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return ChatResult{}, fmt.Errorf("模型接口 %d: %s", resp.StatusCode, truncate(string(raw), 400))
	}
	var parsed struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   string     `json:"content"`
				ToolCalls []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ChatResult{}, err
	}
	if len(parsed.Choices) == 0 {
		return ChatResult{}, fmt.Errorf("模型无返回")
	}
	ch := parsed.Choices[0]
	return ChatResult{
		Content:      strings.TrimSpace(ch.Message.Content),
		ToolCalls:    ch.Message.ToolCalls,
		FinishReason: ch.FinishReason,
	}, nil
}

func (c *Client) Stream(ctx context.Context, messages []Message, onDelta func(string) error) (string, error) {
	return c.StreamLimit(ctx, messages, c.MaxTokens, onDelta)
}

func (c *Client) StreamLimit(ctx context.Context, messages []Message, maxTokens int, onDelta func(string) error) (string, error) {
	if !c.Enabled() {
		return stubStream(ctx, messages, onDelta)
	}
	payload := map[string]any{
		"model":    c.Model,
		"stream":   true,
		"messages": messages,
	}
	if maxTokens > 0 {
		payload["max_tokens"] = maxTokens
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
					Content string `json:"content"`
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

func stubChat(messages []Message, tools []Tool) ChatResult {
	var instruction string
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" && messages[i].Content != "" {
			instruction = extractAuthorInstruction(messages[i].Content)
			break
		}
	}
	// 若上一轮已是 tool 结果，给一句收尾
	if len(messages) > 0 && messages[len(messages)-1].Role == "tool" {
		return ChatResult{Content: "已按指示执行完毕（离线 stub）。可在角色台 / 章纲 / 正文查看结果。", FinishReason: "stop"}
	}
	lower := instruction
	if looksLikeCreateChars(lower) && hasTool(tools, "create_character") {
		names := guessCharacterNames(lower)
		n := guessCreateCount(lower)
		if len(names) == 0 {
			for i := 0; i < n; i++ {
				names = append(names, fmt.Sprintf("新角色%d", i+1))
			}
		}
		if len(names) > n && n > 0 {
			names = names[:n]
		}
		var calls []ToolCall
		for i, name := range names {
			if i >= 4 {
				break
			}
			args, _ := json.Marshal(map[string]string{"name": name, "role": "", "bio": ""})
			calls = append(calls, ToolCall{
				ID:   fmt.Sprintf("stub_create_%d", i+1),
				Type: "function",
				Function: ToolCallFn{Name: "create_character", Arguments: string(args)},
			})
		}
		return ChatResult{ToolCalls: calls, FinishReason: "tool_calls"}
	}
	if looksLikeDraft(lower) && hasTool(tools, "draft_chapter_body") {
		args, _ := json.Marshal(map[string]any{"maxChars": 800})
		return ChatResult{
			ToolCalls: []ToolCall{{
				ID: "stub_draft_1", Type: "function",
				Function: ToolCallFn{Name: "draft_chapter_body", Arguments: string(args)},
			}},
			FinishReason: "tool_calls",
		}
	}
	if hasTool(tools, "analyze") && (strings.Contains(lower, "检查") || strings.Contains(lower, "矛盾") || strings.Contains(lower, "分析")) {
		args, _ := json.Marshal(map[string]string{"focus": instruction})
		return ChatResult{
			ToolCalls: []ToolCall{{
				ID: "stub_analyze_1", Type: "function",
				Function: ToolCallFn{Name: "analyze", Arguments: string(args)},
			}},
			FinishReason: "tool_calls",
		}
	}
	return ChatResult{
		Content:      "【离线】未配置 llm.api_key。可以说「增加角色林晚、程野」演示建库，或「扩写本章」演示起草正文。",
		FinishReason: "stop",
	}
}

func extractAuthorInstruction(userContent string) string {
	const mark = "【作者指示】"
	if i := strings.Index(userContent, mark); i >= 0 {
		rest := userContent[i+len(mark):]
		rest = strings.TrimPrefix(rest, "（必须优先执行）")
		return strings.TrimSpace(rest)
	}
	return strings.TrimSpace(userContent)
}

func looksLikeCreateChars(s string) bool {
	hasChar := strings.Contains(s, "角色") || strings.Contains(s, "人物") || strings.Contains(s, "角色库")
	hasAdd := strings.Contains(s, "增加") || strings.Contains(s, "添加") || strings.Contains(s, "新建") ||
		strings.Contains(s, "创建") || strings.Contains(s, "加一个") || strings.Contains(s, "加1个")
	return hasChar && hasAdd
}

func looksLikeDraft(s string) bool {
	keys := []string{"扩写", "续写", "改写", "写一章", "写本章", "起草", "生成正文", "写正文", "写一段", "补写"}
	for _, k := range keys {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func guessCreateCount(s string) int {
	re := regexp.MustCompile(`([0-9一二两三四五六七八九十]+)\s*个\s*角色`)
	if m := re.FindStringSubmatch(s); len(m) == 2 {
		return parseZhCount(m[1])
	}
	re2 := regexp.MustCompile(`增加\s*([0-9一二两三四五六七八九十]+)\s*个`)
	if m := re2.FindStringSubmatch(s); len(m) == 2 {
		return parseZhCount(m[1])
	}
	if strings.Contains(s, "一个角色") || strings.Contains(s, "1个角色") || strings.Contains(s, "一名") {
		return 1
	}
	return 1
}

func parseZhCount(s string) int {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		if n > 4 {
			return 4
		}
		return n
	}
	m := map[string]int{"一": 1, "二": 2, "两": 2, "三": 3, "四": 4, "五": 4, "六": 4, "七": 4, "八": 4, "九": 4, "十": 4}
	if n, ok := m[s]; ok {
		return n
	}
	return 1
}

func guessCharacterNames(s string) []string {
	// 只在冒号后的名单里猜，避免把「角色库」「增加」拆成名
	tail := s
	if i := strings.Index(s, "："); i >= 0 {
		tail = s[i+len("："):]
	} else if i := strings.Index(s, ":"); i >= 0 {
		tail = s[i+1:]
	} else {
		return nil
	}
	var out []string
	tail = strings.ReplaceAll(tail, "，", "、")
	tail = strings.ReplaceAll(tail, ",", "、")
	for _, part := range strings.Split(tail, "、") {
		part = strings.TrimSpace(part)
		part = strings.TrimPrefix(part, "角色")
		part = strings.TrimSpace(part)
		if i := strings.IndexAny(part, "（("); i > 0 {
			part = strings.TrimSpace(part[:i])
		}
		rs := []rune(part)
		if len(rs) >= 2 && len(rs) <= 4 && !strings.ContainsAny(part, "的了在把将帮我到库中个增减") {
			out = append(out, part)
		}
	}
	return out
}

func hasTool(tools []Tool, name string) bool {
	for _, t := range tools {
		if t.Function.Name == name {
			return true
		}
	}
	return false
}

func stubStream(ctx context.Context, messages []Message, onDelta func(string) error) (string, error) {
	var instruction string
	if n := len(messages); n > 0 {
		instruction = messages[n-1].Content
	}
	text := "【离线草稿】夜色压着窗纸。引用材料已由服务端重读。\n\n作者指示：\n" +
		truncate(instruction, 280) + "\n\n灯塔的风比潮水更早抵达。他站在栏杆内侧，听见自己的心跳和远处的潮。"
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
		time.Sleep(4 * time.Millisecond)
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
