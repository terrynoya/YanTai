package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/model"
	"strings"
	"time"
)

func revisionError(c *app.RequestContext, err error) {
	switch {
	case errors.Is(err, errLeaseStolen), errors.Is(err, errPreviewChanged), errors.Is(err, errPreviewExpired), errors.Is(err, gorm.ErrRecordNotFound):
		canvasRelationError(c, err)
	case strings.Contains(err.Error(), "已确认章节"), strings.Contains(err.Error(), "已锁定"):
		httperr.Conflict(c, err.Error())
	case errors.Is(err, errRevisionConflict), strings.Contains(err.Error(), "SQLITE_BUSY"):
		httperr.Conflict(c, errRevisionConflict.Error())
	case strings.Contains(err.Error(), "SQL"), strings.Contains(err.Error(), "constraint"):
		httperr.Internal(c, "画布事务失败，请核对收据")
	default:
		httperr.Write(c, 422, "INVALID_REVISION", err.Error())
	}
}
func (a *API) revisionPreviewHTTP(ctx context.Context, c *app.RequestContext) {
	var in revisionInput
	if json.Unmarshal(c.Request.Body(), &in) != nil {
		httperr.BadRequest(c, "请指定目标场景")
		return
	}
	v, err := a.previewRevision(ctx, c.Param("id"), string(c.GetHeader("X-Lease-Id")), in)
	if err != nil {
		revisionError(c, err)
		return
	}
	c.JSON(200, v)
}
func (a *API) CanvasRevisionCommit(_ context.Context, c *app.RequestContext) {
	var in revisionCommit
	decoder := json.NewDecoder(strings.NewReader(string(c.Request.Body())))
	decoder.DisallowUnknownFields()
	if !json.Valid(c.Request.Body()) || decoder.Decode(&in) != nil || c.Param("change") != "" && (in.Preview != "" || len(in.Selected)+len(in.Keep) > 0) {
		httperr.BadRequest(c, "只能提交预览凭据和选择项")
		return
	}
	r, err := a.commitRevision(c.Param("id"), string(c.GetHeader("X-Lease-Id")), in, c.Param("change"))
	if err != nil {
		revisionError(c, err)
		return
	}
	c.JSON(200, r)
}
func (a *API) RevisionStatus(_ context.Context, c *app.RequestContext) {
	w, lease := c.Param("id"), string(c.GetHeader("X-Lease-Id"))
	data := map[string]any{}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := relationLease(tx, w, lease); err != nil {
			return err
		}
		if request := c.Query("requestId"); request != "" {
			var row model.CanvasChange
			if err := tx.First(&row, "work_id=? AND request_id=? AND kind IN ?", w, request, []string{"revise_scene", "undo_scene"}).Error; err != nil {
				return err
			}
			var receipt revisionReceipt
			if err := json.Unmarshal([]byte(row.TargetIDs), &receipt); err != nil {
				return err
			}
			data["receipt"] = receipt
			return nil
		}
		in := revisionInput{Chapter: c.Query("chapterId"), Scene: c.Query("sceneId"), Through: c.Query("throughChapterId")}
		st, err := inspectRevision(tx, w, in)
		if err != nil {
			return err
		}
		data["context"] = st.view
		var previews []model.CanvasPreview
		if err = tx.Where("work_id=? AND scene_id=? AND owner=? AND status='open' AND expires_at>?", w, in.Scene, digest(lease), time.Now()).Order("created_at DESC").Limit(10).Find(&previews).Error; err != nil {
			return err
		}
		for _, row := range previews {
			var v revisionView
			if json.Unmarshal([]byte(row.Payload), &v) != nil || v.Input.Through != in.Through || v.Input.Chapter != in.Chapter || len(v.Items) == 0 {
				continue
			}
			if in.Through != "" && st.version != row.BaseVersions {
				continue
			}
			v.Stale = v.Stale || st.version != row.BaseVersions
			data["preview"] = v
			break
		}
		reviews := []model.CanvasReview{}
		if err = tx.Where("work_id=? AND source_key=? AND decision<>'undone'", w, in.Scene).Order("created_at desc").Find(&reviews).Error; err != nil {
			return err
		}
		visible := []model.CanvasReview{}
		seen := map[string]bool{}
		for _, r := range reviews {
			if seen[r.TargetKey] {
				continue
			}
			if r.SourceVersion != digest(st.target) || r.TargetVersion != reviewVersion(st, r.TargetKey) {
				if in.Through != "" {
					continue
				}
				r.Decision = "pending"
			}
			if in.Through != "" {
				ok := false
				for _, i := range st.view.Impacts {
					if i.Key == r.TargetKey {
						ok = true
					}
				}
				if !ok {
					continue
				}
			}
			seen[r.TargetKey] = true
			visible = append(visible, r)
		}
		data["reviews"] = visible
		var changes []model.CanvasChange
		if err = tx.Where("work_id=? AND kind='revise_scene' AND json_extract(target_ids,'$.sceneId')=?", w, in.Scene).Order("created_at desc").Limit(1).Find(&changes).Error; err != nil {
			return err
		}
		if len(changes) > 0 {
			last := changes[0]
			var n int64
			if err = tx.Model(&model.CanvasChange{}).Where("work_id=? AND kind='undo_scene' AND before=?", w, last.ID).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				data["undoId"] = last.ID
				data["conflict"] = last.ResultVersions != st.version
				if last.ResultVersions != st.version {
					var prev revisionInverse
					if json.Unmarshal([]byte(last.Before), &prev) == nil && prev.Through == in.Through {
						data["previousSummary"] = prev.AdoptedSummary
						data["previousText"] = prev.AdoptedText
						if prev.BodyVersion != "" && st.view.Original == "" {
							data["currentBody"] = st.book.Chapter.Body
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		revisionError(c, err)
		return
	}
	c.JSON(200, data)
}
func (a *API) DiscardRevision(_ context.Context, c *app.RequestContext) {
	w, lease := c.Param("id"), string(c.GetHeader("X-Lease-Id"))
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := relationLease(tx, w, lease); err != nil {
			return err
		}
		return exact(tx.Where("id=? AND work_id=? AND owner=? AND status='open'", c.Param("preview"), w, digest(lease)).Delete(&model.CanvasPreview{}))
	})
	if err != nil {
		revisionError(c, err)
		return
	}
	c.JSON(200, map[string]bool{"discarded": true})
}
