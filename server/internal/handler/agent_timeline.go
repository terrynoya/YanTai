package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"
	"noveleditor/server/internal/agenttool"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
	"strings"
	"unicode/utf8"
)

type agentTimelineView struct {
	ChapterID string `json:"chapterId"`
	EventID   string `json:"eventId"`
	Mode      string `json:"mode"`
	Axis      string `json:"axis"`
}

func (rc *agentRunCtx) listTimeline(args map[string]any) agenttool.Result {
	db, w := rc.API.DB, rc.Work.ID
	fail := func(err error) agenttool.Result { return agenttool.Errf("时间线读取失败", err.Error()) }
	chs, events, links, err := timelineRows(db, w)
	if err != nil {
		return fail(err)
	}
	threads, err := timelineThreads(db, w, chs)
	if err != nil {
		return fail(err)
	}
	state, err := readHistory(db, w, events, chs, links, threads)
	if err != nil {
		return fail(err)
	}
	if rc.TimelineRevision != "" && state.revision() != rc.TimelineRevision {
		return fail(timelineConflict)
	}
	rc.TimelineRevision = state.revision()
	times, err := resolveTimes(events)
	if err != nil {
		return fail(err)
	}
	bodies := map[string]string{}
	for _, ch := range chs {
		bodies[ch.ID] = ch.Body
	}
	actors := map[string][]string{}
	for _, l := range links {
		actors[l.EventID] = append(actors[l.EventID], l.CharacterID)
	}
	start := max(0, intArg(args, "offset", 0))
	chapter, event := strArg(args, "chapterId"), strArg(args, "eventId")
	rows := []any{}
	count := 0
	for _, e := range events {
		if chapter != "" && e.ChapterID != chapter || event != "" && event != e.ID {
			continue
		}
		count++
		if count <= start || len(rows) >= 40 {
			continue
		}
		rows = append(rows, map[string]any{"event": e, "actorIds": actors[e.ID], "position": times[e.ID], "evidenceState": evidenceState(e.Story.Evidence, bodies[e.ChapterID])})
	}
	first := min(start, len(threads))
	data := map[string]any{"selection": rc.TimelineView, "citedEvents": rc.Parsed.Events, "events": rows, "total": count, "threads": threads[first : first+min(40, len(threads)-first)], "threadTotal": len(threads), "undo": state.undo}
	if rc.Chapter != nil {
		data["writingChapterId"] = rc.Chapter.ID
	}
	if event != "" && count > 0 {
		g, err := loadStateGraph(db, w)
		if err != nil {
			return fail(err)
		}
		for _, e := range g.events {
			if e.ID == event {
				data["characterState"] = g.project(strArg(args, "characterId"), e, false)
			}
		}
	}
	return agenttool.Okf(fmt.Sprintf("匹配 %d 个事件 · 全书 %d 条伏笔", count, len(threads)), agenttool.MustJSON(data))
}

type agentProposal struct {
	Base   string         `json:"base"`
	Args   map[string]any `json:"args"`
	Label  string         `json:"label"`
	Impact []string       `json:"impact"`
}

var actionNames = map[string]string{"create": "新增事件", "edit": "编辑事件", "move_chapter": "调整计划章序", "move_story_time": "调整计划时间", "archive": "归档事件", "plant": "埋设伏笔", "mention": "提及伏笔", "resolve": "回收伏笔", "defer": "延期伏笔", "reopen": "重开伏笔", "detach": "解绑伏笔节点", "undo": "撤销上一次时间线操作"}

func (rc *agentRunCtx) registerTimelinePreview(r *agenttool.Registry) {
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	arr := map[string]any{"type": "array", "items": str}
	story := map[string]any{"type": "object", "properties": map[string]any{
		"time": map[string]any{"type": "object", "description": "mode=unknown/fuzzy(raw)/day/range(clock=day,start和end为从第1天零时起的分钟，左闭右开)/date/custom/relative(anchor事件ID,delta分钟)/same/before/after"},
		"line": str, "cross": arr, "cause": str, "result": str, "place": str, "mentions": arr, "matches": arr, "matchState": str, "facts": map[string]any{"type": "array", "items": map[string]any{"type": "object", "description": "characterId,field,subject,value"}},
	}}
	r.Register(agenttool.Def{Name: "preview_timeline", Domain: "timeline", Risk: agenttool.RiskPreview, Required: []string{"op"},
		Description: "先 list_timeline。仅生成待确认候选。事件 create(章ID、标题、quote原文或planned=true)/edit(事件ID和局部字段)/archive/move_chapter(计划章ID、ord)/move_story_time(计划story.time)。伏笔 plant(标题、章ID、dueChapter到期章号)、mention/resolve(threadId、章ID、可选事件ID和note)、defer(by章数)、reopen、detach(index从零起及事件ID)。undo需changeId。所有ID按工具结果填写。",
		Parameters:  map[string]any{"op": str, "chapterId": str, "eventId": str, "title": str, "summary": str, "ord": num, "planned": map[string]any{"type": "boolean"}, "actorIds": arr, "story": story, "quote": str, "start": num, "threadId": str, "dueChapter": num, "note": str, "by": num, "index": num, "changeId": str},
		Run: func(args map[string]any) agenttool.Result {
			if rc.TimelineRevision == "" {
				return agenttool.Errf("请先查询时间线", "call list_timeline first")
			}
			p := agentProposal{Base: rc.TimelineRevision, Args: args}
			err := rc.API.DB.Transaction(func(tx *gorm.DB) error { return p.apply(tx, rc.Work.ID, true) })
			if err != nil {
				return agenttool.Errf(err.Error(), err.Error())
			}
			rc.Proposals++
			return agenttool.Result{OK: true, Summary: "待确认 · " + p.Label, Content: "候选未保存 " + agenttool.MustJSON(p), Data: map[string]any{"timelineProposal": p}}
		}})
}

