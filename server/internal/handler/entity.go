package handler

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/frozen"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

func (a *API) CreateCharacter(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		Name         string `json:"name"`
		Role         string `json:"role"`
		Bio          string `json:"bio"`
		FrozenJSON   string `json:"frozenJson"`
		PortraitHint string `json:"portraitHint"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		httperr.BadRequest(c, "请填写角色名")
		return
	}
	if strings.TrimSpace(req.FrozenJSON) == "" {
		req.FrozenJSON = "[]"
	}
	now := time.Now()
	ch := model.Character{
		ID: id.New(), WorkID: work.ID, Name: req.Name, Role: strings.TrimSpace(req.Role),
		Bio: req.Bio, FrozenJSON: req.FrozenJSON, PortraitHint: strings.TrimSpace(req.PortraitHint),
		Source: "author", Status: "pinned", AliasesJSON: "[]",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := a.DB.Create(&ch).Error; err != nil {
		httperr.Internal(c, "创建角色失败")
		return
	}
	c.JSON(consts.StatusCreated, ch)
}

func (a *API) UpdateCharacter(ctx context.Context, c *app.RequestContext) {
	var ch model.Character
	if err := a.DB.First(&ch, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "角色不存在")
		return
	}
	var req struct {
		Name         *string `json:"name"`
		Role         *string `json:"role"`
		Bio          *string `json:"bio"`
		FrozenJSON   *string `json:"frozenJson"`
		PortraitHint *string `json:"portraitHint"`
		NeedsReview  *bool   `json:"needsReview"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	lock := frozen.Parse(ch.FrozenJSON)
	if req.FrozenJSON != nil {
		next := frozen.Parse(*req.FrozenJSON)
		for _, k := range []string{frozen.Name, frozen.Role, frozen.Bio} {
			if !next.Locked(k) {
				lock.Fields[k] = false
			}
		}
		ch.FrozenJSON = *req.FrozenJSON
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			httperr.BadRequest(c, "角色名不能为空")
			return
		}
		if lock.Locked(frozen.Name) && name != ch.Name {
			httperr.Code(c, consts.StatusConflict, httperr.SettingFrozen)
			return
		}
		ch.Name = name
	}
	if req.Role != nil {
		role := strings.TrimSpace(*req.Role)
		if lock.Locked(frozen.Role) && role != ch.Role {
			httperr.Code(c, consts.StatusConflict, httperr.SettingFrozen)
			return
		}
		ch.Role = role
	}
	if req.Bio != nil {
		if lock.Locked(frozen.Bio) && *req.Bio != ch.Bio {
			httperr.Code(c, consts.StatusConflict, httperr.SettingFrozen)
			return
		}
		ch.Bio = *req.Bio
	}
	if req.PortraitHint != nil {
		ch.PortraitHint = strings.TrimSpace(*req.PortraitHint)
	}
	if req.NeedsReview != nil {
		ch.NeedsReview = *req.NeedsReview
	}
	ch.UpdatedAt = time.Now()
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "保存角色失败")
		return
	}
	c.JSON(consts.StatusOK, ch)
}

