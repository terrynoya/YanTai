package handler

import (
	"context"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/assemble"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

type sceneView struct {
	VerifiedText string `json:"verifiedText,omitempty"`
	model.SceneUnit
	Tags       []string `json:"tags"`
	CastIds    []string `json:"castIds"`
	PlaceNames []string `json:"placeNames"`
	CastNames  []string `json:"castNames,omitempty"`
}

func viewScene(s model.SceneUnit, nameOf map[string]string) sceneView {
	cast := decodeStringSlice(s.CastJSON)
	names := make([]string, 0, len(cast))
	for _, cid := range cast {
		if n := nameOf[cid]; n != "" {
			names = append(names, n)
		}
	}
	return sceneView{
		SceneUnit:  s,
		Tags:       decodeStringSlice(s.TagsJSON),
		CastIds:    cast,
		PlaceNames: decodeStringSlice(s.PlacesJSON),
		CastNames:  names,
	}
}

func (a *API) charNameMap(workID string) map[string]string {
	var chars []model.Character
	_ = a.DB.Where("work_id = ?", workID).Find(&chars).Error
	m := map[string]string{}
	for _, c := range chars {
		m[c.ID] = c.Name
	}
	return m
}

func (a *API) listSceneUnits(workID, chapterID string) []model.SceneUnit {
	var rows []model.SceneUnit
	q := a.DB.Where("work_id = ?", workID)
	if chapterID != "" {
		q = q.Where("chapter_id = ?", chapterID)
	}
	_ = q.Order("ord asc").Find(&rows).Error
	return rows
}

func scenesToAssemble(rows []model.SceneUnit, nameOf map[string]string) []assemble.Scene {
	out := make([]assemble.Scene, 0, len(rows))
	for _, s := range rows {
		castNames := make([]string, 0)
		for _, cid := range decodeStringSlice(s.CastJSON) {
			if n := nameOf[cid]; n != "" {
				castNames = append(castNames, n)
			}
		}
		out = append(out, assemble.Scene{
			ID: s.ID, Ord: s.Ord, Title: s.Title, Summary: s.Summary, Beat: s.Beat,
			Tension: s.Tension, Tags: decodeStringSlice(s.TagsJSON),
			Cast: castNames, Places: decodeStringSlice(s.PlacesJSON),
			TargetWords: s.TargetWords, Status: s.Status,
		})
	}
	return out
}

// Only expose a range when its current slice still matches an accepted scene draft.
// A scene-chain fingerprint alone cannot detect edits to the chapter body.
func verifySceneRanges(items []sceneView, body string, drafts []model.GenerationDraft) {
	text := []rune(body)
	byID := make(map[string]*sceneView)
	for i := range items {
		byID[items[i].ID] = &items[i]
	}
	for _, d := range drafts {
		s := byID[d.SceneID]
		if s == nil || s.BodyStart < 0 || s.BodyEnd <= s.BodyStart || s.BodyEnd > len(text) {
			continue
		}
		if content := strings.TrimSpace(d.Content); content == string(text[s.BodyStart:s.BodyEnd]) {
			s.VerifiedText = content
		}
	}
}

// ListScenes GET /works/:id/scenes?chapterId=
func (a *API) ListScenes(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	chapterID := string(c.Query("chapterId"))
	rows := a.listSceneUnits(work.ID, chapterID)
	names := a.charNameMap(work.ID)
	items := make([]sceneView, 0, len(rows))
	for _, s := range rows {
		items = append(items, viewScene(s, names))
	}
	out := map[string]any{"items": items, "chapterWords": WordsPerChapter(work)}
	if chapterID != "" {
		fp := scenesFingerprint(rows)
		out["fingerprint"] = fp
		var ch model.Chapter
		if a.DB.First(&ch, "id = ? AND work_id = ?", chapterID, work.ID).Error == nil {
			out["bodyFingerprint"] = ch.ScenesFingerprint
			if string(c.Query("verifyRanges")) == "1" && fp != "" && fp == ch.ScenesFingerprint {
				var drafts []model.GenerationDraft
				if a.DB.Select("scene_id", "content").Where("work_id = ? AND chapter_id = ? AND scene_id <> '' AND status = ?", work.ID, chapterID, "accepted").Find(&drafts).Error == nil {
					verifySceneRanges(items, ch.Body, drafts)
				}
			}
			out["hasBody"] = strings.TrimSpace(ch.Body) != ""
			out["stale"] = strings.TrimSpace(ch.Body) != "" && ch.ScenesFingerprint != "" && fp != "" && ch.ScenesFingerprint != fp
		}
	} else {
		// 全章：附带每章 stale 标记
		byCh := map[string][]model.SceneUnit{}
		for _, s := range rows {
			byCh[s.ChapterID] = append(byCh[s.ChapterID], s)
		}
		var chs []model.Chapter
		_ = a.DB.Where("work_id = ?", work.ID).Find(&chs).Error
		staleMap := map[string]bool{}
		fpMap := map[string]string{}
		for _, ch := range chs {
			fp := scenesFingerprint(byCh[ch.ID])
			fpMap[ch.ID] = fp
			staleMap[ch.ID] = strings.TrimSpace(ch.Body) != "" && ch.ScenesFingerprint != "" && fp != "" && ch.ScenesFingerprint != fp
		}
		out["staleByChapter"] = staleMap
		out["fingerprintByChapter"] = fpMap
	}
	c.JSON(consts.StatusOK, out)
}

type allocateScenesReq struct {
	ChapterID    string `json:"chapterId"`
	Mode         string `json:"mode"` // equal | tension
	ChapterWords *int   `json:"chapterWords"`
}

// AllocateScenes POST /works/:id/scenes/allocate — 按章字数写回各场 targetWords
func (a *API) AllocateScenes(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req allocateScenesReq
	if err := c.BindAndValidate(&req); err != nil || strings.TrimSpace(req.ChapterID) == "" {
		httperr.BadRequest(c, "需要 chapterId")
		return
	}
	rows := a.listSceneUnits(work.ID, req.ChapterID)
	if len(rows) == 0 {
		httperr.BadRequest(c, "本章尚无场景")
		return
	}
	w := WordsPerChapter(work)
	if req.ChapterWords != nil && *req.ChapterWords > 0 {
		w = *req.ChapterWords
	}
	if w <= 0 {
		w = 3000
	}
	mode := req.Mode
	if mode == "" {
		mode = "tension"
	}
	words := allocateSceneWords(rows, w, mode)
	now := time.Now()
	names := a.charNameMap(work.ID)
	items := make([]sceneView, 0, len(rows))
	for i := range rows {
		rows[i].TargetWords = words[i]
		rows[i].UpdatedAt = now
		_ = a.DB.Model(&rows[i]).Updates(map[string]any{"target_words": words[i], "updated_at": now}).Error
		items = append(items, viewScene(rows[i], names))
	}
	c.JSON(consts.StatusOK, map[string]any{
		"items": items, "chapterWords": w, "mode": mode, "fingerprint": scenesFingerprint(rows),
	})
}

// DismissSceneStale POST /works/:id/scenes/ack-stale — 忽略「场景已变」，把正文指纹对齐到当前场景链
func (a *API) AckSceneStale(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		ChapterID string `json:"chapterId"`
	}
	if err := c.BindAndValidate(&req); err != nil || strings.TrimSpace(req.ChapterID) == "" {
		httperr.BadRequest(c, "需要 chapterId")
		return
	}
	var ch model.Chapter
	if a.DB.First(&ch, "id = ? AND work_id = ?", req.ChapterID, work.ID).Error != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	rows := a.listSceneUnits(work.ID, req.ChapterID)
	ch.ScenesFingerprint = scenesFingerprint(rows)
	ch.UpdatedAt = time.Now()
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, err.Error())
		return
	}
	c.JSON(consts.StatusOK, map[string]any{"ok": true, "fingerprint": ch.ScenesFingerprint, "stale": false})
}