func (p *agentProposal) apply(tx *gorm.DB, w string, preview bool) error {
	state, err := currentHistory(tx, w)
	if err != nil {
		return err
	}
	if preview && p.Base != state.revision() {
		return timelineConflict
	}
	args := p.Args
	op := strArg(args, "op")
	label := actionNames[op]
	if label == "" {
		return errors.New("未知时间线操作")
	}
	// Reject fields the selected operation would silently ignore.
	allowed := map[string]string{
		"plant": "title chapterId dueChapter eventId note", "mention": "threadId chapterId eventId note", "resolve": "threadId chapterId eventId note",
		"reopen": "threadId", "defer": "threadId by", "detach": "threadId index eventId", "archive": "eventId", "undo": "changeId",
		"move_chapter": "eventId chapterId ord", "move_story_time": "eventId story",
	}
	if fields, ok := allowed[op]; ok {
		for k := range args {
			if k != "op" && !strings.Contains(" "+fields+" ", " "+k+" ") {
				return fmt.Errorf("%s不支持字段 %s", label, k)
			}
		}
	}
	if op == "move_story_time" {
		story, ok := args["story"].(map[string]any)
		if !ok || len(story) != 1 || story["time"] == nil {
			return errors.New("移动故事时间只允许提供 story.time")
		}
	}
	p.Label = label
	p.Impact = nil
	if op == "undo" {
		if state.undo == nil || state.undo.ID != strArg(args, "changeId") {
			return timelineConflict
		}
		p.Label += " · " + state.undo.Label
		if preview {
			return nil
		}
		return undoChange(tx, w, state.undo.ID, id.New(), p.Base)
	}
	key := strArg(args, "eventId")
	chapter := strArg(args, "chapterId")
	if chapter != "" {
		var ch model.Chapter
		if tx.Where("work_id=? AND id=?", w, chapter).First(&ch).Error != nil {
			return errors.New("章节不存在")
		}
		p.Label += fmt.Sprintf(" · 第%d章 %s", ch.Idx, ch.Title)
	}
	switch op {
	case "plant":
		var in plantInput
		if err := json.Unmarshal([]byte(agenttool.MustJSON(args)), &in); err != nil || chapter == "" {
			return errors.New("请指定埋设章节和有效参数")
		}
		var row model.NarrativeThread
		if err := preparePlant(tx, w, in, &row); err != nil {
			return err
		}
		p.Label += " · " + row.Title
		if preview {
			return nil
		}
		return tx.Create(&row).Error
	case "mention", "resolve", "defer", "reopen", "detach":
		var in pointInput
		if err := json.Unmarshal([]byte(agenttool.MustJSON(args)), &in); err != nil {
			return err
		}
		if (op == "mention" || op == "resolve") && chapter == "" {
			return errors.New("请指定伏笔节点章节")
		}
		if op == "defer" && (in.By < 1 || in.By > 20) {
			return errors.New("延期范围为 1–20 章")
		}
		var row model.NarrativeThread
		if tx.Where("work_id=? AND id=?", w, strArg(args, "threadId")).First(&row).Error != nil {
			return errors.New("本作品没有这条伏笔")
		}
		in.Version = &row.Version
		result, err := updateThread(tx, row.ID, op, in, preview)
		p.Label += " · " + row.Title
		if op == "defer" {
			p.Label += fmt.Sprintf(" → 第%d章", result.DueChapter)
		}
		return err
	}
	in := timelineInput{EventID: key}
	if op != "create" {
		var old model.Event
		if tx.Where("work_id=? AND id=?", w, key).First(&old).Error != nil {
			return errors.New("本作品没有这个事件")
		}
		p.Label += fmt.Sprintf(" · 原第%d章 %s", old.Idx, old.Title)
		if op == "edit" {
			if len(args) <= 2 {
				return errors.New("请指定修改内容")
			}
			in.ChapterID, in.Title, in.Summary, in.Ord, in.Planned, in.Story = old.ChapterID, old.Title, old.Summary, old.NarrativeOrd, isPlan(old), old.Story
			if err := tx.Model(&model.EventCharacter{}).Where("event_id=?", key).Order("character_id").Pluck("character_id", &in.Actors).Error; err != nil {
				return err
			}
			if old.Source == "confirm" || old.Source == "plan" {
				if story, ok := args["story"].(map[string]any); ok {
					for field := range story {
						if field != "line" && field != "cross" && field != "time" {
							return errors.New("章级概述只能修改故事时间与归属线")
						}
					}
				}
				for k := range args {
					if k != "op" && k != "eventId" && k != "story" {
						return errors.New("章级概述只能修改故事时间与归属线")
					}
				}
			}
		}
	}
	patch := map[string]any{}
	for k, v := range args {
		if v == nil {
			return errors.New("请省略无需改动的字段")
		}
		switch k {
		case "op", "chapterId", "eventId", "title", "summary", "ord", "planned", "actorIds":
			patch[k] = v
		case "quote", "start":
		case "story":
			story, ok := v.(map[string]any)
			if !ok {
				return errors.New("story 格式错误")
			}
			for field, val := range story {
				if val == nil || field == "evidence" {
					return errors.New("绑定原文请使用 quote")
				}
				if field == "time" {
					in.Story.Time = model.StoryTime{}
				}
			}
			patch[k] = v
		default:
			return fmt.Errorf("事件不支持字段 %s", k)
		}
	}
	dec := json.NewDecoder(strings.NewReader(agenttool.MustJSON(patch)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return err
	}
	if op == "create" {
		p.Label += " · " + in.Title
		if in.Planned {
			p.Label += "（计划）"
		}
	}
	quote, _ := args["quote"].(string)
	if op == "create" && !in.Planned && quote == "" {
		return errors.New("请提供已保存的逐字原文 quote，未来事件请用 planned=true")
	}
	if _, has := args["start"]; has && quote == "" {
		return errors.New("请指定原文 quote")
	}
	if quote != "" {
		var ch model.Chapter
		if tx.Where("work_id=? AND id=?", w, in.ChapterID).First(&ch).Error != nil {
			return errors.New("原文章节不存在")
		}
		start := intArg(args, "start", -1)
		if start < 0 {
			pos := strings.Index(ch.Body, quote)
			if pos < 0 || pos != strings.LastIndex(ch.Body, quote) {
				return errors.New("原文不存在或不唯一，请核对并指定 start")
			}
			start = utf8.RuneCountInString(ch.Body[:pos])
		}
		in.Story.Evidence = &model.StoryEvidence{Start: start, Quote: quote}
	}
	in.BaseRevision = state.revision()
	in.RequestID = id.New()
	var out timelineResult
	if err := applyTimeline(tx, w, in, true, &out); err != nil {
		return err
	}
	p.Impact = append(out.Impact, out.Affected...)
	if preview {
		return nil
	}
	in.PreviewHash = out.PreviewHash
	return applyTimeline(tx, w, in, false, &timelineResult{})
}

func (a *API) CommitAgentTimeline(_ context.Context, c *app.RequestContext) {
	var req struct {
		Items []agentProposal `json:"items"`
	}
	if c.BindAndValidate(&req) != nil || len(req.Items) == 0 || len(req.Items) > 50 {
		httperr.BadRequest(c, "请选择 1–50 项候选")
		return
	}
	w := c.Param("id")
	if _, err := a.loadWork(w); err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error { return commitProposals(tx, w, req.Items) })
	if errors.Is(err, timelineConflict) {
		httperr.Write(c, 409, "TIMELINE_CONFLICT", err.Error())
		return
	}
	if err != nil {
		httperr.Write(c, 422, "INVALID_TIMELINE", err.Error())
		return
	}
	c.JSON(200, map[string]int{"count": len(req.Items)})
}
func commitProposals(tx *gorm.DB, w string, items []agentProposal) error {
	seen := map[string]bool{}
	for _, p := range items {
		op := strArg(p.Args, "op")
		if op == "undo" && len(items) > 1 {
			return errors.New("撤销需要单独确认")
		}
		key := digest(p.Args)
		if op == "edit" || op == "move_chapter" || op == "move_story_time" || op == "archive" {
			key = strArg(p.Args, "eventId")
		}
		if seen[key] {
			return errors.New("存在重复候选或同一事件的多项改动，请只保留一项")
		}
		seen[key] = true
		if err := p.apply(tx, w, true); err != nil {
			return err
		}
	}
	for _, p := range items {
		if err := p.apply(tx, w, false); err != nil {
			return err
		}
	}
	return nil
}
