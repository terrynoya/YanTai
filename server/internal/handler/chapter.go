package handler

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
	"noveleditor/server/internal/names"
	"noveleditor/server/internal/textdiff"
)

func (a *API) ConfirmChapter(ctx context.Context, c *app.RequestContext) {
	var ch model.Chapter
	if err := a.DB.First(&ch, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	if strings.TrimSpace(ch.Body) == "" {
		httperr.BadRequest(c, "空章不能确认")
		return
	}
	now := time.Now()
	if err := a.snapshot(ch, "confirm"); err != nil {
		httperr.Internal(c, "保存版本失败")
		return
	}
	ch.Status = "confirmed"
	ch.ConfirmedAt = &now
	ch.Summary = summarize(ch.Body)
	ch.Postprocess = "done"
	ch.UpdatedAt = now
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "确认章节失败")
		return
	}
	admitted := a.AdmitChapter(ch)
	var later int64
	a.DB.Model(&model.Chapter{}).Where("work_id = ? AND idx > ? AND status = ?", ch.WorkID, ch.Idx, "confirmed").Count(&later)
	c.JSON(consts.StatusOK, map[string]any{
		"chapter": ch,
		"impact": map[string]any{
			"laterConfirmed": later,
			"events":         admitted["events"],
			"ledger":         admitted["ledger"],
			"proposals":      admitted["proposals"],
			"places":         admitted["places"],
			"threads":        admitted["threads"],
			"note":           "后续已确认章不会自动改正文。共同出场与线索已进建议队列，需你采用后才入账。",
		},
	})
}

func (a *API) ReopenChapter(ctx context.Context, c *app.RequestContext) {
	var ch model.Chapter
	if err := a.DB.First(&ch, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	if ch.Status != "confirmed" {
		httperr.BadRequest(c, "本章不是确认稿")
		return
	}
	if err := a.snapshot(ch, "reopen"); err != nil {
		httperr.Internal(c, "保存版本失败")
		return
	}
	now := time.Now()
	ch.Status = "draft"
	ch.UpdatedAt = now
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "重开失败")
		return
	}
	var later int64
	a.DB.Model(&model.Chapter{}).Where("work_id = ? AND idx > ? AND status = ?", ch.WorkID, ch.Idx, "confirmed").Count(&later)
	var laterChapters []model.Chapter
	a.DB.Select("id", "idx", "title", "status").Where("work_id = ? AND idx > ? AND status = ?", ch.WorkID, ch.Idx, "confirmed").Order("idx asc").Find(&laterChapters)
	var laterTitles []string
	for _, lc := range laterChapters {
		laterTitles = append(laterTitles, "第"+itoa(lc.Idx)+"章《"+lc.Title+"》")
	}
	var ledgerN, eventN, threadN, outlineN int64
	a.DB.Model(&model.StateLedger{}).Where("work_id = ? AND chapter_id = ? AND status = ?", ch.WorkID, ch.ID, "active").Count(&ledgerN)
	a.DB.Model(&model.Event{}).Where("work_id = ? AND chapter_id = ?", ch.WorkID, ch.ID).Count(&eventN)
	a.DB.Model(&model.NarrativeThread{}).Where("work_id = ? AND planted_chapter = ? AND status = ?", ch.WorkID, ch.Idx, "open").Count(&threadN)
	a.DB.Model(&model.ChapterOutline{}).Where("work_id = ? AND chapter_id = ?", ch.WorkID, ch.ID).Count(&outlineN)
	c.JSON(consts.StatusOK, map[string]any{
		"chapter": ch,
		"impact": map[string]any{
			"laterConfirmed": later,
			"laterTitles":    laterTitles,
			"ledgerRows":     ledgerN,
			"events":         eventN,
			"openThreads":    threadN,
			"hasOutline":     outlineN > 0,
			"note":           "已重开为草稿。后续已确认章与账本不会自动改正文；请人工核对影响清单。",
		},
	})
}

