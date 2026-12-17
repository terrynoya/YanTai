package agenttool

import (
	"encoding/json"
	"fmt"
	"sync"

	"noveleditor/server/internal/llm"
)

type Risk string

const (
	RiskRead   Risk = "read"
	RiskMutate Risk = "mutate"
	RiskDraft  Risk = "draft"
)

// Result 与 handler.toolOutcome 对齐，便于 SSE 上报。
type Result struct {
	OK       bool
	Summary  string
	Content  string
	Data     map[string]any
	Mutated  bool
	DraftID  string
	DraftTxt string
}

// RunFunc 由 handler 闭包注入运行时上下文。
type RunFunc func(args map[string]any) Result

// Def 一条可对模型暴露的编辑器能力。
type Def struct {
	Name        string
	Description string
	Parameters  map[string]any
	Required    []string
	Domain      string
	Risk        Risk
	IntentTags  []string
	Run         RunFunc
}

// Registry 进程内能力目录。
type Registry struct {
	mu   sync.RWMutex
	defs map[string]Def
	order []string
}

func New() *Registry {
	return &Registry{defs: map[string]Def{}}
}

func (r *Registry) Register(d Def) {
	if d.Name == "" {
		panic("agenttool: empty tool name")
	}
	if d.Run == nil {
		panic("agenttool: nil Run for " + d.Name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.defs[d.Name]; !ok {
		r.order = append(r.order, d.Name)
	}
	r.defs[d.Name] = d
}

func (r *Registry) Specs() []llm.Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]llm.Tool, 0, len(r.order))
	for _, name := range r.order {
		d := r.defs[name]
		out = append(out, d.toLLM())
	}
	return out
}

func (r *Registry) ForIntent(intent string) []llm.Tool {
	if intent == "" || intent == "general" {
		return r.Specs()
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []llm.Tool
	for _, name := range r.order {
		d := r.defs[name]
		if matchIntent(d, intent) {
			out = append(out, d.toLLM())
		}
	}
	if len(out) == 0 {
		return r.Specs()
	}
	return out
}

func matchIntent(d Def, intent string) bool {
	if d.Domain == intent {
		return true
	}
	for _, t := range d.IntentTags {
		if t == intent {
			return true
		}
	}
	switch intent {
	case "create_character":
		return d.Domain == "cast" && d.Risk != RiskDraft
	case "setup":
		return d.Domain == "setup" || d.Name == "list_chapters"
	case "scenes":
		return d.Domain == "scenes" || d.Name == "list_chapters" || d.Name == "upsert_outline" || d.Name == "list_characters"
	case "draft":
		return d.Risk == RiskDraft || d.Name == "list_characters" || d.Name == "list_chapters" ||
			d.Name == "upsert_outline" || d.Name == "analyze" || d.Domain == "scenes" ||
			d.Name == "draft_scene_body"
	case "analyze":
		return d.Risk == RiskRead && (d.Domain == "body" || d.Domain == "scenes" || d.Name == "list_characters" || d.Name == "list_chapters" || d.Name == "analyze" || d.Name == "get_work_setup")
	default:
		return false
	}
}

func (r *Registry) Exec(name string, argsJSON string) Result {
	r.mu.RLock()
	d, ok := r.defs[name]
	r.mu.RUnlock()
	if !ok {
		return Result{OK: false, Summary: "未知工具 " + name, Content: "unknown tool"}
	}
	var args map[string]any
	_ = json.Unmarshal([]byte(argsJSON), &args)
	if args == nil {
		args = map[string]any{}
	}
	return d.Run(args)
}

func (r *Registry) Has(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.defs[name]
	return ok
}

func (d Def) toLLM() llm.Tool {
	props := d.Parameters
	if props == nil {
		props = map[string]any{}
	}
	params := map[string]any{"type": "object", "properties": props}
	if len(d.Required) > 0 {
		params["required"] = d.Required
	}
	return llm.Tool{
		Type: "function",
		Function: llm.ToolSpec{
			Name:        d.Name,
			Description: d.Description,
			Parameters:  params,
		},
	}
}

// MustUnique 测试用：确保已注册数量。
func (r *Registry) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.defs)
}

func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

func Errf(summary, content string) Result {
	return Result{OK: false, Summary: summary, Content: content}
}

func Okf(summary, content string) Result {
	return Result{OK: true, Summary: summary, Content: content}
}

func MustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error())
	}
	return string(b)
}