func (a *API) CreateRelation(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		FromID string `json:"fromId"`
		ToID   string `json:"toId"`
		Kind   string `json:"kind"`
		Note   string `json:"note"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	if req.FromID == "" || req.ToID == "" || strings.TrimSpace(req.Kind) == "" {
		httperr.BadRequest(c, "需要起点、终点与关系类型")
		return
	}
	var n int64
	a.DB.Model(&model.Character{}).Where("work_id = ? AND id IN ?", work.ID, []string{req.FromID, req.ToID}).Count(&n)
	if n != 2 {
		httperr.BadRequest(c, "关系两端必须是本作品角色")
		return
	}
	now := time.Now()
	rel := model.Relation{
		ID: id.New(), WorkID: work.ID, FromID: req.FromID, ToID: req.ToID,
		Kind: strings.TrimSpace(req.Kind), Note: req.Note, CreatedAt: now, UpdatedAt: now,
	}
	if err := a.DB.Create(&rel).Error; err != nil {
		httperr.Internal(c, "创建关系失败")
		return
	}
	c.JSON(consts.StatusCreated, rel)
}

func (a *API) PutCanvas(ctx context.Context, c *app.RequestContext) {
	var page model.Page
	if err := a.DB.First(&page, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "页面不存在")
		return
	}
	var doc canvasDoc
	if err := c.BindAndValidate(&doc); err != nil {
		httperr.BadRequest(c, "画布数据无效")
		return
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		httperr.BadRequest(c, "画布数据无效")
		return
	}
	page.CanvasJSON = string(raw)
	page.UpdatedAt = time.Now()
	if err := a.DB.Save(&page).Error; err != nil {
		httperr.Internal(c, "保存画布失败")
		return
	}
	c.JSON(consts.StatusOK, map[string]any{"ok": true})
}

func (a *API) CreatePage(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		Title string `json:"title"`
		Kind  string `json:"kind"`
	}
	_ = c.BindAndValidate(&req)
	title := strings.TrimSpace(req.Title)
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = "relation"
	}
	var maxSort int
	a.DB.Model(&model.Page{}).Where("work_id = ?", work.ID).Select("COALESCE(MAX(sort),-1)").Scan(&maxSort)
	if title == "" {
		title = "关系 " + formatInt(maxSort+2)
	}
	now := time.Now()
	page := model.Page{
		ID: id.New(), WorkID: work.ID, Title: title, Kind: kind, Sort: maxSort + 1,
		CanvasJSON: emptyCanvas(), CreatedAt: now, UpdatedAt: now,
	}
	if err := a.DB.Create(&page).Error; err != nil {
		httperr.Internal(c, "创建画布页失败")
		return
	}
	c.JSON(consts.StatusCreated, page)
}

func (a *API) CreateChapter(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	_ = c.BindAndValidate(&req)
	title := strings.TrimSpace(req.Title)
	var maxIdx int
	a.DB.Model(&model.Chapter{}).Where("work_id = ?", work.ID).Select("COALESCE(MAX(idx),0)").Scan(&maxIdx)
	if title == "" {
		title = "第" + formatInt(maxIdx+1) + "章"
	}
	now := time.Now()
	ch := model.Chapter{
		ID: id.New(), WorkID: work.ID, Idx: maxIdx + 1, Title: title, Status: "draft",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := a.DB.Create(&ch).Error; err != nil {
		httperr.Internal(c, "创建章节失败")
		return
	}
	c.JSON(consts.StatusCreated, ch)
}

func (a *API) UpdateChapter(ctx context.Context, c *app.RequestContext) {
	var ch model.Chapter
	if err := a.DB.First(&ch, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	var req struct {
		ExpectedBody *string `json:"expectedBody"`
		Title        *string `json:"title"`
		Body         *string `json:"body"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t != "" {
			ch.Title = t
		}
	}
	if req.Body != nil {
		if ch.Status == "confirmed" {
			httperr.Code(c, consts.StatusConflict, httperr.ChapterConfirmed)
			return
		}
		ch.Body = *req.Body
	}
	ch.UpdatedAt = time.Now()
	if req.ExpectedBody != nil && req.Body != nil {
		result := a.DB.Model(&model.Chapter{}).Where("id=? AND status <> ? AND coalesce(body,'')=?", ch.ID, "confirmed", *req.ExpectedBody).Updates(map[string]any{"body": ch.Body, "updated_at": ch.UpdatedAt})
		if result.Error != nil {
			httperr.Internal(c, "保存草稿失败")
			return
		}
		if result.RowsAffected != 1 {
			httperr.Write(c, 409, "BODY_CHANGED", "正文已变化，请保留当前草稿，核对最新版本")
			return
		}
	} else if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "保存章节失败")
		return
	}
	if req.Body != nil {
		a.harvestFromChapter(ch, "edit")
	}
	c.JSON(consts.StatusOK, ch)
}

func formatInt(n int) string {
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
