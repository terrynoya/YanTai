package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/test/mock"
	"github.com/cloudwego/hertz/pkg/route/param"

	"noveleditor/server/internal/config"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

func TestRelationIntent(t *testing.T) {
	for instruction, want := range map[string]string{
		"根据人物关系改写第二章正文":         "draft",
		"不要改角色关系，看看现在的关系":       "relations_read",
		"关系演变，先是好友后反目":          "relations",
		"帮我改角色关系演变":             "relations",
		"根据正文和章纲补全人物关系演变，不要改正文": "relations",
		"添加角色关系，第一章是好友，第二章反目":   "relations",
		"请改写角色关系演变":             "relations",
		"把林川和苏晚从好友改成反目":         "relations",
		"查看角色关系演变":              "relations_read",
		"只分析两人关系，不要修改":          "relations_read",
		"两人关系如何变化？":             "relations_read",
		"按角色关系续写本章正文":           "draft",
		"添加角色林晚":                "create_character",
	} {
		if got := detectInstructionIntent(instruction); got != want {
			t.Errorf("%s: %s want %s", instruction, got, want)
		}
	}
	if relationIntent("把这条改成死敌", true) != "relations" || relationIntent("添加角色周某", true) != "" {
		t.Fatal("incorrect selection context routing")
	}
	for _, intent := range []string{"relations", "relations_read"} {
		rc := agentRunCtx{Intent: intent}
		for _, name := range []string{"draft_chapter_body", "draft_scene_body", "update_character", "upsert_outline", "create_character"} {
			if result := rc.execTool(name, "{}"); result.OK || result.Mutated || !strings.Contains(result.Summary, "不允许") {
				t.Fatalf("%s: %s was allowed", intent, name)
			}
		}
		if intent == "relations_read" && rc.execTool("save_relation", "{}").OK {
			t.Fatal("analysis must be read only")
		}
	}
}

func TestAgentRelationRunDoesNotDraft(t *testing.T) {
	d := timelineDB(t)
	for _, row := range []any{
		&model.Work{ID: "w", Title: "演变"},
		&model.AgentThread{ID: "thread", WorkID: "w", ChapterID: "a"},
		&model.WorkLease{WorkID: "w", LeaseID: "lease", Until: time.Now().Add(time.Hour)},
		&model.Character{ID: "x", WorkID: "w", Name: "林川"},
		&model.Character{ID: "y", WorkID: "w", Name: "苏晚"},
		&model.Relation{ID: "r", WorkID: "w", FromID: "x", ToID: "y", Kind: "好友"},
	} {
		if err := d.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var before []model.Chapter
	d.Order("idx").Find(&before)
	round := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools    []llm.Tool
			Messages []llm.Message
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		round++
		allowed := map[string]bool{}
		for _, tool := range req.Tools {
			allowed[tool.Function.Name] = true
		}
		if !allowed["save_relation"] || allowed["draft_chapter_body"] || allowed["draft_scene_body"] {
			t.Errorf("unexpected tools: %v", allowed)
		}
		last := req.Messages[len(req.Messages)-1].Content
		var calls []llm.ToolCall
		call := func(name, args string) {
			calls = append(calls, llm.ToolCall{ID: fmt.Sprint(round), Type: "function", Function: llm.ToolCallFn{Name: name, Arguments: args}})
		}
		switch round {
		case 1:
			call("draft_chapter_body", "{}")
		case 2:
			if !strings.Contains(last, "不允许") {
				t.Errorf("draft not rejected: %s", last)
			}
			call("list_relations", "{}")
		case 3:
			if !strings.Contains(last, "好友") || !strings.Contains(last, `"chapterId":"b"`) {
				t.Errorf("missing selection: %s", last)
			}
			call("save_relation", `{"relationId":"r","chapterId":"b","kind":"反目","note":"信件被换"}`)
		case 4:
			call("save_relation", `{"relationId":"r","chapterId":"c","kind":"和解"}`)
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": llm.Message{Role: "assistant", Content: "完成", ToolCalls: calls}}}})
	}))
	defer provider.Close()
	a := New(d, config.Config{LLM: config.LLM{APIKey: "test", BaseURL: provider.URL}})
	c := app.NewContext(1)
	c.SetConn(mock.NewConn(""))
	c.Params = param.Params{{Key: "id", Value: "thread"}}
	c.Request.Header.SetMethod("POST")
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Lease-Id", "lease")
	body := []byte(`{"instruction":"修改角色关系演变，本章反目，第三章和解","relationView":{"relationId":"r","chapterId":"b"},"citationIds":["rel:r"]}`)
	c.Request.SetBody(body)
	c.Request.Header.SetContentLength(len(body))
	a.RunThread(context.Background(), c)
	var facts []model.StateLedger
	d.Where("relation_id='r' AND status='active'").Order("from_chapter").Find(&facts)
	if round != 5 || len(facts) != 2 || facts[0].Value != "反目" || facts[1].Value != "和解" {
		t.Fatalf("rounds %d, status %d, facts %+v", round, c.Response.StatusCode(), facts)
	}
	var after []model.Chapter
	d.Order("idx").Find(&after)
	if digest(before) != digest(after) {
		t.Fatal("chapters changed")
	}
	var count int64
	d.Model(&model.GenerationDraft{}).Count(&count)
	if count != 0 {
		t.Fatal("unwanted draft")
	}
	rc := agentRunCtx{API: a, Intent: "relations", Work: model.Work{ID: "w"}}
	if rc.execTool("save_relation", `{"relationId":"r","chapterId":"b","kind":"疏远"}`).OK {
		t.Fatal("blind overwrite")
	}
	out := rc.execTool("save_relation", fmt.Sprintf(`{"relationId":"r","chapterId":"b","kind":"疏远","replaceId":"%s"}`, facts[0].ID))
	if !out.OK || !out.Mutated || out.Data["relation"] == nil {
		t.Fatal(out)
	}
}
