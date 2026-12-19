package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"noveleditor/server/internal/config"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
	"strings"
	"testing"
)

func bookFor(t *testing.T, a *API, ch string) sceneBook {
	t.Helper()
	b, e := loadBook(a.DB, "w", ch, "")
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func sceneSave(t *testing.T, a *API, cmd sceneCommand) {
	t.Helper()
	b := bookFor(t, a, cmd.Chapter)
	cmd.Revision = b.page().Revision
	raw, _ := json.Marshal(cmd)
	ctx := canvasRequest("w", string(raw))
	a.PreviewCanvasRelation(context.Background(), ctx)
	var p relationPreview
	if json.Unmarshal(ctx.Response.Body(), &p) != nil || p.ID == "" || p.Operation != cmd.Op {
		t.Fatalf("preview %s %s", cmd.Op, ctx.Response.Body())
	}
	for i := 0; i < 2; i++ {
		c := canvasRequest("w", fmt.Sprintf(`{"previewId":"%s","requestId":"%s"}`, p.ID, p.RequestID))
		a.CommitCanvasRelation(context.Background(), c)
		if c.Response.StatusCode() != 200 {
			t.Fatalf("commit %s %d %s", cmd.Op, c.Response.StatusCode(), c.Response.Body())
		}
	}
}
func sceneFixture(t *testing.T) *API {
	a := New(canvasFixture(t), config.Config{})
	sceneSave(t, a, sceneCommand{Op: "split", Chapter: "a", Parts: []scenePart{{span{0, 1}, "读信", "见信", 1}, {span{1, 3}, "验信", "查印", 5}}})
	return a
}
func TestCanvasSceneBindings(t *testing.T) {
	a := sceneFixture(t)
	b := bookFor(t, a, "a")
	p := b.page()
	if b.Chapter.Body != "📜取信" || len(p.Scenes) != 2 || p.Scenes[0].Quote != "📜" || p.Scenes[1].Binding != "已绑定" || len(p.Gaps) != 0 {
		t.Fatal(p)
	}
	s := p.Scenes[0].ID
	if _, e := a.prepareScene("w", "lease", sceneCommand{Op: "split", Chapter: "a", Revision: p.Revision, Parts: []scenePart{{span{0, 2}, "重叠", "", 1}}}); e == nil {
		t.Fatal("overlap")
	}
	sceneSave(t, a, sceneCommand{Op: "present", Scene: s, Chapter: "a", Event: "e", Role: "occurrence"})
	sceneSave(t, a, sceneCommand{Op: "present", Scene: s, Chapter: "a", Event: "future", Role: "discovery", Label: "印迹异常"})
	sceneSave(t, a, sceneCommand{Op: "split", Chapter: "c", Parts: []scenePart{{span{0, 3}, "回放", "", 0}}})
	later := bookFor(t, a, "c")
	sceneSave(t, a, sceneCommand{Op: "present", Scene: later.rows()[0].ID, Chapter: "c", Event: "e", Role: "flashback", Label: "取信回放"})
	b = bookFor(t, a, "a")
	if len(b.page().Links) != 3 || len(b.page().Events) != 3 {
		t.Fatal(b.page())
	}
	b.Through = "a"
	data, _ := json.Marshal(b.page())
	if strings.Contains(string(data), "未来秘密") || strings.Contains(string(data), "future") || !strings.Contains(string(data), "印迹异常") {
		t.Fatal(string(data))
	}
	if checkCanvasEvent(a.DB, "w", "e", "", true) == nil || checkCanvasEvent(a.DB, "w", "e", "b", false) == nil {
		t.Fatal("unguarded dependency")
	}
	if err := a.DB.Delete(&model.SceneUnit{}, "id=?", s).Error; err == nil {
		t.Fatal("unprotected scene")
	}
	b = bookFor(t, a, "a")
	stale, err := a.prepareScene("w", "lease", sceneCommand{Op: "unbind", Scene: s, Chapter: "a", Revision: b.page().Revision})
	if err != nil {
		t.Fatal(err)
	}
	a.DB.Model(&model.Chapter{}).Where("id=?", "a").Update("body", "正文已变")
	if _, err = a.commitRelation("w", "lease", relationCommit{stale.ID, stale.RequestID}); err != errPreviewChanged {
		t.Fatal(err)
	}
	b = bookFor(t, a, "a")
	if b.page().Scenes[0].Binding != "已失效" {
		t.Fatal(b.page())
	}
}
func TestCanvasSceneTurnsAndOrder(t *testing.T) {
	a := sceneFixture(t)
	r, err := a.writeRelation("w", "", relationInput{FromID: "x", ToID: "y", Kind: "信任"})
	if err != nil {
		t.Fatal(err)
	}
	initial := bookFor(t, a, "a")
	rows := initial.rows()
	for i, v := range []string{"怀疑", "决裂"} {
		sceneSave(t, a, sceneCommand{Op: "turn", Chapter: "a", Scene: rows[i].ID, Relation: r.ID, Kind: v, Event: "e"})
	}
	check := func(ch, scene string, before bool, want string) {
		t.Helper()
		g, err := projectAtScene(a.DB, "w", ch, "", nil, 1, scene, before)
		if err != nil || len(g.Edges) != 1 || g.Edges[0].Value != want {
			t.Fatal(g, err)
		}
	}
	check("a", rows[0].ID, true, "信任")
	check("a", rows[0].ID, false, "怀疑")
	check("a", rows[1].ID, true, "怀疑")
	check("b", "", false, "决裂")
	order := []string{rows[1].ID, rows[0].ID}
	sceneSave(t, a, sceneCommand{Op: "order", Chapter: "a", Order: order})
	check("b", "", false, "怀疑")
	after := bookFor(t, a, "a")
	if after.rows()[0].BodyStart != 1 || after.Chapter.Body != "📜取信" {
		t.Fatal(after.rows())
	}
	if _, err = a.writeRelation("w", r.ID, relationInput{ChapterID: "a", Kind: "和解"}); err != nil {
		t.Fatal(err)
	}
	g, err := projectRelations(a.DB, "w", "a", "", nil, 1)
	if err != nil || !g.Edges[0].Stages[3].Review || g.Edges[0].Value != "和解" {
		t.Fatal(g, err)
	}
	a.DB.Model(&model.SceneUnit{}).Where("id=?", rows[0].ID).Update("status", "locked")
	if reorderCanvasScenes(a.DB, "w", "a", []string{rows[0].ID, rows[1].ID}) == nil {
		t.Fatal("locked")
	}
}
func TestCanvasCauseBatch(t *testing.T) {
	a := New(canvasFixture(t), config.Config{})
	edge := func(f, to string) model.EventCause {
		return model.EventCause{FromEventID: f, ToEventID: to, Kind: "cause"}
	}
	b := bookFor(t, a, "a")
	cmd := sceneCommand{Op: "causes", Chapter: "a", Revision: b.page().Revision, Edges: []model.EventCause{edge("e", "plan"), edge("plan", "future"), edge("future", "e")}}
	if _, err := a.prepareScene("w", "lease", cmd); err == nil || !strings.Contains(err.Error(), "取信 → 计划 → 未来秘密") {
		t.Fatal(err)
	}
	cmd.Edges = cmd.Edges[:2]
	sceneSave(t, a, cmd)
	b = bookFor(t, a, "a")
	g, err := b.causes("e", 1)
	if err != nil || !g.More || len(g.Edges) != 1 {
		t.Fatal(g, err)
	}
	b.Through = "a"
	g, err = b.causes("e", 2)
	if err != nil || g.More || len(g.Events) != 1 || len(g.Edges) != 0 {
		t.Fatal(g, err)
	}
	sceneSave(t, a, sceneCommand{Op: "causes", Chapter: "a", Remove: []string{b.Causes[0].ID}, Edges: []model.EventCause{edge("future", "e")}})
}
func TestCanvasPlanMove(t *testing.T) {
	a := New(canvasFixture(t), config.Config{})
	sceneSave(t, a, sceneCommand{Op: "move_chapter", Chapter: "a", Target: "b", Ord: 7, Event: "plan"})
	start, end := int64(22), int64(23)
	sceneSave(t, a, sceneCommand{Op: "move_story_time", Chapter: "b", Event: "plan", Time: model.StoryTime{Mode: "day", Clock: "day", Start: &start, End: &end}})
	var plan model.Event
	if err := a.DB.First(&plan, "id=?", "plan").Error; err != nil || plan.NarrativeOrd != 7 || plan.ChapterID != "b" || plan.Story.Time.Start == nil || *plan.Story.Time.Start != 22 {
		t.Fatal(plan, err)
	}
}

func TestCanvasSceneAgentScope(t *testing.T) {
	d := canvasFixture(t)
	data, err := canvasProjection(d, "w", canvasQuery{Scope: "through", Through: "a"})
	if err != nil {
		t.Fatal(err)
	}
	round := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var input struct {
			Tools    []llm.Tool
			Messages []llm.Message
		}
		if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
			t.Error(err)
			return
		}
		raw, _ := json.Marshal(input)
		if len(input.Tools) != 4 || strings.Contains(string(raw), "未来秘密") || strings.Contains(string(raw), "draft_chapter_body") {
			t.Error("invalid scene scope")
		}
		round++
		var calls []llm.ToolCall
		switch round {
		case 1:
			calls = []llm.ToolCall{{ID: "read", Type: "function", Function: llm.ToolCallFn{Name: "read_canvas_scenes", Arguments: "{}"}}}
		case 2:
			if !strings.Contains(input.Messages[len(input.Messages)-1].Content, "📜取信") {
				t.Error("missing split source")
			}
			calls = []llm.ToolCall{{ID: "preview", Type: "function", Function: llm.ToolCallFn{Name: "preview_canvas_scene", Arguments: `{"op":"split","parts":[{"start":0,"end":3,"title":"验信"}]}`}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": llm.Message{Role: "assistant", Content: "完成", ToolCalls: calls}}}})
	}))
	defer srv.Close()
	a := New(d, config.Config{LLM: config.LLM{APIKey: "test", BaseURL: srv.URL}})
	ctx := canvasRequest("thread", fmt.Sprintf(`{"instruction":"帮我拆场，不要改正文","storyCanvasView":{"scope":"through","throughChapterId":"a","sceneLens":true,"browseChapterId":"a","viewRevision":"%s"}}`, data.Revision))
	a.RunThread(context.Background(), ctx)
	b := bookFor(t, a, "a")
	if len(b.Scenes) != 0 || b.Chapter.Body != "📜取信" || round != 3 || len(a.relationPreviews.items) != 1 {
		t.Fatal(round, ctx.Response.StatusCode())
	}
}
