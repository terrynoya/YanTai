package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/hertz-contrib/sse"

	"noveleditor/server/internal/agenttool"
	"noveleditor/server/internal/assemble"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

func (a *API) CreateThread(ctx context.Context, c *app.RequestContext) {
	var req struct {
		WorkID    string `json:"workId"`
		ChapterID string `json:"chapterId"`
	}
	if err := c.BindAndValidate(&req); err != nil || req.WorkID == "" {
		httperr.BadRequest(c, "需要 workId")
		return
	}
	if _, err := a.loadWork(req.WorkID); err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	if !a.leaseValid(req.WorkID, string(c.GetHeader("X-Lease-Id"))) {
		httperr.Code(c, consts.StatusConflict, httperr.LeaseExpired)
		return
	}
	th := model.AgentThread{ID: id.New(), WorkID: req.WorkID, ChapterID: req.ChapterID, CreatedAt: time.Now()}
	if err := a.DB.Create(&th).Error; err != nil {
		httperr.Internal(c, "创建会话失败")
		return
	}
	c.JSON(consts.StatusCreated, th)
}

func (a *API) RunThread(ctx context.Context, c *app.RequestContext) {
	var th model.AgentThread
	if err := a.DB.First(&th, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "会话不存在")
		return
	}
	var req struct {
		ChapterID           string             `json:"chapterId"`
		Canvas              *canvasAgentView   `json:"storyCanvasView"`
		TimelineView        *agentTimelineView `json:"timelineView"`
		RelationView        *relationView      `json:"relationView"`
		WritingChapterIndex int                `json:"writingChapterIndex"`
		Instruction         string             `json:"instruction"`
		CitationIDs         []string           `json:"citationIds"`
		MaxChars            int                `json:"maxChars"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	if req.ChapterID == "" {
		req.ChapterID = th.ChapterID
	}

	a.genMu.Lock()
	if a.genOn[th.WorkID] {
		a.genMu.Unlock()
		httperr.Code(c, consts.StatusConflict, httperr.GenerationBusy)
		return
	}
	a.genOn[th.WorkID] = true
	a.genMu.Unlock()
	defer func() {
		a.genMu.Lock()
		delete(a.genOn, th.WorkID)
		a.genMu.Unlock()
	}()

	work, err := a.loadWork(th.WorkID)
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}

	if req.Canvas != nil {
		a.runCanvasAgent(ctx, c, work, req.Canvas, req.Instruction)
		return
	}
	var chapter model.Chapter
	var chapterPtr *model.Chapter
	if req.ChapterID != "" {
		if err := a.DB.First(&chapter, "id = ? AND work_id = ?", req.ChapterID, work.ID).Error; err != nil {
			httperr.NotFound(c, "章节不存在")
			return
		}
		chapterPtr = &chapter
	}

	var prev *model.Chapter
	if chapterPtr != nil && chapter.Idx > 1 {
		var p model.Chapter
		if err := a.DB.Where("work_id = ? AND idx < ? AND status = ?", work.ID, chapter.Idx, "confirmed").Order("idx desc").First(&p).Error; err == nil {
			prev = &p
		}
	}
	var futureSkipped int64
	if chapterPtr != nil {
		a.DB.Model(&model.Chapter{}).Where("work_id = ? AND idx > ?", work.ID, chapter.Idx).Count(&futureSkipped)
	}

	parsed := splitCitations(req.CitationIDs)
	var chars []model.Character
	if len(parsed.Chars) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Chars).Find(&chars)
		chars = dropIgnored(chars)
	}
	var rels []model.Relation
	if len(parsed.Rels) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Rels).Find(&rels)
		rels = relationsBefore(a.DB, work.ID, rels, chapterPtr)
		var extra []string
		for _, r := range rels {
			extra = append(extra, r.FromID, r.ToID)
		}
		if len(extra) > 0 {
			var more []model.Character
			a.DB.Where("work_id = ? AND id IN ?", work.ID, extra).Find(&more)
			seen := map[string]bool{}
			for _, ch := range chars {
				seen[ch.ID] = true
			}
			for _, ch := range more {
				normalizeChar(&ch)
				if ch.Status == "ignored" {
					continue
				}
				if !seen[ch.ID] {
					chars = append(chars, ch)
				}
			}
		}
	}
	var locs []model.Location
	if len(parsed.Locs) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Locs).Find(&locs)
	}
	var events []model.Event
	if len(parsed.Events) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Events).Find(&events)
	}
	var citedChapters []model.Chapter
	if len(parsed.Chapters) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Chapters).Find(&citedChapters)
		// 写作章正文已在前文窗口，引用本章时只保留摘要感，避免整章双份。
		if chapterPtr != nil {
			for i := range citedChapters {
				if citedChapters[i].ID == chapterPtr.ID {
					citedChapters[i].Body = clipSummary(citedChapters[i].Summary, citedChapters[i].Body, 600)
				}
			}
		}
	}
	passages := a.loadPassages(work.ID, parsed.Passages)

	nameOf := map[string]string{}
	for _, ch := range chars {
		nameOf[ch.ID] = ch.Name
	}
	var outlineFact *assemble.Outline
	if chapterPtr != nil {
		if o := a.outlineForChapter(work.ID, chapterPtr.ID, chapterPtr.Idx); o != nil {
			cast := decodeStringSlice(o.CastJSON)
			for _, cid := range cast {
				found := false
				for _, ch := range chars {
					if ch.ID == cid {
						found = true
						break
					}
				}
				if found {
					continue
				}
				var chx model.Character
				if a.DB.First(&chx, "id = ? AND work_id = ?", cid, work.ID).Error == nil {
					normalizeChar(&chx)
					if chx.Status != "ignored" {
						chars = append(chars, chx)
						nameOf[chx.ID] = chx.Name
					}
				}
			}
			var castNames []string
			for _, cid := range cast {
				if nameOf[cid] != "" {
					castNames = append(castNames, nameOf[cid])
				}
			}
			outlineFact = &assemble.Outline{
				Beat: o.Beat, Beats: outlineBeatsOf(*o), Theme: o.Theme, Synopsis: o.Synopsis,
				Cast: castNames, Places: decodeStringSlice(o.PlacesJSON), Forbid: o.Forbid,
			}
		}
	}
	var sceneFacts []assemble.Scene
	if chapterPtr != nil {
		sceneRows := a.listSceneUnits(work.ID, chapterPtr.ID)
		if len(sceneRows) > 0 {
			fullNames := a.charNameMap(work.ID)
			for k, v := range nameOf {
				fullNames[k] = v
			}
			sceneFacts = scenesToAssemble(sceneRows, fullNames)
		}
	}
	citedIDs := make([]string, 0, len(chars))
	for _, ch := range chars {
		citedIDs = append(citedIDs, ch.ID)
	}
	var facts []assemble.Fact
	if chapterPtr != nil {
		facts = append(facts, a.storyPrompt(chapter, nameOf)...)
		for _, row := range a.ledgerForPrompt(work.ID, chapter.Idx, citedIDs) {
			label := nameOf[row.CharacterID]
			if row.Field == "place" {
				label = "地点"
			} else if label == "" {
				label = "关系"
			}
			facts = append(facts, assemble.Fact{Name: label, Text: row.Value, From: row.FromChapter})
		}
	}
	var threadFacts []assemble.Thread
	if chapterPtr != nil {
		for _, th := range a.threadsForPrompt(work.ID, chapter.Idx) {
			threadFacts = append(threadFacts, assemble.Thread{
				Title: th.Title, Due: th.DueChapter,
				Overdue: th.DueChapter > 0 && th.DueChapter < chapter.Idx,
			})
		}
	}
	dlim := a.Cfg.LLM.DraftLimits()
	maxChars := draftTargetCharsWith(req.Instruction, req.MaxChars, work, dlim)
	in := assemble.Input{
		Work:          work,
		Chapter:       chapterPtr,
		PrevChapter:   prev,
		FutureSkipped: int(futureSkipped),
		Characters:    chars,
		Relations:     rels,
		Locations:     locs,
		Events:        events,
		CitedChapters: citedChapters,
		Passages:      passages,
		Outline:       outlineFact,
		Scenes:        sceneFacts,
		Instruction:   req.Instruction,
		MaxChars:      maxChars,
		Ledger:        facts,
		Threads:       threadFacts,
	}
	bind := assemble.Explain(in)
	// 绑定指纹只含「写作章 + 引用篮实体」，不含章纲顺带注入的角色，否则空篮+有纲会首轮误中止。
	fp := a.bindFingerprint(chapterPtr, parsed)

	c.SetStatusCode(consts.StatusOK)
	s := sse.NewStream(c)
	_ = writeSSE(s, "step", map[string]any{"kind": "plan", "text": bind.Text})
	if len(req.CitationIDs) == 0 {
		_ = writeSSE(s, "step", map[string]any{
			"kind": "warn",
			"text": "引用篮为空：建角色等库操作仍可执行；若要写戏，建议先框选/划词引用。",
		})
	}

	leaseID := string(c.GetHeader("X-Lease-Id"))
	rc := &agentRunCtx{
		API: a, Work: work, Chapter: chapterPtr, ThreadID: th.ID, LeaseID: leaseID,
		Parsed: parsed, FP: fp, Citations: req.CitationIDs, Assemble: in, Stream: s, Ctx: ctx,
	}

	instr := strings.TrimSpace(req.Instruction)
	intent := detectInstructionIntent(instr)
	rc.TimelineView = req.TimelineView
	if (req.TimelineView != nil || len(parsed.Events) > 0) && intent == "general" {
		intent = routeWorkspace(instr, true)
	}
	if (req.RelationView != nil || len(parsed.Rels) > 0) && intent == "general" {
		if target := relationIntent(instr, true); target != "" {
			intent = target
		}
	}
	rc.RelationView = req.RelationView
	if instr == "" {
		instr = "请根据【作者指示】缺失时的默认：只汇报可用工具，不要擅自起草正文。"
		intent = "general"
	}
	rc.Intent = intent
	brief := assemble.MaterialBrief(in)
	if req.TimelineView != nil {
		brief += "\n时间线选择 " + agenttool.MustJSON(req.TimelineView)
	}
	if hint := draftBatchHint(maxChars, dlim); hint != "" && (intent == "draft" || intent == "scene_draft" || intent == "compound") {
		brief += "\n" + hint
	}
	sys := agentSystemPrompt(intent)
	if intent == "draft" || intent == "scene_draft" || intent == "compound" {
		sys += draftBatchRule(dlim)
	}
	msgs := []llm.Message{
		{Role: "system", Content: sys},
		{Role: "user", Content: "【引用摘要】\n" + brief + "\n【作者指示】（必须优先执行）\n" + instr},
	}
	rc.Tools = rc.buildRegistry()
	a.runToolLoop(ctx, rc, msgs)
}

func (a *API) runToolLoop(ctx context.Context, rc *agentRunCtx, msgs []llm.Message) {
	intent, s, work, leaseID := rc.Intent, rc.Stream, rc.Work, rc.LeaseID
	tools := rc.Tools.ForIntent(intent)
	_ = writeSSE(s, "step", map[string]any{"kind": "intent", "text": "任务意图：" + intentLabel(intent)})
	mutated := false
	seenReads := map[string]string{}
	duplicateReads := 0
	forceAnswer := false
	for round := 0; ; round++ {
		if err := ctx.Err(); err != nil {
			return
		}
		if !a.leaseValid(work.ID, leaseID) {
			_ = writeSSE(s, "error", map[string]any{"message": "作品已在别处打开"})
			return
		}
		if !strings.HasPrefix(intent, "canvas_") && a.bindChanged(rc.Chapter, rc.Parsed, rc.FP) {
			_ = writeSSE(s, "step", map[string]any{"kind": "abort", "text": httperr.Message(httperr.BindChanged)})
			_ = writeSSE(s, "error", map[string]any{"code": httperr.BindChanged, "message": httperr.Message(httperr.BindChanged)})
			return
		}
		callTools := tools
		if forceAnswer {
			callTools = nil
			msgs = append(msgs, llm.Message{Role: "user", Content: "相同的查询已经重复返回。请根据已有工具结果直接回答作者，不要再调用工具。"})
		}
		res, err := a.LLM.Chat(ctx, msgs, callTools)
		if err != nil {
			_ = writeSSE(s, "error", map[string]any{"message": err.Error()})
			return
		}
		if len(res.ToolCalls) == 0 || forceAnswer {

			if intent == "canvas_revision" || intent == "canvas_revision_read" {
				if rc.Proposals > 0 {
					res.Content = "已生成单场候选，请在提纲控文中比较并确认。尚未写入。"
				} else if intent == "canvas_revision" {
					res.Content = "未生成有效候选，提纲与正文均未修改。"
				}
			} else if intent == "canvas_scene" {
				if rc.Proposals > 0 {
					res.Content = fmt.Sprintf("已生成 %d 项画布候选，确认前不会写入。", rc.Proposals)
				} else if !strings.ContainsAny(res.Content, "?？") {
					res.Content = "未生成候选，画布和正文均未修改。请核对目标和范围。"
				}
			} else if intent == "canvas_relation" {
				if rc.Proposals > 0 {
					res.Content = fmt.Sprintf("已生成 %d 条关系候选，确认前不会写入。", rc.Proposals)
				} else if !strings.ContainsAny(res.Content, "?？") {
					res.Content = "未生成候选，关系和正文均未修改。请指定双方、方向、生效章节和关系变化。"
				}
			} else if intent == "timeline" {
				if rc.Proposals > 0 {
					res.Content = fmt.Sprintf("已生成 %d 项时间线候选，请核对后确认。尚未写入。", rc.Proposals)
				} else if !strings.ContainsAny(res.Content, "?？") {
					res.Content = "未生成可确认的时间线变更，请核对章节、事件或伏笔和操作。"
				}
			} else if !mutated && (intent == "create_character" || intent == "scene_options" || intent == "scenes" || intent == "outline" || intent == "setup" || intent == "chapter" || intent == "compound") {
				_ = writeSSE(s, "step", map[string]any{"kind": "warn", "text": "本轮没有保存作品变更。"})
			}
			if intent == "relations" && !mutated {
				if round == 0 && a.LLM.Enabled() {
					msgs = append(msgs, llm.Message{Role: "assistant", Content: res.Content}, llm.Message{Role: "user", Content: "尚未保存。请先使用 list_relations 核对已有关系，再执行或询问缺少的信息。"})
					continue
				}
				_ = writeSSE(s, "step", map[string]any{"kind": "warn", "text": "本轮没有保存任何关系变化，正文未改动。"})
				if !strings.ContainsAny(res.Content, "?？") {
					res.Content = "未保存关系变化，请明确双方角色、生效章节和关系状态。"
				}
				if !a.LLM.Enabled() {
					res.Content = "离线模式无法解析关系修改，请在角色 → 关系演变中记录变化。"
				}
			}
			if res.Content != "" {
				_ = writeSSE(s, "delta", map[string]any{"text": res.Content})
			}
			_ = writeSSE(s, "step", map[string]any{"kind": "done", "text": "执行结束"})
			_ = writeSSE(s, "done", map[string]any{"ok": true, "mutated": mutated})
			return
		}
		msgs = append(msgs, llm.Message{Role: "assistant", Content: res.Content, ToolCalls: res.ToolCalls})
		for _, call := range res.ToolCalls {
			name := call.Function.Name
			_ = writeSSE(s, "tool", map[string]any{
				"name": name, "args": call.Function.Arguments, "status": "call",
				"summary": "调用 " + name,
			})
			key := name + "\n" + canonicalToolArgs(call.Function.Arguments)
			readOnly := rc.toolIsRead(name)
			var out toolOutcome
			if prev, ok := seenReads[key]; ok && readOnly {
				duplicateReads++
				out = toolOutcome{
					OK:      true,
					Summary: name + "：与此前相同的查询，已返回上次结果",
					Content: prev + "\n\n这次调用与此前完全相同。请使用已有结果继续完成作者指示；资料已经足够时直接给出答复，不要再次查询同一内容。",
				}
				if duplicateReads >= 3 {
					forceAnswer = true
				}
			} else {
				out = rc.execTool(name, call.Function.Arguments)
				if readOnly && out.OK {
					content := out.Content
					if content == "" {
						content = out.Summary
					}
					seenReads[key] = content
				}
			}
			if out.Mutated {
				mutated = true
				// Agent 自身写库不算「外部改绑」；刷新指纹后继续多轮。
				rc.FP = a.bindFingerprint(rc.Chapter, rc.Parsed)
				seenReads = map[string]string{}
			}
			status := "ok"
			if !out.OK {
				status = "err"
			}
			_ = writeSSE(s, "tool", map[string]any{
				"name": name, "status": status, "summary": out.Summary, "data": out.Data,
			})
			content := out.Content
			if content == "" {
				content = out.Summary
			}
			msgs = append(msgs, llm.Message{
				Role: "tool", ToolCallID: call.ID, Name: name, Content: content,
			})
		}
	}
}

func canonicalToolArgs(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "{}"
	}
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	b, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return string(b)
}

func (rc *agentRunCtx) toolIsRead(name string) bool {
	if rc.Tools == nil {
		return false
	}
	return rc.Tools.IsRead(name)
}

func intentLabel(intent string) string {
	switch intent {
	case "canvas_scene", "canvas_scene_read", "canvas_revision", "canvas_revision_read":
		return "故事画布 · 场景与因果"
	case "canvas_relation":
		return "画布关系 · 仅生成候选"
	case "canvas_relation_read":
		return "画布关系 · 只读"
	case "canvas_read":
		return "故事画布 · 只读查询"
	case "scene_options":
		return "场景备选方案"
	case "scene_draft":
		return "单场正文草稿"
	case "timeline":
		return "时间线与伏笔 · 待确认"
	case "timeline_read":
		return "查询时间线与伏笔"
	case "chapter":
		return "章节管理"
	case "outline":
		return "章纲维护"
	case "compound":
		return "多项资料维护"
	case "relations":
		return "维护角色关系演变（不改正文）"
	case "relations_read":
		return "查看关系演变（只读）"
	case "create_character":
		return "维护角色库（禁止起草正文）"
	case "setup":
		return "作品定调"
	case "draft":
		return "起草正文"
	case "analyze":
		return "只读分析"
	default:
		return "通用执行"
	}
}

func (a *API) bindChanged(ch *model.Chapter, parsed citationParts, fp string) bool {
	now, ok := a.bindFingerprintOK(ch, parsed)
	if !ok {
		return true
	}
	return now != fp
}

// bindFingerprint 与 bindChanged 使用同一套实体集合（写作章 + 引用篮），避免章纲注入角色污染指纹。
func (a *API) bindFingerprint(ch *model.Chapter, parsed citationParts) string {
	fp, _ := a.bindFingerprintOK(ch, parsed)
	return fp
}

func (a *API) bindFingerprintOK(ch *model.Chapter, parsed citationParts) (string, bool) {
	var chapterPtr *model.Chapter
	if ch != nil {
		var nowCh model.Chapter
		if a.DB.First(&nowCh, "id = ?", ch.ID).Error != nil {
			return "", false
		}
		chapterPtr = &nowCh
	}
	var chars []model.Character
	if len(parsed.Chars) > 0 {
		a.DB.Where("id IN ?", parsed.Chars).Find(&chars)
		if len(chars) < len(parsed.Chars) {
			return "", false
		}
	}
	var rels []model.Relation
	if len(parsed.Rels) > 0 {
		a.DB.Where("id IN ?", parsed.Rels).Find(&rels)
		if len(rels) < len(parsed.Rels) {
			return "", false
		}
	}
	ids := make([]string, 0, len(parsed.Chars)+len(parsed.Rels)+len(parsed.Locs)+len(parsed.Events)+len(parsed.Chapters)+len(parsed.Passages)*2)
	ids = append(ids, parsed.Chars...)
	for _, id := range parsed.Rels {
		ids = append(ids, "rel:"+id)
	}
	for _, id := range parsed.Locs {
		ids = append(ids, "loc:"+id)
	}
	for _, id := range parsed.Events {
		ids = append(ids, "event:"+id)
	}
	for _, id := range parsed.Chapters {
		ids = append(ids, "chapter:"+id)
	}
	for _, p := range parsed.Passages {
		ids = append(ids, "passage:"+p.ChapterID)
	}
	return sourceFingerprint(chapterPtr, chars, rels, ids), true
}

func sourceFingerprint(ch *model.Chapter, chars []model.Character, rels []model.Relation, citationIDs []string) string {
	var b strings.Builder
	if ch != nil {
		b.WriteString(ch.ID)
		b.WriteString(ch.UpdatedAt.UTC().Format(time.RFC3339Nano))
		b.WriteString(ch.Title)
		b.WriteString(ch.Status)
		b.WriteString(itoa(len(ch.Body)))
	}
	cids := append([]string{}, citationIDs...)
	sort.Strings(cids)
	for _, id := range cids {
		b.WriteString(id)
		b.WriteByte('|')
	}
	ids := make([]string, 0, len(chars))
	byID := map[string]model.Character{}
	for _, c := range chars {
		ids = append(ids, c.ID)
		byID[c.ID] = c
	}
	sort.Strings(ids)
	for _, id := range ids {
		c := byID[id]
		b.WriteString(c.ID)
		b.WriteString(c.UpdatedAt.UTC().Format(time.RFC3339Nano))
		b.WriteString(c.FrozenJSON)
		b.WriteString(c.Name)
		b.WriteString(c.Bio)
		b.WriteString(c.Status)
	}
	rids := make([]string, 0, len(rels))
	rBy := map[string]model.Relation{}
	for _, r := range rels {
		rids = append(rids, r.ID)
		rBy[r.ID] = r
	}
	sort.Strings(rids)
	for _, id := range rids {
		r := rBy[id]
		b.WriteString(r.ID)
		b.WriteString(r.Kind)
		b.WriteString(r.UpdatedAt.UTC().Format(time.RFC3339Nano))
	}
	return b.String()
}

func (a *API) AcceptDraft(ctx context.Context, c *app.RequestContext) {
	var draft model.GenerationDraft
	if err := a.DB.First(&draft, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "预览不存在")
		return
	}
	if draft.ChapterID == "" {
		httperr.BadRequest(c, "该预览未绑定章节")
		return
	}
	if draft.Status == "check" {
		httperr.BadRequest(c, "检查结果不能写入正文")
		return
	}
	var ch model.Chapter
	if err := a.DB.First(&ch, "id = ?", draft.ChapterID).Error; err != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	if ch.Status == "confirmed" {
		httperr.Code(c, consts.StatusConflict, httperr.ChapterConfirmed)
		return
	}
	var req struct {
		Mode    string `json:"mode"`
		Content string `json:"content"`
	}
	_ = c.BindAndValidate(&req)
	if strings.TrimSpace(req.Content) != "" {
		draft.Content = preferLongerDraft(draft.Content, req.Content)
	}
	now := time.Now()
	if strings.TrimSpace(ch.Body) != "" {
		if err := a.snapshot(ch, "before-accept"); err != nil {
			httperr.Internal(c, "保存版本失败")
			return
		}
	}
	scenes := a.listSceneUnits(ch.WorkID, ch.ID)
	if draft.SceneID != "" {
		var bindings []model.SceneBinding
		if err := a.DB.Where("work_id=? AND chapter_id=?", ch.WorkID, ch.ID).Find(&bindings).Error; err != nil {
			httperr.Internal(c, "无法核对场景范围")
			return
		}
		for _, binding := range bindings {
			valid := false
			for _, row := range scenes {
				if row.ID == binding.SceneID && row.BodyStart >= 0 && row.BodyEnd > row.BodyStart && row.BodyEnd <= runeLen(ch.Body) && binding.BodyDigest == digest(ch.Body) && binding.QuoteDigest == digest(sliceRunes(ch.Body, row.BodyStart, row.BodyEnd)) {
					valid = true
				}
			}
			if !valid {
				httperr.Conflict(c, "本章存在已失效的场景绑定，请先在故事画布核实范围")
				return
			}
		}
		var err error
		scenes, err = applySceneBodyReplace(&ch, scenes, draft.SceneID, draft.Content)
		if err != nil {
			httperr.BadRequest(c, "场景草稿写入失败："+err.Error())
			return
		}
		for _, s := range scenes {
			_ = a.DB.Model(&model.SceneUnit{}).Where("id = ?", s.ID).
				Updates(map[string]any{"body_start": s.BodyStart, "body_end": s.BodyEnd, "updated_at": now}).Error
		}
	} else if req.Mode == "replace" || strings.TrimSpace(ch.Body) == "" {
		ch.Body = draft.Content
	} else {
		ch.Body = strings.TrimRight(ch.Body, "\n") + "\n\n" + draft.Content
	}
	ch.ScenesFingerprint = scenesFingerprint(scenes)
	ch.UpdatedAt = now
	draft.Status = "accepted"
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "写入章节失败")
		return
	}
	_ = a.DB.Save(&draft).Error
	a.harvestFromChapter(ch, "generate")
	c.JSON(consts.StatusOK, map[string]any{"chapter": ch, "draft": draft, "scenesFingerprint": ch.ScenesFingerprint})
}

// UpsertDraft 把 Agent 面板里已显示的草稿写回库。强制停止后流式预览往往比库里的草稿更长。
func (a *API) UpsertDraft(ctx context.Context, c *app.RequestContext) {
	var req struct {
		ID        string `json:"id"`
		ThreadID  string `json:"threadId"`
		WorkID    string `json:"workId"`
		ChapterID string `json:"chapterId"`
		SceneID   string `json:"sceneId"`
		Content   string `json:"content"`
	}
	if err := c.BindAndValidate(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		httperr.BadRequest(c, "需要 content")
		return
	}
	if req.WorkID == "" {
		httperr.BadRequest(c, "需要 workId")
		return
	}
	if !a.leaseValid(req.WorkID, string(c.GetHeader("X-Lease-Id"))) {
		httperr.Code(c, consts.StatusConflict, httperr.LeaseExpired)
		return
	}
	if req.ChapterID != "" {
		var ch model.Chapter
		if a.DB.First(&ch, "id = ? AND work_id = ?", req.ChapterID, req.WorkID).Error != nil {
			httperr.NotFound(c, "章节不存在")
			return
		}
	}
	now := time.Now()
	var draft model.GenerationDraft
	if req.ID != "" {
		if a.DB.First(&draft, "id = ? AND work_id = ?", req.ID, req.WorkID).Error != nil {
			httperr.NotFound(c, "预览不存在")
			return
		}
		if draft.Status != "preview" {
			httperr.BadRequest(c, "该草稿已不能改")
			return
		}
		draft.Content = preferLongerDraft(draft.Content, req.Content)
		if req.ChapterID != "" {
			draft.ChapterID = req.ChapterID
		}
		if req.SceneID != "" {
			draft.SceneID = req.SceneID
		}
		if err := a.DB.Save(&draft).Error; err != nil {
			httperr.Internal(c, "保存草稿失败")
			return
		}
		c.JSON(consts.StatusOK, draft)
		return
	}
	draft = model.GenerationDraft{
		ID: id.New(), ThreadID: req.ThreadID, WorkID: req.WorkID, ChapterID: req.ChapterID,
		SceneID: req.SceneID, Content: req.Content, Status: "preview", CreatedAt: now,
	}
	if err := a.DB.Create(&draft).Error; err != nil {
		httperr.Internal(c, "保存草稿失败")
		return
	}
	c.JSON(consts.StatusCreated, draft)
}

func writeSSE(s *sse.Stream, event string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.Publish(&sse.Event{Event: event, Data: raw})
}

type citationParts struct {
	Chars    []string
	Rels     []string
	Locs     []string
	Events   []string
	Chapters []string
	Passages []passageRef
}

type passageRef struct {
	ChapterID string
	From      int
	To        int
}

func splitCitations(ids []string) citationParts {
	var out citationParts
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		switch {
		case strings.HasPrefix(id, "rel:"):
			out.Rels = append(out.Rels, strings.TrimPrefix(id, "rel:"))
		case strings.HasPrefix(id, "loc:"):
			out.Locs = append(out.Locs, strings.TrimPrefix(id, "loc:"))
		case strings.HasPrefix(id, "event:"):
			out.Events = append(out.Events, strings.TrimPrefix(id, "event:"))
		case strings.HasPrefix(id, "chapter:"):
			out.Chapters = append(out.Chapters, strings.TrimPrefix(id, "chapter:"))
		case strings.HasPrefix(id, "passage:"):
			if p, ok := parsePassageID(strings.TrimPrefix(id, "passage:")); ok {
				out.Passages = append(out.Passages, p)
			}
		case strings.HasPrefix(id, "char:"):
			out.Chars = append(out.Chars, strings.TrimPrefix(id, "char:"))
		default:
			out.Chars = append(out.Chars, id)
		}
	}
	return out
}

func parsePassageID(raw string) (passageRef, bool) {
	// chapterId:from:to
	i := strings.LastIndex(raw, ":")
	if i < 0 {
		return passageRef{}, false
	}
	to, err1 := strconv.Atoi(raw[i+1:])
	rest := raw[:i]
	j := strings.LastIndex(rest, ":")
	if j < 0 {
		return passageRef{}, false
	}
	from, err2 := strconv.Atoi(rest[j+1:])
	chapterID := rest[:j]
	if err1 != nil || err2 != nil || chapterID == "" || from < 0 || to <= from {
		return passageRef{}, false
	}
	return passageRef{ChapterID: chapterID, From: from, To: to}, true
}

func clipSummary(summary, body string, n int) string {
	if s := strings.TrimSpace(summary); s != "" {
		runes := []rune(s)
		if len(runes) > n {
			return string(runes[:n]) + "…"
		}
		return s
	}
	runes := []rune(strings.TrimSpace(body))
	if len(runes) > n {
		return string(runes[:n]) + "…"
	}
	return string(runes)
}

func (a *API) loadPassages(workID string, refs []passageRef) []assemble.Passage {
	var out []assemble.Passage
	for _, ref := range refs {
		var ch model.Chapter
		if a.DB.First(&ch, "id = ? AND work_id = ?", ref.ChapterID, workID).Error != nil {
			continue
		}
		runes := []rune(ch.Body)
		if ref.From >= len(runes) {
			continue
		}
		to := ref.To
		if to > len(runes) {
			to = len(runes)
		}
		if to <= ref.From {
			continue
		}
		text := string(runes[ref.From:to])
		if strings.TrimSpace(text) == "" {
			continue
		}
		out = append(out, assemble.Passage{
			ChapterIdx: ch.Idx, Title: ch.Title, Text: text, From: ref.From, To: to,
		})
	}
	return out
}
