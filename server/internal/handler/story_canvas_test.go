package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/test/mock"
	"github.com/cloudwego/hertz/pkg/route/param"
	"gorm.io/gorm"
	"noveleditor/server/internal/config"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

func canvasFixture(t *testing.T) *gorm.DB {
	d := timelineDB(t)
	for _, row := range []any{
		&model.Work{ID: "w", Title: "密信"},
		&model.Character{ID: "x", WorkID: "w", Name: "林川", Bio: "未来秘密"},
		&model.Character{ID: "y", WorkID: "w", Name: "苏晚"},
		&model.Character{ID: "z", WorkID: "w", Name: "沈舟"},
		&model.Character{ID: "f", WorkID: "w", Name: "未来秘密"},
		&model.Event{ID: "e", WorkID: "w", ChapterID: "a", Idx: 1, Title: "取信", Source: "manual", Story: model.StoryDetail{Mentions: []string{"z"}, Evidence: &model.StoryEvidence{Start: 1, Quote: "取信", Hash: digest("📜取信")}, Time: model.StoryTime{Mode: "after", Anchor: "future"}}},
		&model.Event{ID: "abstract", WorkID: "w", ChapterID: "a", Idx: 1, Title: "概述", Source: "confirm"},
		&model.Event{ID: "plan", WorkID: "w", ChapterID: "a", Idx: 1, Title: "计划", Source: "planned"},
		&model.Event{ID: "future", WorkID: "w", ChapterID: "c", Idx: 3, Title: "未来秘密", Source: "manual"},
		&model.EventCharacter{EventID: "e", CharacterID: "x"}, &model.EventCharacter{EventID: "e", CharacterID: "y"},
		&model.EventCharacter{EventID: "future", CharacterID: "f"},
		&model.Appearance{ID: "app", WorkID: "w", ChapterID: "b", CharacterID: "x", Count: 1},
		&model.NarrativeThread{ID: "t", WorkID: "w", Title: "信封", PlantID: "a", DueID: "c", Status: "resolved", Points: []model.ThreadPoint{{ChapterID: "a", Kind: "plant"}, {ChapterID: "c", Kind: "resolve", Note: "未来秘密"}}},
		&model.AgentThread{ID: "thread", WorkID: "w", ChapterID: "c"},
		&model.WorkLease{WorkID: "w", LeaseID: "lease", Until: time.Now().Add(time.Hour)},
	} {
		if err := d.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return d
}
func TestCanvasWindow(t *testing.T) {
	d := canvasFixture(t)
	q := canvasQuery{Scope: "through", Through: "b", Limit: 1}
	page, err := canvasProjection(d, "w", q)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "未来秘密") || len(page.Events) != 1 || len(page.Tracks) != 3 || page.Next != "b" || page.Events[0].Time.Anchor != "" || len(page.Events[0].Actors) != 2 || len(page.Events[0].Mentions) != 1 || page.Threads[0].Status != "unknown" || page.Threads[0].DueID != "" {
		t.Fatal(string(raw))
	}
	matches, err := selectionEvents(d, page, "a", 1, 3)
	if err != nil || len(matches) != 1 || matches[0] != "e" {
		t.Fatal(matches, err)
	}
	again, _ := canvasProjection(d, "w", q)
	if page.Revision != again.Revision {
		t.Fatal("unstable read")
	}
	x, err := canvasEvidence(d, page, "e")
	if err != nil || x.State != "bound" || x.Prefix != "📜" || x.End != 3 {
		t.Fatal(x, err)
	}
	if _, err = canvasEvidence(d, page, "future"); err == nil {
		t.Fatal("evidence leaked")
	}
	q.From = "b"
	next, err := canvasProjection(d, "w", q)
	if err != nil || next.Prev != "a" || next.Next != "" || len(next.Appearances) != 1 {
		t.Fatal(next, err)
	}
	q.From = "c"
	if _, err := canvasProjection(d, "w", q); err == nil {
		t.Fatal("hidden chapter")
	}
	q.From = ""
	q.Focus = []string{"f"}
	if _, err := canvasProjection(d, "w", q); err == nil {
		t.Fatal("hidden character")
	}
	author, err := canvasProjection(d, "w", canvasQuery{Plans: true})
	if err != nil || len(author.Events) != 3 || author.Events[0].AnchorTitle != "未来秘密" {
		t.Fatal(author, err)
	}
	d.Model(&model.Chapter{}).Where("id=?", "a").Update("body", "取信取信")
	x, err = canvasEvidence(d, page, "e")
	if err != nil || x.State != "stale" || x.Quote != "" {
		t.Fatal(x, err)
	}
}
func TestCanvasAgentReadOnly(t *testing.T) {
	d := canvasFixture(t)
	data, err := canvasProjection(d, "w", canvasQuery{Scope: "through", Through: "b"})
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
		raw, _ := json.Marshal(input.Messages)
		if strings.Contains(string(raw), "未来秘密") || strings.Contains(string(raw), "三日前换信") {
			t.Error("spoiler")
		}
		if len(input.Tools) != 2 {
			t.Errorf("wrong catalog: %d", len(input.Tools))
		}
		round++
		var calls []llm.ToolCall
		last := input.Messages[len(input.Messages)-1].Content
		call := func(name, args string) {
			calls = append(calls, llm.ToolCall{ID: fmt.Sprint(round), Type: "function", Function: llm.ToolCallFn{Name: name, Arguments: args}})
		}
		switch round {
		case 1:
			call("draft_chapter_body", "{}")
		case 2:
			if !strings.Contains(last, "不允许") {
				t.Error(last)
			}
			call("read_story_canvas", "{}")
		case 3:
			if !strings.Contains(last, "取信") {
				t.Error(last)
			}
			call("read_canvas_evidence", `{"eventId":"future","chapterId":"c"}`)
		case 4:
			if !strings.Contains(last, "没有可用证据") {
				t.Error(last)
			}
			call("read_canvas_evidence", `{"eventId":"e","chapterId":"a"}`)
		case 5:
			if !strings.Contains(last, "bound") {
				t.Error(last)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": llm.Message{Role: "assistant", Content: "完成", ToolCalls: calls}}}})
	}))
	defer srv.Close()
	a := New(d, config.Config{LLM: config.LLM{APIKey: "test", BaseURL: srv.URL}})
	c := app.NewContext(1)
	c.SetConn(mock.NewConn(""))
	c.Params = param.Params{{Key: "id", Value: "thread"}}
	c.Request.Header.SetMethod("POST")
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Lease-Id", "lease")
	body := []byte(fmt.Sprintf(`{"instruction":"看看这两人","citationIds":["chapter:c"],"storyCanvasView":{"scope":"through","throughChapterId":"b","browseChapterId":"a","focusIds":["x","y"],"viewRevision":"%s"}}`, data.Revision))
	c.Request.SetBody(body)
	c.Request.Header.SetContentLength(len(body))
	a.RunThread(context.Background(), c)
	var drafts int64
	d.Model(&model.GenerationDraft{}).Count(&drafts)
	if round != 5 || drafts != 0 {
		t.Fatalf("rounds %d drafts %d status %d", round, drafts, c.Response.StatusCode())
	}
}

