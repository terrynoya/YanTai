package handler

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/hertz-contrib/sse"

	"noveleditor/server/internal/assemble"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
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
		Stage               string   `json:"stage"`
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

	charIDs, relIDs := splitCitations(req.CitationIDs)
	var chars []model.Character
	if len(charIDs) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, charIDs).Find(&chars)
		chars = dropIgnored(chars)
	}
	var rels []model.Relation
	if len(relIDs) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, relIDs).Find(&rels)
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

	citedIDs := make([]string, 0, len(chars))
	nameOf := map[string]string{}
	for _, ch := range chars {
		citedIDs = append(citedIDs, ch.ID)
		nameOf[ch.ID] = ch.Name
	}
	var facts []assemble.Fact
	if chapterPtr != nil {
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
			threadFacts = append(threadFacts, assemble.Thread{Title: th.Title, Due: th.DueChapter})
		}
	}
	in := assemble.Input{
		Work:          work,
		Chapter:       chapterPtr,
		PrevChapter:   prev,
		FutureSkipped: int(futureSkipped),
		Characters:    chars,
		Relations:     rels,
		Instruction:   req.Instruction,
		MaxChars:      req.MaxChars,
		Ledger:        facts,
		Threads:       threadFacts,
	}
	msgs := assemble.Messages(in)
	bind := assemble.Explain(in)
	fp := sourceFingerprint(chapterPtr, chars)

	c.SetStatusCode(consts.StatusOK)
	s := sse.NewStream(c)
	_ = writeSSE(s, "bind", bind)
	_ = writeSSE(s, "step", map[string]any{"kind": "plan", "text": bind.Text})
	_ = writeSSE(s, "step", map[string]any{"kind": "write", "text": "开始生成预览正文（不会自动覆盖本章）。"})

	leaseID := string(c.GetHeader("X-Lease-Id"))
	var full strings.Builder
	n := 0
	streamCtx := ctx
	text, err := a.LLM.Stream(streamCtx, msgs, func(delta string) error {
		full.WriteString(delta)
		n++
		if n%32 == 0 && !a.leaseValid(work.ID, leaseID) {
			return errLeaseStolen
		}
		return writeSSE(s, "delta", map[string]any{"text": delta})
	})
	if errors.Is(err, errLeaseStolen) {
		_ = writeSSE(s, "error", map[string]any{"message": "作品已在别处打开"})
		return
	}
	if err != nil {
		_ = writeSSE(s, "error", map[string]any{"message": "生成已中止"})
		return
	}
	if text == "" {
		text = full.String()
	}
	if chapterPtr != nil {
		var nowCh model.Chapter
		if err := a.DB.First(&nowCh, "id = ?", chapterPtr.ID).Error; err == nil {
			chapterPtr = &nowCh
		}
	}
	if len(chars) > 0 {
		ids := make([]string, 0, len(chars))
		for _, ch := range chars {
			ids = append(ids, ch.ID)
		}
		a.DB.Where("id IN ?", ids).Find(&chars)
	}
	aborted := sourceFingerprint(chapterPtr, chars) != fp
	if aborted {
		_ = writeSSE(s, "error", map[string]any{"code": httperr.BindChanged, "message": httperr.Message(httperr.BindChanged)})
	}
	draft := model.GenerationDraft{
		ID: id.New(), ThreadID: th.ID, WorkID: work.ID, ChapterID: req.ChapterID,
		Content: text, Status: map[bool]string{true: "recovery", false: "preview"}[aborted], CreatedAt: time.Now(),
	}
	if err := a.DB.Create(&draft).Error; err != nil {
		_ = writeSSE(s, "error", map[string]any{"message": "保存预览失败"})
		return
	}
	_ = writeSSE(s, "draft", map[string]any{"draftId": draft.ID, "content": draft.Content, "chapterId": draft.ChapterID, "recovery": aborted})
	if !aborted {
		_ = writeSSE(s, "done", map[string]any{"ok": true})
	}
}

func sourceFingerprint(ch *model.Chapter, chars []model.Character) string {
	var b strings.Builder
	if ch != nil {
		b.WriteString(ch.ID)
		b.WriteString(ch.UpdatedAt.UTC().Format(time.RFC3339Nano))
		b.WriteString(ch.Title)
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
	if req.Mode == "replace" || strings.TrimSpace(ch.Body) == "" {
		ch.Body = draft.Content
	} else {
		ch.Body = strings.TrimRight(ch.Body, "\n") + "\n\n" + draft.Content
	}
	ch.UpdatedAt = now
	draft.Status = "accepted"
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "写入章节失败")
		return
	}
	_ = a.DB.Save(&draft).Error
	a.harvestFromChapter(ch, "generate")
	c.JSON(consts.StatusOK, map[string]any{"chapter": ch, "draft": draft})
}

func writeSSE(s *sse.Stream, event string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.Publish(&sse.Event{Event: event, Data: raw})
}

func splitCitations(ids []string) (chars, rels []string) {
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if strings.HasPrefix(id, "rel:") {
			rels = append(rels, strings.TrimPrefix(id, "rel:"))
			continue
		}
		if strings.HasPrefix(id, "char:") {
			chars = append(chars, strings.TrimPrefix(id, "char:"))
			continue
		}
		chars = append(chars, id)
	}
	return
}
