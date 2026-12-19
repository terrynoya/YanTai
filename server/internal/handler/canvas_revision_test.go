package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"noveleditor/server/internal/config"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

func revisionFixture(t *testing.T) (*API, revisionInput) {
	t.Helper()
	a := New(canvasFixture(t), config.Config{})
	if err := a.DB.Model(&model.Chapter{}).Where("id=?", "a").Updates(map[string]any{"body": " \n📜取信。  验信\r\n ", "status": "draft"}).Error; err != nil {
		t.Fatal(err)
	}
	sceneSave(t, a, sceneCommand{Op: "split", Chapter: "a", Parts: []scenePart{{span{2, 6}, "取信", "取信", 1}, {span{8, 10}, "验信", "验信", 4}}})
	b := bookFor(t, a, "a")
	return a, revisionInput{Chapter: "a", Scene: b.rows()[0].ID, Revision: digest(b), Summary: "替她隐瞒", Replacement: " 📜取信后沉默。\n"}
}
func TestRevisionSpliceUndo(t *testing.T) {
	a, in := revisionFixture(t)
	before := bookFor(t, a, "a")
	p, err := a.previewRevision(context.Background(), "w", "lease", in)
	if err != nil || len(p.Items) != 2 {
		t.Fatal(p, err)
	}
	req := revisionCommit{Request: "test", Preview: p.ID, Selected: []string{"body"}}
	if _, err = a.commitRevision("w", "lease", req, ""); err == nil {
		t.Fatal("missing dependency")
	}
	req.Selected = append(req.Selected, "outline")
	r, err := a.commitRevision("w", "lease", req, "")
	if err != nil {
		t.Fatal(err)
	}
	after := bookFor(t, a, "a")
	if after.Chapter.Body != " \n"+in.Replacement+"  验信\r\n " || after.page().Scenes[1].Quote != "验信" || after.page().Scenes[1].Binding != "已绑定" || after.rows()[0].Summary != in.Summary {
		t.Fatal(after.page(), after.Chapter.Body)
	}
	if again, err := a.commitRevision("w", "lease", req, ""); err != nil || again.ID != r.ID {
		t.Fatal(again, err)
	}
	if _, err = a.commitRevision("w", "lease", revisionCommit{Request: "undo"}, r.ID); err != nil {
		t.Fatal(err)
	}
	restored := bookFor(t, a, "a")
	if restored.Chapter.Body != before.Chapter.Body || restored.rows()[0].Summary != "取信" || restored.rows()[1].BodyStart != 8 || restored.page().Scenes[0].Binding != "已绑定" {
		t.Fatal(restored.page())
	}
}
func TestRevisionGuards(t *testing.T) {
	for _, which := range []string{"lease", "expired", "overlap", "locked", "changed", "missing", "confirmed", "rollback", "evidence", "turn"} {
		t.Run(which, func(t *testing.T) {
			a, in := revisionFixture(t)
			p, err := a.previewRevision(context.Background(), "w", "lease", in)
			if err != nil {
				t.Fatal(err)
			}
			db := a.DB
			switch which {
			case "lease":
				db.Exec("UPDATE work_leases SET lease_id='other'")
			case "expired":
				db.Model(&model.CanvasPreview{}).Where("id=?", p.ID).Update("expires_at", time.Now().Add(-time.Hour))
			case "locked":
				db.Exec("UPDATE scene_units SET status='locked'")
			case "overlap":
				db.Exec("UPDATE scene_units SET body_start=3 WHERE ord=1")
			case "missing":
				db.Exec("DELETE FROM scene_bindings")
			case "confirmed":
				db.Exec("UPDATE chapters SET status='confirmed' WHERE id='a'")
			case "changed":
				db.Exec("UPDATE chapters SET body='后写内容' WHERE id='a'")
			case "evidence":
				db.Exec("UPDATE events SET summary='变化' WHERE id='e'")
			case "rollback":
				db.Exec("CREATE TRIGGER refuse BEFORE INSERT ON canvas_changes BEGIN SELECT RAISE(ABORT,'aborted');END;")
			case "turn":
				db.Create(&model.SceneRelationTurn{ID: "new", SceneID: in.Scene, WorkID: "w", Status: "active"})
			}
			b := bookFor(t, a, "a")
			if _, err = a.commitRevision("w", "lease", revisionCommit{Request: "req", Preview: p.ID, Selected: []string{"outline", "body"}}, ""); err == nil {
				t.Fatal("unsafe write")
			}
			next := bookFor(t, a, "a")
			if digest(b) != digest(next) {
				t.Fatal("partial write")
			}
			var n int64
			db.Model(&model.ChapterVersion{}).Count(&n)
			if n != 0 {
				t.Fatal("snapshot not rolled back")
			}
		})
	}
}
func TestRevisionGenerator(t *testing.T) {
	a, in := revisionFixture(t)
	in.Replacement = ""
	in.Generate = true
	if _, err := a.previewRevision(context.Background(), "w", "lease", in); err == nil {
		t.Fatal("offline")
	}
	for _, mode := range []string{"none", "wrong", "extra", "ok", "stale"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Messages []llm.Message
					Tools    []llm.Tool
				}
				json.NewDecoder(r.Body).Decode(&req)
				if len(req.Tools) != 1 || req.Tools[0].Function.Name != "propose_scene_text" || strings.Contains(req.Messages[1].Content, "未来秘密") {
					t.Error("unsafe context")
				}
				call := llm.ToolCall{ID: "t", Type: "function", Function: llm.ToolCallFn{Name: "propose_scene_text", Arguments: `{"text":"遮住印痕","reason":"替她隐瞒"}`}}
				if mode == "extra" {
					call.Function.Arguments = `{"sceneId":"c","text":"替换","reason":"test"}`
				}
				if mode == "wrong" {
					call.Function.Name = "draft_chapter_body"
				}
				if mode == "stale" {
					a.DB.Exec("UPDATE scene_units SET summary='其他人修改' WHERE id=?", in.Scene)
				}
				calls := []llm.ToolCall{call}
				if mode == "none" {
					calls = nil
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": llm.Message{Role: "assistant", ToolCalls: calls}}}})
			}))
			defer srv.Close()
			client := New(a.DB, config.Config{LLM: config.LLM{APIKey: "test", BaseURL: srv.URL}})
			v, err := client.previewRevision(context.Background(), "w", "lease", in)
			if mode == "ok" || mode == "stale" {
				if err != nil || v.Stale != (mode == "stale") || len(v.Diff) == 0 {
					t.Fatal(err, v)
				}
			} else if err == nil {
				t.Fatal("invalid tool accepted")
			}
		})
	}
	var n int64
	a.DB.Model(&model.GenerationDraft{}).Count(&n)
	if n != 0 {
		t.Fatal("ordinary draft created")
	}
}
func TestRevisionSelective(t *testing.T) {
	a, in := revisionFixture(t)
	r, err := a.writeRelation("w", "", relationInput{FromID: "x", ToID: "y", Kind: "信任"})
	if err != nil {
		t.Fatal(err)
	}
	sceneSave(t, a, sceneCommand{Op: "present", Scene: in.Scene, Chapter: "a", Event: "e", Role: "occurrence"})
	b := bookFor(t, a, "a")
	in.Revision = digest(b)
	in.Relation = r.ID
	in.Value = "怀疑"
	p, err := a.previewRevision(context.Background(), "w", "lease", in)
	if err != nil {
		t.Fatal(err)
	}
	req := revisionCommit{Request: "take", Preview: p.ID, Selected: []string{"outline", "turn"}, Keep: []string{"body"}}
	result, err := a.commitRevision("w", "lease", req, "")
	if err != nil {
		t.Fatal(err)
	}
	after := bookFor(t, a, "a")
	if after.Chapter.Body != b.Chapter.Body || len(after.Turns) != 1 {
		t.Fatal("wrong selection")
	}
	req.Selected = []string{"outline"}
	if _, err = a.commitRevision("w", "lease", req, ""); !errors.Is(err, errRevisionConflict) {
		t.Fatal(err)
	}
	a.DB.Exec("UPDATE chapters SET body='新稿' WHERE id='a'")
	if _, err = a.commitRevision("w", "lease", revisionCommit{Request: "undo"}, result.ID); !errors.Is(err, errRevisionConflict) {
		t.Fatal(err)
	}
}