func (a *API) ListVersions(ctx context.Context, c *app.RequestContext) {
	var list []model.ChapterVersion
	if err := a.DB.Select("id", "chapter_id", "work_id", "title", "source", "created_at", "body").
		Where("chapter_id = ?", c.Param("id")).Order("created_at desc").Find(&list).Error; err != nil {
		httperr.Internal(c, "读取版本失败")
		return
	}
	items := make([]map[string]any, 0, len(list))
	for _, v := range list {
		items = append(items, map[string]any{
			"id": v.ID, "chapterId": v.ChapterID, "workId": v.WorkID, "title": v.Title,
			"source": v.Source, "createdAt": v.CreatedAt, "chars": countDraftChars(v.Body),
		})
	}
	c.JSON(consts.StatusOK, map[string]any{"items": items})
}

func (a *API) GetVersion(ctx context.Context, c *app.RequestContext) {
	var v model.ChapterVersion
	if err := a.DB.First(&v, "id = ? AND chapter_id = ?", c.Param("versionId"), c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "版本不存在")
		return
	}
	c.JSON(consts.StatusOK, v)
}

func (a *API) CreateVersion(ctx context.Context, c *app.RequestContext) {
	var ch model.Chapter
	if err := a.DB.First(&ch, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	if err := a.snapshot(ch, "manual"); err != nil {
		httperr.Internal(c, "保存版本失败")
		return
	}
	var v model.ChapterVersion
	_ = a.DB.Where("chapter_id = ?", ch.ID).Order("created_at desc").First(&v).Error
	c.JSON(consts.StatusCreated, map[string]any{
		"id": v.ID, "chapterId": v.ChapterID, "title": v.Title, "source": v.Source,
		"createdAt": v.CreatedAt, "chars": countDraftChars(v.Body),
	})
}

func (a *API) RestoreVersion(ctx context.Context, c *app.RequestContext) {
	var ch model.Chapter
	if err := a.DB.First(&ch, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	if ch.Status == "confirmed" {
		httperr.Code(c, consts.StatusConflict, httperr.ChapterConfirmed)
		return
	}
	var req struct {
		VersionID string `json:"versionId"`
	}
	if err := c.BindAndValidate(&req); err != nil || req.VersionID == "" {
		httperr.BadRequest(c, "需要 versionId")
		return
	}
	var v model.ChapterVersion
	if err := a.DB.First(&v, "id = ? AND chapter_id = ?", req.VersionID, ch.ID).Error; err != nil {
		httperr.NotFound(c, "版本不存在")
		return
	}
	if err := a.snapshot(ch, "restore"); err != nil {
		httperr.Internal(c, "保存版本失败")
		return
	}
	ch.Body = v.Body
	if strings.TrimSpace(v.Title) != "" {
		ch.Title = v.Title
	}
	ch.UpdatedAt = time.Now()
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "回滚失败")
		return
	}
	a.harvestFromChapter(ch, "restore")
	c.JSON(consts.StatusOK, ch)
}

