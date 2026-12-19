package handler

import (
	"context"
	"encoding/json"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"

	"errors"
	"gorm.io/gorm"
	"noveleditor/server/internal/model"
	"strings"
	"testing"
)

func TestWorkspacePermissions(t *testing.T) {
	for instruction, want := range map[string]string{
		"用 plan_scenes 拆成4场，摘要写具体事件":                 "scenes",
		"必须调用 fork_scenes，禁止 plan_scenes 直接写库。写具体事件": "scene_options",
		"查看新增角色": "analyze", "不要新建角色": "analyze", "查看角色修改记录": "analyze",
		"按章纲拆成 5 场": "scenes", "锁定每章字数": "setup",

		"查看当前定调": "analyze", "只分析章纲，不要修改": "analyze", "查看角色简介": "analyze", "重写章纲": "outline", "改写角色简介": "create_character", "新建第4章": "chapter", "按章纲规划场景链": "scenes", "改写场景摘要": "scenes",
		"按时间线续写本章正文": "draft", "只重写第3章场景，必须调用 draft_scene_body": "scene_draft",
		"根据正文提取本章时间线，不要改正文": "timeline", "改写事件摘要": "timeline", "将独立计划移到第二章": "timeline", "更新故事时间": "timeline", "给第二章埋下伏笔": "timeline", "查看哪些伏笔未回收": "timeline_read", "只分析剧情时间线": "timeline_read", "检查时间线冲突": "timeline_read",
		"整理角色状态台账": "analyze", "更新作品快照": "analyze",
	} {
		if got := detectInstructionIntent(instruction); got != want {
			t.Errorf("%s got %s want %s", instruction, got, want)
		}
	}
	for intent, allowed := range map[string]string{"scene_options": "fork_scenes", "scene_draft": "draft_scene_body", "draft": "draft_chapter_body", "timeline": "preview_timeline"} {
		rc := agentRunCtx{Intent: intent}
		var found bool
		for _, spec := range rc.buildRegistry().ForIntent(intent) {
			name := spec.Function.Name
			if name == allowed {
				found = true
				continue
			}
			if strings.HasPrefix(name, "draft_") || name == "plan_scenes" || name == "create_character" || name == "upsert_outline" || name == "save_relation" || name == "preview_timeline" {
				t.Errorf("%s must not have %s", intent, name)
			}
		}
		if !found {
			t.Errorf("%s unavailable", allowed)
		}
	}
	if routeWorkspace("把它推迟一章", true) != "timeline" {
		t.Fatal("missing selection routing")
	}
	for _, intent := range []string{"general", "unknown", "analyze", "timeline_read", "timeline", "scenes", "setup", "outline", "chapter", "compound", "create_character", "draft"} {
		rc := agentRunCtx{Intent: intent}
		r := rc.buildRegistry()
		for _, tool := range r.ForIntent(intent) {
			n := tool.Function.Name
			if strings.HasPrefix(n, "draft_") && intent != "draft" {
				t.Errorf("%s permits %s", intent, n)
			}
			if n == "preview_timeline" && intent != "timeline" {
				t.Errorf("%s permits timeline proposal", intent)
			}
			if intent == "general" || intent == "analyze" || intent == "timeline_read" || intent == "unknown" {
				if !strings.HasPrefix(n, "list_") && !strings.HasPrefix(n, "read_") && !strings.HasPrefix(n, "get_") && n != "chapter_rail" && n != "diff_version" && n != "search_work" && n != "analyze" {
					t.Fatalf("unexpected %s for %s", n, intent)
				}
			}
		}
		if intent != "draft" && rc.execTool("draft_scene_body", "{}").OK {
			t.Fatal("execution bypassed permissions")
		}
	}
}

