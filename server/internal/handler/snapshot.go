package handler

import (
	"context"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

func (a *API) ListSnapshots(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var list []model.WorkSnapshot
	a.DB.Where("work_id = ?", work.ID).Order("created_at desc").Find(&list)
	c.JSON(consts.StatusOK, map[string]any{"items": list})
}

func (a *API) CreateSnapshot(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		Label string `json:"label"`
		Note  string `json:"note"`
	}
	_ = c.BindAndValidate(&req)
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = time.Now().Format("保存点 01-02 15:04")
	}
	var chapters []model.Chapter
	a.DB.Where("work_id = ?", work.ID).Order("idx asc").Find(&chapters)
	now := time.Now()
	snap := model.WorkSnapshot{
		ID: id.New(), WorkID: work.ID, Label: label, Note: strings.TrimSpace(req.Note), CreatedAt: now,
	}
	if err := a.DB.Create(&snap).Error; err != nil {
		httperr.Internal(c, "创建保存点失败")
		return
	}
	for _, ch := range chapters {
		_ = a.DB.Create(&model.WorkSnapshotChapter{
			ID: id.New(), SnapshotID: snap.ID, ChapterID: ch.ID,
			Idx: ch.Idx, Title: ch.Title, Status: ch.Status, Body: ch.Body,
		}).Error
	}
	c.JSON(consts.StatusCreated, snap)
}

func (a *API) RestoreSnapshot(ctx context.Context, c *app.RequestContext) {
	var snap model.WorkSnapshot
	if err := a.DB.First(&snap, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "保存点不存在")
		return
	}
	var rows []model.WorkSnapshotChapter
	a.DB.Where("snapshot_id = ?", snap.ID).Order("idx asc").Find(&rows)
	if len(rows) == 0 {
		httperr.BadRequest(c, "保存点没有章节内容")
		return
	}
	restored := 0
	skipped := 0
	for _, row := range rows {
		var ch model.Chapter
		if a.DB.First(&ch, "id = ? AND work_id = ?", row.ChapterID, snap.WorkID).Error != nil {
			skipped++
			continue
		}
		if ch.Status == "confirmed" {
			skipped++
			continue
		}
		_ = a.snapshot(ch, "before-work-restore")
		ch.Body = row.Body
		if strings.TrimSpace(row.Title) != "" {
			ch.Title = row.Title
		}
		ch.UpdatedAt = time.Now()
		if a.DB.Save(&ch).Error == nil {
			restored++
			a.harvestFromChapter(ch, "restore")
		}
	}
	c.JSON(consts.StatusOK, map[string]any{
		"ok": true, "restored": restored, "skipped": skipped,
		"note": "已确认章被跳过，须先重开修改再恢复保存点正文。",
	})
}