func TestCanvasLongBook(t *testing.T) {
	if testing.Short() {
		t.Skip("long book")
	}
	d := timelineDB(t)
	if err := d.Create(&model.Work{ID: "long", Title: "长篇"}).Error; err != nil {
		t.Fatal(err)
	}
	var chapters []model.Chapter
	var events []model.Event
	var people []model.Character
	var edges []model.EventCharacter
	var threads []model.NarrativeThread
	for i := 0; i < 120; i++ {
		people = append(people, model.Character{ID: fmt.Sprint("p", i), WorkID: "long", Name: fmt.Sprint("人物", i)})
	}
	for i := 0; i < 300; i++ {
		ch := model.Chapter{ID: fmt.Sprint("ch", i), Idx: i + 1, WorkID: "long", Title: "密信", Body: strings.Repeat("不读取的正文", 500)}
		chapters = append(chapters, ch)
		if i < 200 {
			threads = append(threads, model.NarrativeThread{ID: fmt.Sprint("t", i), WorkID: "long", Title: "线索", PlantID: ch.ID, Status: "open"})
		}
		for j := 0; j < 10; j++ {
			ev := model.Event{ID: fmt.Sprintf("e%d-%d", i, j), WorkID: "long", ChapterID: ch.ID, Idx: i + 1, NarrativeOrd: j, Title: "取信", Source: "manual"}
			events = append(events, ev)
			for k := 0; k < 4; k++ {
				edges = append(edges, model.EventCharacter{EventID: ev.ID, CharacterID: people[(i+j+k)%len(people)].ID})
			}
		}
	}
	for _, rows := range []any{&chapters, &people, &events, &edges, &threads} {
		if err := d.CreateInBatches(rows, 50).Error; err != nil {
			t.Fatal(err)
		}
	}
	var elapsed []time.Duration
	runs := 1
	if testing.Verbose() {
		runs = 31
	}
	for i := 0; i < runs; i++ {
		start := time.Now()
		data, err := canvasProjection(d, "long", canvasQuery{From: "ch240"})
		if err != nil || len(data.Events) != 240 || len(data.Tracks) != 120 || len(data.Chapters) != 24 || data.Prev != "ch216" || data.Next != "ch264" {
			t.Fatal("window", len(data.Events), err)
		}
		if i > 0 {
			elapsed = append(elapsed, time.Since(start))
		}
	}
	if len(elapsed) > 0 {
		sort.Slice(elapsed, func(i, j int) bool { return elapsed[i] < elapsed[j] })
		t.Logf("warm projection P95 %v", elapsed[28])
	}
}