func TestWorkspaceProposals(t *testing.T) {
	d := timelineDB(t)
	rc := agentRunCtx{API: &API{DB: d}, Intent: "timeline", Work: model.Work{ID: "w"}, TimelineView: &agentTimelineView{ChapterID: "a"}}
	for _, name := range []string{"get_overview", "get_review", "list_canvas", "chapter_rail", "search_work", "list_outlines", "list_locations", "list_versions", "list_snapshots", "list_proposals", "list_ledger", "list_appearances", "list_timeline", "read_chapter"} {
		if out := rc.execTool(name, `{"chapterId":"a","q":"取信"}`); !out.OK {
			t.Fatalf("%s: %s", name, out.Content)
		}
	}
	preview := func(args string) agentProposal {
		out := rc.execTool("preview_timeline", args)
		if !out.OK || out.Mutated {
			t.Fatalf("%s: %s", args, out.Summary)
		}
		return out.Data["timelineProposal"].(agentProposal)
	}
	commit := func(items ...agentProposal) error {
		return d.Transaction(func(tx *gorm.DB) error { return commitProposals(tx, "w", items) })
	}
	reload := func() {
		rc.TimelineRevision = ""
		if !rc.execTool("list_timeline", "{}").OK {
			t.Fatal("reload")
		}
	}
	for _, bad := range []string{`{"op":"create","chapterId":"a","title":"取信","quote":"无此原文"}`, `{"op":"edit","eventId":"absent"}`, `{"op":"plant","chapterId":"foreign","title":"x"}`, `{"op":"create","title":`} {
		if rc.execTool("preview_timeline", bad).OK {
			t.Fatal(bad)
		}
	}
	event := preview(`{"op":"create","chapterId":"a","title":"取信","quote":"取信","story":{"place":"庭院"}}`)
	thread := preview(`{"op":"plant","chapterId":"a","title":"信封","dueChapter":2}`)
	var count int64
	for _, table := range []any{&model.Event{}, &model.NarrativeThread{}, &model.GenerationDraft{}} {
		if d.Model(table).Count(&count); count != 0 {
			t.Fatal("preview wrote data")
		}
	}
	if err := d.Create(&model.Work{ID: "w", Title: "取信"}).Error; err != nil {
		t.Fatal(err)
	}
	c := app.NewContext(1)
	c.Params = param.Params{{Key: "id", Value: "w"}}
	c.Request.Header.SetMethod("POST")
	c.Request.Header.Set("Content-Type", "application/json")
	body, _ := json.Marshal(map[string]any{"items": []agentProposal{event, thread}})
	c.Request.SetBody(body)
	c.Request.Header.SetContentLength(len(body))
	rc.API.CommitAgentTimeline(context.Background(), c)
	if c.Response.StatusCode() != 200 {
		t.Fatalf("commit: %s", c.Response.Body())
	}
	if !errors.Is(commit(event), timelineConflict) {
		t.Fatal("stale proposal")
	}
	var ev model.Event
	var th model.NarrativeThread
	if d.First(&ev).Error != nil || ev.Story.Evidence == nil || ev.Story.Evidence.Start != 1 || d.First(&th).Error != nil {
		t.Fatal("event or thread not saved")
	}
	reload()
	patch := preview(`{"op":"edit","eventId":"` + ev.ID + `","summary":"信件","story":{"cause":"委托"}}`)
	resolve := preview(`{"op":"resolve","threadId":"` + th.ID + `","chapterId":"b"}`)
	if err := commit(patch, resolve); err != nil {
		t.Fatal(err)
	}
	var after model.Event
	d.First(&after)
	if after.Story.Place != "庭院" || after.Story.Cause != "委托" || after.Story.Evidence == nil {
		t.Fatal("partial edit lost data")
	}
	reload()
	plan := preview(`{"op":"create","chapterId":"b","title":"追查","planned":true}`)
	if err := commit(plan, plan); err == nil {
		t.Fatal("duplicate accepted")
	}
	if err := commit(plan); err != nil {
		t.Fatal(err)
	}
	reload()
	var p model.Event
	d.Where("source=?", "planned").First(&p)
	move := preview(`{"op":"move_chapter","eventId":"` + p.ID + `","chapterId":"c","ord":1}`)
	if err := commit(move); err != nil {
		t.Fatal(err)
	}
	reload()
	state, _ := currentHistory(d, "w")
	if state.undo == nil {
		t.Fatal("missing undo")
	}
	undo := preview(`{"op":"undo","changeId":"` + state.undo.ID + `"}`)
	if err := commit(undo); err != nil {
		t.Fatal(err)
	}
	d.First(&p, "id=?", p.ID)
	if p.ChapterID != "b" {
		t.Fatal("undo failed")
	}
	var ch model.Chapter
	d.First(&ch, "id=?", "a")
	if ch.Body != "📜取信" || ch.Status != "confirmed" {
		t.Fatal("changed prose")
	}
}
