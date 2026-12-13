package handler

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

const leaseTTL = 5 * time.Minute

var errLeaseStolen = errors.New("lease stolen")
var errBindChanged = errors.New("bind changed")

func (a *API) TakeLease(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		LeaseID string `json:"leaseId"`
		Force   bool   `json:"force"`
	}
	_ = c.BindAndValidate(&req)
	now := time.Now()
	var row model.WorkLease
	found := a.DB.First(&row, "work_id = ?", work.ID).Error == nil
	alive := found && row.Until.After(now)

	if req.Force || !alive {
		row = model.WorkLease{WorkID: work.ID, LeaseID: id.New(), Until: now.Add(leaseTTL)}
		if err := a.DB.Save(&row).Error; err != nil {
			httperr.Internal(c, "领取会话失败")
			return
		}
		c.JSON(consts.StatusOK, map[string]any{"leaseId": row.LeaseID, "until": row.Until, "stolen": alive})
		return
	}
	if strings.TrimSpace(req.LeaseID) == row.LeaseID {
		row.Until = now.Add(leaseTTL)
		if err := a.DB.Save(&row).Error; err != nil {
			httperr.Internal(c, "续约失败")
			return
		}
		c.JSON(consts.StatusOK, map[string]any{"leaseId": row.LeaseID, "until": row.Until, "stolen": false})
		return
	}
	httperr.Code(c, consts.StatusConflict, httperr.LeaseTaken)
}

func (a *API) leaseValid(workID, leaseID string) bool {
	if workID == "" || strings.TrimSpace(leaseID) == "" {
		return false
	}
	var row model.WorkLease
	if err := a.DB.First(&row, "work_id = ?", workID).Error; err != nil {
		return false
	}
	return row.LeaseID == leaseID && row.Until.After(time.Now())
}

func (a *API) resolveWorkID(c *app.RequestContext) string {
	path := string(c.Path())
	param := c.Param("id")
	switch {
	case strings.Contains(path, "/agent/drafts/"):
		var d model.GenerationDraft
		if a.DB.First(&d, "id = ?", param).Error == nil {
			return d.WorkID
		}
	case strings.Contains(path, "/agent/threads/"):
		var th model.AgentThread
		if a.DB.First(&th, "id = ?", param).Error == nil {
			return th.WorkID
		}
	case strings.Contains(path, "/characters/"):
		var ch model.Character
		if a.DB.First(&ch, "id = ?", param).Error == nil {
			return ch.WorkID
		}
	case strings.Contains(path, "/chapters/"):
		var ch model.Chapter
		if a.DB.First(&ch, "id = ?", param).Error == nil {
			return ch.WorkID
		}
	case strings.Contains(path, "/pages/"):
		var p model.Page
		if a.DB.First(&p, "id = ?", param).Error == nil {
			return p.WorkID
		}
	case strings.Contains(path, "/proposals/"):
		var p model.PendingProposal
		if a.DB.First(&p, "id = ?", param).Error == nil {
			return p.WorkID
		}
	case strings.Contains(path, "/threads/"):
		var th model.NarrativeThread
		if a.DB.First(&th, "id = ?", param).Error == nil {
			return th.WorkID
		}
	case strings.Contains(path, "/snapshots/"):
		var snap model.WorkSnapshot
		if a.DB.First(&snap, "id = ?", param).Error == nil {
			return snap.WorkID
		}
	case strings.Contains(path, "/works/"):
		return param
	}
	return ""
}

func (a *API) LeaseGuard() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		method := string(c.Method())
		if method == "GET" || method == "OPTIONS" {
			c.Next(ctx)
			return
		}
		path := string(c.Path())
		if path == "/api/v1/works" || path == "/api/v1/agent/threads" || strings.HasSuffix(path, "/lease") {
			c.Next(ctx)
			return
		}
		if !strings.HasPrefix(path, "/api/v1/") {
			c.Next(ctx)
			return
		}
		workID := a.resolveWorkID(c)
		if workID == "" {
			c.Next(ctx)
			return
		}
		leaseID := string(c.GetHeader("X-Lease-Id"))
		if a.leaseValid(workID, leaseID) {
			c.Next(ctx)
			return
		}
		httperr.Code(c, consts.StatusConflict, httperr.LeaseExpired)
		c.Abort()
	}
}
