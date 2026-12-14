package handler

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

type outlineView struct {
	model.ChapterOutline
	CastNames     []string  `json:"castNames"`
	PlaceNames    []string  `json:"placeNames"`
	ChapterStatus string    `json:"chapterStatus"`
	HasBody       bool      `json:"hasBody"`
	BodyCast      []castHit `json:"bodyCast"`
	OnlyInOutline []castHit `json:"onlyInOutline"`
	OnlyInBody    []castHit `json:"onlyInBody"`
	CastConflict  bool      `json:"castConflict"`
}

type castHit struct {
	CharacterID string `json:"characterId"`
	Name        string `json:"name"`
	Count       int    `json:"count"`
	Offset      int    `json:"offset"`
}

func (a *API) ListOutlines(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	a.ensureOutlines(work.ID)
	var list []model.ChapterOutline
	a.DB.Where("work_id = ?", work.ID).Order("idx asc").Find(&list)
	c.JSON(consts.StatusOK, map[string]any{"items": a.viewOutlines(work.ID, list)})
}

func (a *API) ensureOutlines(workID string) {
	var chapters []model.Chapter
	a.DB.Where("work_id = ?", workID).Order("idx asc").Find(&chapters)
	now := time.Now()
	for _, ch := range chapters {
		var exist model.ChapterOutline
		if a.DB.Where("work_id = ? AND chapter_id = ?", workID, ch.ID).First(&exist).Error == nil {
			if exist.Idx != ch.Idx || (exist.Title == "" && ch.Title != "") {
				exist.Idx = ch.Idx
				if exist.Title == "" {
					exist.Title = ch.Title
				}
				exist.UpdatedAt = now
				_ = a.DB.Save(&exist).Error
			}
			continue
		}
		_ = a.DB.Create(&model.ChapterOutline{
			ID: id.New(), WorkID: workID, ChapterID: ch.ID, Idx: ch.Idx, Title: ch.Title,
			CastJSON: "[]", PlacesJSON: "[]", ThreadIDsJSON: "[]", CreatedAt: now, UpdatedAt: now,
		}).Error
	}
}

