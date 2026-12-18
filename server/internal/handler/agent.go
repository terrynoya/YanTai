package handler

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/hertz-contrib/sse"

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
		ChapterID           string   `json:"chapterId"`
		WritingChapterIndex int      `json:"writingChapterIndex"`
		Instruction         string   `json:"instruction"`
		CitationIDs         []string `json:"citationIds"`
		MaxChars            int      `json:"maxChars"`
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
		rels = relationsBefore(a.DB,work.ID,rels,chapterPtr)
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
	maxChars := req.MaxChars
	if maxChars < 400 {
		maxChars = DefaultDraftMaxChars(work)
	}
	if maxChars > 8000 {
		maxChars = 8000
	}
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
	if instr == "" {
		instr = "请根据【作者指示】缺失时的默认：只汇报可用工具，不要擅自起草正文。"
		intent = "general"
	}
	brief := assemble.MaterialBrief(in)
	msgs := []llm.Message{
		{Role: "system", Content: agentSystemPrompt(intent)},
		{Role: "user", Content: "【引用摘要】\n" + brief + "\n【作者指示】（必须优先执行）\n" + instr},
	}
	rc.Tools = rc.buildRegistry()
	tools := rc.Tools.ForIntent(intent)
	_ = writeSSE(s, "step", map[string]any{"kind": "intent", "text": "任务意图：" + intentLabel(intent)})
	mutated := false
	const maxRounds = 8
	for round := 0; round < maxRounds; round++ {
		if !a.leaseValid(work.ID, leaseID) {
			_ = writeSSE(s, "error", map[string]any{"message": "作品已在别处打开"})
			return
		}
		if a.bindChanged(chapterPtr, parsed, fp) {
			_ = writeSSE(s, "step", map[string]any{"kind": "abort", "text": httperr.Message(httperr.BindChanged)})
			_ = writeSSE(s, "error", map[string]any{"code": httperr.BindChanged, "message": httperr.Message(httperr.BindChanged)})
			return
		}
		res, err := a.LLM.Chat(ctx, msgs, tools)
		if err != nil {
			_ = writeSSE(s, "error", map[string]any{"message": err.Error()})
			return
		}
		if len(res.ToolCalls) == 0 {
			// 建角色意图但模型只回了话：服务端兜底创建，避免引用在篮时误写成正文
			if intent == "create_character" && round == 0 {
				for _, call := range fallbackCreateCharacterCalls(instr) {
					_ = writeSSE(s, "tool", map[string]any{
						"name": call.Function.Name, "args": call.Function.Arguments, "status": "call",
						"summary": "兜底调用 " + call.Function.Name,
					})
					out := rc.execTool(call.Function.Name, call.Function.Arguments)
					if out.Mutated {
						mutated = true
						rc.FP = a.bindFingerprint(rc.Chapter, rc.Parsed)
					}
					st := "ok"
					if !out.OK {
						st = "err"
					}
					_ = writeSSE(s, "tool", map[string]any{
						"name": call.Function.Name, "status": st, "summary": out.Summary, "data": out.Data,
					})
				}
				_ = writeSSE(s, "delta", map[string]any{"text": "已按指示在角色库添加角色（模型未调工具，已兜底执行）。"})
				_ = writeSSE(s, "step", map[string]any{"kind": "done", "text": "执行结束"})
				_ = writeSSE(s, "done", map[string]any{"ok": true, "mutated": mutated})
				return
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
			out := rc.execTool(name, call.Function.Arguments)
			if out.Mutated {
				mutated = true
				// Agent 自身写库不算「外部改绑」；刷新指纹后继续多轮。
				rc.FP = a.bindFingerprint(rc.Chapter, rc.Parsed)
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
	_ = writeSSE(s, "step", map[string]any{"kind": "warn", "text": "达到工具轮次上限，已停止。"})
	_ = writeSSE(s, "done", map[string]any{"ok": true, "mutated": mutated})
}

func intentLabel(intent string) string {
	switch intent {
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
		Mode string `json:"mode"`
	}
	_ = c.BindAndValidate(&req)
	now := time.Now()
	scenes := a.listSceneUnits(ch.WorkID, ch.ID)
	if draft.SceneID != "" {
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