func TestRevisionHTTPRecovery(t *testing.T) {
	a, in := revisionFixture(t)
	ctx := context.Background()
	status := func(key string) map[string]any {
		c := canvasRequest("w", "")
		c.Request.Header.SetMethod("GET")
		c.Request.SetRequestURI("/revisions?" + key)
		a.RevisionStatus(ctx, c)
		var data map[string]any
		if c.Response.StatusCode() != 200 || json.Unmarshal(c.Response.Body(), &data) != nil {
			t.Fatal(string(c.Response.Body()))
		}
		return data
	}
	q := "chapterId=a&sceneId=" + in.Scene
	view := status(q)
	if view["context"] == nil {
		t.Fatal(view)
	}
	c := canvasRequest("w", fmt.Sprintf(`{"kind":"revise_scene","chapterId":"a","sceneId":"%s","revision":"%s","summary":"替她隐瞒","replacement":"改稿"}`, in.Scene, in.Revision))
	a.PreviewCanvasRelation(ctx, c)
	var p revisionView
	if json.Unmarshal(c.Response.Body(), &p) != nil || p.ID == "" {
		t.Fatal(string(c.Response.Body()))
	}
	a = New(a.DB, config.Config{})
	if status(q)["preview"] == nil {
		t.Fatal("lost persisted preview")
	}
	req := fmt.Sprintf(`{"requestId":"request","previewId":"%s","selectedItemIds":["outline","body"]}`, p.ID)
	bad := canvasRequest("w", strings.TrimSuffix(req, "}")+`,"body":"绕过候选"}`)
	a.CommitCanvasRelation(ctx, bad)
	if bad.Response.StatusCode() != 400 {
		t.Fatal("unexpected commit fields accepted")
	}
	c = canvasRequest("w", req)
	a.CommitCanvasRelation(ctx, c)
	if c.Response.StatusCode() != 200 {
		t.Fatal(string(c.Response.Body()))
	}
	if status("requestId=request")["receipt"] == nil {
		t.Fatal("missing receipt")
	}
	current := status(q)
	if current["undoId"] == nil || current["conflict"] != false || current["preview"] != nil {
		t.Fatal(current)
	}
	a.DB.Exec("UPDATE chapters SET body='另稿' WHERE id='a'")
	if status(q)["previousText"] != "改稿" {
		t.Fatal("no conflict comparison")
	}
}
func TestRevisionAgentPermissions(t *testing.T) {
	a, in := revisionFixture(t)
	projection, err := canvasProjection(a.DB, "w", canvasQuery{Scope: "author"})
	if err != nil {
		t.Fatal(err)
	}
	round := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools    []llm.Tool
			Messages []llm.Message
		}
		json.NewDecoder(r.Body).Decode(&req)
		raw, _ := json.Marshal(req.Tools)
		if len(req.Tools) != 2 || strings.Contains(string(raw), "replacement") || !strings.Contains(string(raw), "preview_revision") {
			t.Error(string(raw))
		}
		round++
		var calls []llm.ToolCall
		if round == 1 {
			calls = []llm.ToolCall{{ID: "bad", Type: "function", Function: llm.ToolCallFn{Name: "preview_revision", Arguments: `{"replacement":"改了正文"}`}}}
		}
		if round == 2 {
			calls = []llm.ToolCall{{ID: "ok", Type: "function", Function: llm.ToolCallFn{Name: "preview_revision", Arguments: `{"summary":"替她隐瞒"}`}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": llm.Message{Role: "assistant", Content: "完成", ToolCalls: calls}}}})
	}))
	defer srv.Close()
	a = New(a.DB, config.Config{LLM: config.LLM{APIKey: "test", BaseURL: srv.URL}})
	c := canvasRequest("thread", fmt.Sprintf(`{"instruction":"把本场提纲改为替她隐瞒，不要改正文","storyCanvasView":{"scope":"author","browseChapterId":"a","sceneLens":true,"sceneId":"%s","sceneRevision":"%s","viewRevision":"%s"}}`, in.Scene, in.Revision, projection.Revision))
	a.RunThread(context.Background(), c)
	var rows []model.CanvasPreview
	a.DB.Find(&rows)
	if round != 3 || len(rows) != 1 || strings.Contains(rows[0].Payload, "改了正文") || !strings.Contains(rows[0].Payload, "替她隐瞒") {
		t.Fatal(round, len(rows))
	}
	b := bookFor(t, a, "a")
	if digest(b) != in.Revision {
		t.Fatal("agent changed work")
	}
}

