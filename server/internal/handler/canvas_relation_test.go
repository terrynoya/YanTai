package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/test/mock"
	"github.com/cloudwego/hertz/pkg/route/param"
	"noveleditor/server/internal/config"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

func canvasRequest(id, raw string) *app.RequestContext {
	c := app.NewContext(1)
	c.SetConn(mock.NewConn(""))
	c.Params = param.Params{{Key: "id", Value: id}}
	c.Request.Header.SetMethod("POST")
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Lease-Id", "lease")
	c.Request.SetBody([]byte(raw))
	c.Request.Header.SetContentLength(len(raw))
	return c
}

func TestCanvasRelationsBackfill(t *testing.T) {
	d := canvasFixture(t)
	a := New(d, config.Config{})
	r, err := a.writeRelation("w", "", relationInput{FromID: "x", ToID: "y", Kind: "信任"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.writeRelation("w", r.ID, relationInput{ChapterID: "c", Kind: "和解"}); err != nil {
		t.Fatal(err)
	}
	c := canvasRequest("w", fmt.Sprintf(`{"relationId":"%s","chapterId":"b","kind":"怀疑","note":"印尾","eventId":"e"}`, r.ID))
	a.PreviewCanvasRelation(context.Background(), c)
	var p relationPreview
	if json.Unmarshal(c.Response.Body(), &p) != nil || p.Before != "信任" || !strings.Contains(p.Impact, "第 3 章") || !strings.Contains(p.Evidence, "跨章") {
		t.Fatal(string(c.Response.Body()))
	}
	req := relationCommit{p.ID, p.RequestID}
	if _, err = a.commitRelation("w", "other", req); err == nil {
		t.Fatal("lease")
	}
	res, err := a.commitRelation("w", "lease", req)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := a.commitRelation("w", "lease", req); err != nil || res != again {
		t.Fatal(again, err)
	}
	if _, err = a.commitRelation("w", "lease", relationCommit{"other", p.RequestID}); err == nil {
		t.Fatal("duplicate request")
	}
	g, err := projectRelations(d, "w", "b", "", []string{"x"}, 1)
	raw, _ := json.Marshal(g)
	if err != nil || strings.Contains(string(raw), "和解") || len(g.Edges) != 1 || g.Edges[0].Change != "changed" || len(g.Edges[0].Stages) != 2 || g.Edges[0].Stages[1].Evidence.Title != "取信" {
		t.Fatal(string(raw), err)
	}
	patch := relationPatch{RelationID: r.ID, relationInput: relationInput{ChapterID: "b", Kind: "疏远"}}
	if _, err = a.prepareRelation("w", "lease", patch); err == nil {
		t.Fatal("implicit replace")
	}
	patch.ReplaceID = g.Edges[0].Stages[1].ID
	p, err = a.prepareRelation("w", "lease", patch)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.commitRelation("w", "lease", relationCommit{p.ID, p.RequestID}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.prepareRelation("w", "lease", patch); err == nil {
		t.Fatal("stale replace")
	}
	g, err = projectRelations(d, "w", "c", "", nil, 1)
	if err != nil || g.Edges[0].Before != "疏远" || g.Edges[0].Value != "和解" || len(g.Edges[0].Stages) != 3 {
		t.Fatal(g, err)
	}
}
func TestCanvasRelationAtomicity(t *testing.T) {
	d := canvasFixture(t)
	a := New(d, config.Config{})
	patch := relationPatch{relationInput: relationInput{ChapterID: "a", FromID: "x", ToID: "y", Kind: "朋友"}, Through: "b"}
	for _, key := range []string{"future", "plan", "abstract", "missing"} {
		patch.EventID = key
		if _, err := a.prepareRelation("w", "lease", patch); err == nil {
			t.Fatal(key)
		}
	}
	patch.EventID = "e"
	p, err := a.prepareRelation("w", "lease", patch)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Exec("CREATE TRIGGER fail_receipt BEFORE INSERT ON canvas_changes BEGIN SELECT RAISE(ABORT,'rollback'); END;").Error; err != nil {
		t.Fatal(err)
	}
	if _, err = a.commitRelation("w", "lease", relationCommit{p.ID, p.RequestID}); err == nil {
		t.Fatal("expected rollback")
	}
	for _, m := range []any{&model.Relation{}, &model.StateLedger{}, &model.CanvasChange{}, &model.RelationStageSource{}, &model.GenerationDraft{}} {
		var n int64
		if err = d.Model(m).Count(&n).Error; err != nil || n != 0 {
			t.Fatal(n, err)
		}
	}
	d.Exec("UPDATE events SET title='changed' WHERE id='e'")
	if _, err = a.commitRelation("w", "lease", relationCommit{p.ID, p.RequestID}); err != errPreviewChanged {
		t.Fatal(err)
	}
}
func TestCanvasRelationCandidate(t *testing.T) {
	d := canvasFixture(t)
	data, err := canvasProjection(d, "w", canvasQuery{Scope: "author"})
	if err != nil {
		t.Fatal(err)
	}
	round := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Tools    []llm.Tool
			Messages []llm.Message
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			return
		}
		raw, _ := json.Marshal(input)
		if strings.Contains(string(raw), "未来秘密") || strings.Contains(string(raw), "draft_chapter_body") || strings.Contains(string(raw), "save_relation") || len(input.Tools) != 4 {
			t.Errorf("unsafe context or catalog %d", len(input.Tools))
		}
		round++
		var calls []llm.ToolCall
		switch round {
		case 1:
			calls = []llm.ToolCall{{ID: "a", Type: "function", Function: llm.ToolCallFn{Name: "read_story_canvas", Arguments: "{}"}}}
		case 2:
			calls = []llm.ToolCall{{ID: "b", Type: "function", Function: llm.ToolCallFn{Name: "preview_canvas_relation", Arguments: `{"fromId":"x","toId":"y","kind":"盟友","eventId":"e"}`}}}
		case 3:
			if !strings.Contains(input.Messages[len(input.Messages)-1].Content, "未写入") {
				t.Error(input.Messages[len(input.Messages)-1].Content)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": llm.Message{Role: "assistant", Content: "完成", ToolCalls: calls}}}})
	}))
	defer srv.Close()
	a := New(d, config.Config{LLM: config.LLM{APIKey: "test", BaseURL: srv.URL}})
	c := canvasRequest("thread", fmt.Sprintf(`{"instruction":"根据选中事件添加关系，林川对苏晚为盟友，不要改正文","storyCanvasView":{"scope":"author","relationLens":true,"eventId":"e","browseChapterId":"a","viewRevision":"%s"}}`, data.Revision))
	a.RunThread(context.Background(), c)
	var count int64
	d.Model(&model.Relation{}).Count(&count)
	var ch model.Chapter
	d.First(&ch, "id=?", "a")
	if count != 0 || round != 3 || len(a.relationPreviews.items) != 1 || ch.Body != "📜取信" {
		t.Fatal(count, round, c.Response.StatusCode())
	}
}

func TestCanvasRelationDirections(t *testing.T) {
	d := canvasFixture(t)
	a := New(d, config.Config{})
	for _, row := range []relationInput{
		{FromID: "x", ToID: "y", Kind: "盟友"},
		{FromID: "x", ToID: "y", Kind: "信任", ChapterID: "b"},
		{FromID: "y", ToID: "x", Kind: "担忧", ChapterID: "c"},
		{FromID: "z", ToID: "y", Kind: "好友"},
	} {
		if _, err := a.writeRelation("w", "", row); err != nil {
			t.Fatal(err)
		}
	}
	g, err := projectRelations(d, "w", "b", "a", []string{"x"}, 1)
	if err != nil || len(g.Edges) != 2 || len(g.Tracks) != 2 {
		t.Fatal(err, g)
	}
	for _, e := range g.Edges {
		if e.From != "x" || e.To != "y" || e.Value == "信任" && e.Change != "new" {
			t.Fatal(e)
		}
	}
	g, err = projectRelations(d, "w", "c", "a", []string{"x"}, 2)
	if err != nil || len(g.Edges) != 4 || len(g.Tracks) != 3 {
		t.Fatal(err, g)
	}
	if _, err = projectRelations(d, "w", "b", "c", nil, 1); err == nil {
		t.Fatal("future comparison")
	}
}