func (a *API) DiffChapter(ctx context.Context, c *app.RequestContext) {
	var ch model.Chapter
	if err := a.DB.First(&ch, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	fromID := string(c.Query("from"))
	toID := string(c.Query("to"))
	left, right := "", ch.Body
	if fromID != "" {
		var v model.ChapterVersion
		if err := a.DB.First(&v, "id = ? AND chapter_id = ?", fromID, ch.ID).Error; err != nil {
			httperr.NotFound(c, "对比版本不存在")
			return
		}
		left = v.Body
	} else {
		var v model.ChapterVersion
		if err := a.DB.Where("chapter_id = ?", ch.ID).Order("created_at desc").First(&v).Error; err == nil {
			left = v.Body
			fromID = v.ID
		}
	}
	if toID != "" {
		var v model.ChapterVersion
		if err := a.DB.First(&v, "id = ? AND chapter_id = ?", toID, ch.ID).Error; err != nil {
			httperr.NotFound(c, "对比版本不存在")
			return
		}
		right = v.Body
	}
	spans := textdiff.Paragraphs(left, right)
	added, deleted := 0, 0
	for _, s := range spans {
		n := countDraftChars(s.Text)
		if s.Kind == "add" {
			added += n
		} else if s.Kind == "del" {
			deleted += n
		}
	}
	toLabel := "current"
	if toID != "" {
		toLabel = toID
	}
	c.JSON(consts.StatusOK, map[string]any{
		"from":    fromID,
		"to":      toLabel,
		"spans":   spans,
		"added":   added,
		"deleted": deleted,
		"same":    added == 0 && deleted == 0,
	})
}

func (a *API) snapshot(ch model.Chapter, source string) error {
	v := model.ChapterVersion{
		ID: id.New(), ChapterID: ch.ID, WorkID: ch.WorkID,
		Body: ch.Body, Title: ch.Title, Source: source, CreatedAt: time.Now(),
	}
	return a.DB.Create(&v).Error
}

func (a *API) indexAppearances(ch model.Chapter) {
	var chars []model.Character
	a.DB.Where("work_id = ?", ch.WorkID).Find(&chars)
	a.indexAppearancesWith(ch, chars)
}

func (a *API) harvestFromChapter(ch model.Chapter, source string) {
	a.purgeFalseNames(ch.WorkID)
	var existing []model.Character
	a.DB.Where("work_id = ?", ch.WorkID).Find(&existing)
	existNames := make([]string, 0, len(existing))
	for _, c := range existing {
		existNames = append(existNames, c.Name)
		existNames = append(existNames, names.Labels(c.Name, c.AliasesJSON)...)
	}
	// 至少出现 2 次才抽新角色，避免「一会儿才」「作上」等碎片一次命中入账
	hits := names.ExtractMin(ch.Body, existNames, 40, 2)
	now := time.Now()
	var created []model.Character
	for _, hit := range hits {
		chrc := model.Character{
			ID: id.New(), WorkID: ch.WorkID, Name: hit.Name, Role: "正文待校对",
			Bio: "从本章正文抽取，尚未校对。", FrozenJSON: "[]", Source: source,
			Status: "pending", NeedsReview: true, AliasesJSON: "[]",
			CreatedAt: now, UpdatedAt: now,
		}
		if err := a.DB.Create(&chrc).Error; err != nil {
			continue
		}
		created = append(created, chrc)
	}
	all := append(existing, created...)
	a.indexAppearancesWith(ch, all)
	onCanvas := created
	for _, c := range existing {
		if c.Status == "ignored" || !names.LooksLikeName(c.Name) {
			continue
		}
		if names.CountAny(ch.Body, names.Labels(c.Name, c.AliasesJSON)) > 0 {
			onCanvas = append(onCanvas, c)
		}
	}
	a.placeOnCanvas(ch.WorkID, onCanvas)
}

func (a *API) purgeFalseNames(workID string) {
	var pending []model.Character
	a.DB.Where("work_id = ? AND status = ?", workID, "pending").Find(&pending)
	var drop []string
	for _, c := range pending {
		if names.LooksLikeName(c.Name) {
			continue
		}
		if !canvasCharacterLinked(a.DB, workID, c.ID) {
			drop = append(drop, c.ID)
		}
	}
	if len(drop) == 0 {
		return
	}
	a.DB.Where("character_id IN ?", drop).Delete(&model.Appearance{})
	a.DB.Where("id IN ?", drop).Delete(&model.Character{})
	a.rewriteCanvas(workID, nil, drop)
}

func summarize(body string) string {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	n := utf8.RuneCountInString(body)
	if n <= 180 {
		return body
	}
	return string([]rune(body)[:180]) + "…"
}

func parseCanvas(raw string) canvasDoc {
	var doc canvasDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return canvasDoc{}
	}
	return doc
}