func TestRevisionBindingAndOwnership(t *testing.T) {
	a, in := revisionFixture(t)
	a.DB.Exec("UPDATE chapters SET confirmed_at=CURRENT_TIMESTAMP WHERE id='a'")
	b := bookFor(t, a, "a")
	in.Revision = digest(b)
	p, err := a.previewRevision(context.Background(), "w", "lease", in)
	if err != nil {
		t.Fatal("explicitly reopened draft", err)
	}
	a.DB.Exec("UPDATE work_leases SET lease_id='fresh'")
	if _, err = a.commitRevision("w", "fresh", revisionCommit{Request: "cross", Preview: p.ID, Selected: []string{"outline", "body"}}, ""); err == nil {
		t.Fatal("cross-session commit")
	}
	a.DB.Exec("DELETE FROM scene_bindings")
	b = bookFor(t, a, "a")
	in.Revision = digest(b)
	if _, err = a.previewRevision(context.Background(), "w", "fresh", in); err == nil {
		t.Fatal("unbound replacement")
	}
	in.Replacement = ""
	p, err = a.previewRevision(context.Background(), "w", "fresh", in)
	if err != nil || len(p.Items) != 1 || p.Block == "" {
		t.Fatal(p, err)
	}
	if _, err = a.commitRevision("w", "fresh", revisionCommit{Request: "outline", Preview: p.ID, Selected: []string{"outline"}}, ""); err != nil {
		t.Fatal(err)
	}
	after := bookFor(t, a, "a")
	if b.Chapter.Body != after.Chapter.Body || after.rows()[0].Summary != in.Summary {
		t.Fatal("unbound outline changed body")
	}
}
func TestRevisionTimeout(t *testing.T) {
	a, in := revisionFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(100 * time.Millisecond) }))
	defer srv.Close()
	client := New(a.DB, config.Config{LLM: config.LLM{APIKey: "test", BaseURL: srv.URL}})
	in.Generate = true
	in.Replacement = ""
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, err := client.previewRevision(ctx, "w", "lease", in); err == nil {
		t.Fatal("timeout")
	}
	b := bookFor(t, a, "a")
	if digest(b) != in.Revision {
		t.Fatal("changed on timeout")
	}
}