func (a *API) UpsertOutline(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		ID               string   `json:"id"`
		ChapterID        string   `json:"chapterId"`
		Idx              int      `json:"idx"`
		Title            string   `json:"title"`
		Beat             string   `json:"beat"`
		Theme            string   `json:"theme"`
		Synopsis         string   `json:"synopsis"`
		CastIDs          []string `json:"castIds"`
		PlaceNames       []string `json:"placeNames"`
		ThreadIDs        []string `json:"threadIds"`
		Forbid           string   `json:"forbid"`
		ForceOutlineOnly bool     `json:"forceOutlineOnly"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	now := time.Now()
	var row model.ChapterOutline
	if req.ID != "" {
		if a.DB.First(&row, "id = ? AND work_id = ?", req.ID, work.ID).Error != nil {
			httperr.NotFound(c, "章纲不存在")
			return
		}
	} else if req.ChapterID != "" {
		_ = a.DB.Where("work_id = ? AND chapter_id = ?", work.ID, req.ChapterID).First(&row).Error
	}
	if row.ID == "" {
		row.ID = id.New()
		row.WorkID = work.ID
		row.CreatedAt = now
		if req.ChapterID == "" && req.Idx > 0 {
			var ch model.Chapter
			if a.DB.Where("work_id = ? AND idx = ?", work.ID, req.Idx).First(&ch).Error == nil {
				req.ChapterID = ch.ID
				if req.Title == "" {
					req.Title = ch.Title
				}
			}
		}
	}
	if req.ChapterID != "" {
		row.ChapterID = req.ChapterID
	}
	if req.Idx > 0 {
		row.Idx = req.Idx
	}
	if strings.TrimSpace(req.Title) != "" {
		row.Title = strings.TrimSpace(req.Title)
	}

	oldCast := map[string]bool{}
	for _, id := range decodeStringSlice(row.CastJSON) {
		oldCast[id] = true
	}
	newCast := map[string]bool{}
	for _, id := range req.CastIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			newCast[id] = true
		}
	}
	var removedInBody []castHit
	if row.ChapterID != "" {
		body := a.bodyCastForChapter(work.ID, row.ChapterID)
		bodySet := map[string]castHit{}
		for _, h := range body {
			bodySet[h.CharacterID] = h
		}
		for id := range oldCast {
			if newCast[id] {
				continue
			}
			if h, ok := bodySet[id]; ok {
				removedInBody = append(removedInBody, h)
			}
		}
		if len(removedInBody) > 0 && !req.ForceOutlineOnly {
			c.JSON(consts.StatusConflict, map[string]any{
				"error": map[string]any{
					"code":    "OUTLINE_CAST_BODY_CONFLICT",
					"message": "有角色已在本章正文出场，从章纲移除不会自动改正文。",
				},
				"removedInBody": removedInBody,
				"hint":          "可选：仍只改章纲（forceOutlineOnly）、打开正文删改，或用 Agent 按新纲预览改写。",
			})
			return
		}
	}

	row.Beat = strings.TrimSpace(req.Beat)
	row.Theme = strings.TrimSpace(req.Theme)
	row.Synopsis = strings.TrimSpace(req.Synopsis)
	row.Forbid = strings.TrimSpace(req.Forbid)
	row.CastJSON = encodeStringSlice(req.CastIDs)
	row.PlacesJSON = encodeStringSlice(req.PlaceNames)
	row.ThreadIDsJSON = encodeStringSlice(req.ThreadIDs)
	row.UpdatedAt = now
	if err := a.DB.Save(&row).Error; err != nil {
		httperr.Internal(c, "保存章纲失败")
		return
	}
	a.syncPlanEvent(row)
	views := a.viewOutlines(work.ID, []model.ChapterOutline{row})
	c.JSON(consts.StatusOK, views[0])
}

func (a *API) syncPlanEvent(o model.ChapterOutline) {
	sum := strings.TrimSpace(o.Beat)
	if sum == "" {
		sum = strings.TrimSpace(o.Theme)
	}
	if sum == "" {
		sum = strings.TrimSpace(o.Synopsis)
	}
	if o.ChapterID == "" || sum == "" {
		return
	}
	if len([]rune(sum)) > 120 {
		sum = string([]rune(sum)[:120]) + "…"
	}
	now := time.Now()
	var ev model.Event
	err := a.DB.Where("work_id = ? AND chapter_id = ? AND source = ?", o.WorkID, o.ChapterID, "plan").First(&ev).Error
	title := o.Title
	if title == "" {
		title = "第" + itoa(o.Idx) + "章计划"
	}
	if err != nil {
		_ = a.DB.Create(&model.Event{
			ID: id.New(), WorkID: o.WorkID, ChapterID: o.ChapterID, Idx: o.Idx,
			Title: title, Summary: sum, Source: "plan", CreatedAt: now, UpdatedAt: now,
		}).Error
		return
	}
	ev.Title = title
	ev.Summary = sum
	ev.Idx = o.Idx
	ev.UpdatedAt = now
	_ = a.DB.Save(&ev).Error
}

func (a *API) outlineForChapter(workID, chapterID string, idx int) *model.ChapterOutline {
	var o model.ChapterOutline
	if chapterID != "" {
		if a.DB.Where("work_id = ? AND chapter_id = ?", workID, chapterID).First(&o).Error == nil {
			return &o
		}
	}
	if idx > 0 && a.DB.Where("work_id = ? AND idx = ?", workID, idx).First(&o).Error == nil {
		return &o
	}
	return nil
}

func (a *API) bodyCastForChapter(workID, chapterID string) []castHit {
	var apps []model.Appearance
	a.DB.Where("work_id = ? AND chapter_id = ?", workID, chapterID).Find(&apps)
	if len(apps) == 0 {
		return nil
	}
	ids := make([]string, 0, len(apps))
	for _, ap := range apps {
		ids = append(ids, ap.CharacterID)
	}
	var chars []model.Character
	a.DB.Where("work_id = ? AND id IN ?", workID, ids).Find(&chars)
	nameOf := map[string]string{}
	for _, ch := range chars {
		nameOf[ch.ID] = ch.Name
	}
	out := make([]castHit, 0, len(apps))
	for _, ap := range apps {
		if ap.Count <= 0 {
			continue
		}
		name := nameOf[ap.CharacterID]
		if name == "" {
			continue
		}
		out = append(out, castHit{
			CharacterID: ap.CharacterID, Name: name, Count: ap.Count, Offset: ap.Offset,
		})
	}
	return out
}

func (a *API) viewOutlines(workID string, list []model.ChapterOutline) []outlineView {
	var chars []model.Character
	a.DB.Where("work_id = ?", workID).Find(&chars)
	nameOf := map[string]string{}
	for _, ch := range chars {
		nameOf[ch.ID] = ch.Name
	}
	var chapters []model.Chapter
	a.DB.Where("work_id = ?", workID).Find(&chapters)
	chOf := map[string]model.Chapter{}
	for _, ch := range chapters {
		chOf[ch.ID] = ch
	}
	out := make([]outlineView, 0, len(list))
	for _, o := range list {
		v := outlineView{ChapterOutline: o}
		planIDs := decodeStringSlice(o.CastJSON)
		planSet := map[string]bool{}
		for _, id := range planIDs {
			planSet[id] = true
			if n := nameOf[id]; n != "" {
				v.CastNames = append(v.CastNames, n)
			} else {
				v.CastNames = append(v.CastNames, id)
			}
		}
		v.PlaceNames = decodeStringSlice(o.PlacesJSON)
		if ch, ok := chOf[o.ChapterID]; ok {
			v.ChapterStatus = ch.Status
			v.HasBody = strings.TrimSpace(ch.Body) != ""
		}
		if o.ChapterID != "" && v.HasBody {
			v.BodyCast = a.bodyCastForChapter(workID, o.ChapterID)
			bodySet := map[string]bool{}
			for _, h := range v.BodyCast {
				bodySet[h.CharacterID] = true
				if !planSet[h.CharacterID] {
					v.OnlyInBody = append(v.OnlyInBody, h)
				}
			}
			for _, id := range planIDs {
				if bodySet[id] {
					continue
				}
				v.OnlyInOutline = append(v.OnlyInOutline, castHit{
					CharacterID: id, Name: nameOf[id],
				})
			}
			v.CastConflict = len(v.OnlyInBody) > 0 || len(v.OnlyInOutline) > 0
		}
		out = append(out, v)
	}
	return out
}

func encodeStringSlice(ids []string) string {
	clean := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		return "[]"
	}
	raw, _ := json.Marshal(clean)
	return string(raw)
}

func decodeStringSlice(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var out []string
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}