type upsertSceneReq struct {
	ID          string   `json:"id"`
	ChapterID   string   `json:"chapterId"`
	Ord         *int     `json:"ord"`
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
	Beat        string   `json:"beat"`
	Tension     *int     `json:"tension"`
	Tags        []string `json:"tags"`
	CastIds     []string `json:"castIds"`
	PlaceNames  []string `json:"placeNames"`
	TargetWords *int     `json:"targetWords"`
	Status      string   `json:"status"`
}

// UpsertScene POST /works/:id/scenes
func (a *API) UpsertScene(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req upsertSceneReq
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "参数错误")
		return
	}
	req.ChapterID = strings.TrimSpace(req.ChapterID)
	req.Title = strings.TrimSpace(req.Title)
	if req.ChapterID == "" {
		httperr.BadRequest(c, "需要 chapterId")
		return
	}
	var ch model.Chapter
	if a.DB.First(&ch, "id = ? AND work_id = ?", req.ChapterID, work.ID).Error != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	now := time.Now()
	var row model.SceneUnit
	creating := req.ID == ""
	if !creating {
		if a.DB.First(&row, "id = ? AND work_id = ?", req.ID, work.ID).Error != nil {
			httperr.NotFound(c, "场景不存在")
			return
		}
		newStatus := normalizeSceneStatus(req.Status)
		if row.Status == "locked" && newStatus != "draft" && newStatus != "ready" {
			c.JSON(consts.StatusConflict, map[string]any{
				"error": "场景已锁定，请先解锁再改", "code": "SCENE_LOCKED",
			})
			return
		}
	} else {
		row.ID = id.New()
		row.WorkID = work.ID
		row.ChapterID = req.ChapterID
		row.CreatedAt = now
		row.Status = "draft"
		var maxOrd int
		a.DB.Model(&model.SceneUnit{}).Where("work_id = ? AND chapter_id = ?", work.ID, req.ChapterID).
			Select("coalesce(max(ord), -1)").Scan(&maxOrd)
		row.Ord = maxOrd + 1
	}

	if req.Title != "" {
		row.Title = clipRunes(req.Title, 20)
	} else if creating {
		row.Title = "未命名场景"
	}
	row.Summary = strings.TrimSpace(req.Summary)
	row.Beat = strings.TrimSpace(req.Beat)
	if req.Tension != nil {
		row.Tension = clampTension(*req.Tension)
	}
	if req.Tags != nil {
		row.TagsJSON = encodeStringSlice(req.Tags)
	} else if row.TagsJSON == "" {
		row.TagsJSON = "[]"
	}
	if req.CastIds != nil {
		row.CastJSON = encodeStringSlice(req.CastIds)
	} else if row.CastJSON == "" {
		row.CastJSON = "[]"
	}
	if req.PlaceNames != nil {
		row.PlacesJSON = encodeStringSlice(req.PlaceNames)
	} else if row.PlacesJSON == "" {
		row.PlacesJSON = "[]"
	}
	if req.TargetWords != nil {
		tw := *req.TargetWords
		if tw < 0 {
			tw = 0
		}
		row.TargetWords = tw
	}
	if req.Ord != nil && *req.Ord >= 0 {
		row.Ord = *req.Ord
	}
	if st := normalizeSceneStatus(req.Status); st != "" {
		row.Status = st
	} else if row.Status == "" {
		row.Status = "draft"
	}
	row.ChapterID = req.ChapterID
	row.WorkID = work.ID
	row.UpdatedAt = now
	if err := a.DB.Save(&row).Error; err != nil {
		httperr.Internal(c, err.Error())
		return
	}
	c.JSON(consts.StatusOK, viewScene(row, a.charNameMap(work.ID)))
}

type reorderScenesReq struct {
	ChapterID string   `json:"chapterId"`
	IDs       []string `json:"ids"`
}

// ReorderScenes POST /works/:id/scenes/reorder
func (a *API) ReorderScenes(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req reorderScenesReq
	if err := c.BindAndValidate(&req); err != nil || strings.TrimSpace(req.ChapterID) == "" || len(req.IDs) == 0 {
		httperr.BadRequest(c, "需要 chapterId 与 ids")
		return
	}
	now := time.Now()
	for i, sid := range req.IDs {
		sid = strings.TrimSpace(sid)
		if sid == "" {
			continue
		}
		_ = a.DB.Model(&model.SceneUnit{}).
			Where("id = ? AND work_id = ? AND chapter_id = ?", sid, work.ID, req.ChapterID).
			Updates(map[string]any{"ord": i, "updated_at": now}).Error
	}
	rows := a.listSceneUnits(work.ID, req.ChapterID)
	names := a.charNameMap(work.ID)
	items := make([]sceneView, 0, len(rows))
	for _, s := range rows {
		items = append(items, viewScene(s, names))
	}
	c.JSON(consts.StatusOK, map[string]any{"items": items})
}

// DeleteScene DELETE /scenes/:id
func (a *API) DeleteScene(ctx context.Context, c *app.RequestContext) {
	sid := c.Param("id")
	var row model.SceneUnit
	if a.DB.First(&row, "id = ?", sid).Error != nil {
		httperr.NotFound(c, "场景不存在")
		return
	}
	if row.Status == "locked" {
		c.JSON(consts.StatusConflict, map[string]any{"error": "场景已锁定", "code": "SCENE_LOCKED"})
		return
	}
	if err := a.DB.Delete(&row).Error; err != nil {
		httperr.Internal(c, err.Error())
		return
	}
	var rest []model.SceneUnit
	_ = a.DB.Where("work_id = ? AND chapter_id = ?", row.WorkID, row.ChapterID).Order("ord asc").Find(&rest).Error
	now := time.Now()
	for i := range rest {
		if rest[i].Ord != i {
			_ = a.DB.Model(&rest[i]).Updates(map[string]any{"ord": i, "updated_at": now}).Error
		}
	}
	c.JSON(consts.StatusOK, map[string]any{"ok": true, "id": sid})
}

func clampTension(n int) int {
	if n < 0 {
		return 0
	}
	if n > 5 {
		return 5
	}
	return n
}

func normalizeSceneStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "draft", "ready", "locked":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return ""
	}
}

func clipRunes(s string, n int) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) <= n {
		return string(rs)
	}
	return string(rs[:n])
}
