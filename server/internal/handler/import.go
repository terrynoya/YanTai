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
	"noveleditor/server/internal/split"
)

const importBatch = 8

type importJobView struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Step       string `json:"step"`
	DoneParts  int    `json:"doneParts"`
	TotalParts int    `json:"totalParts"`
	NameCount  int    `json:"nameCount"`
	Heuristic  bool   `json:"heuristic"`
	Note       string `json:"note"`
	Error      string `json:"error,omitempty"`
}

func viewJob(j model.ImportJob) importJobView {
	return importJobView{
		ID: j.ID, Status: j.Status, Step: j.Step,
		DoneParts: j.DoneParts, TotalParts: j.TotalParts,
		NameCount: j.NameCount, Heuristic: j.Heuristic,
		Note: j.Note, Error: j.Err,
	}
}

func (a *API) ImportWork(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		JobID        string `json:"jobId"`
		Text         string `json:"text"`
		CopyrightAck bool   `json:"copyrightAck"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	var job model.ImportJob
	if strings.TrimSpace(req.JobID) != "" {
		if err := a.DB.First(&job, "id = ? AND work_id = ?", req.JobID, work.ID).Error; err != nil {
			httperr.NotFound(c, "导入任务不存在")
			return
		}
	} else {
		req.Text = strings.TrimSpace(req.Text)
		if !req.CopyrightAck {
			httperr.Code(c, consts.StatusBadRequest, httperr.CopyrightRequired)
			return
		}
		if utf8.RuneCountInString(req.Text) < 20 {
			httperr.BadRequest(c, "正文过短，无法切章")
			return
		}
		job = model.ImportJob{
			ID: id.New(), WorkID: work.ID, Status: "pending", Step: "split",
			Text: req.Text, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		if err := a.DB.Create(&job).Error; err != nil {
			httperr.Internal(c, "创建导入任务失败")
			return
		}
	}
	if err := a.advanceImport(&job); err != nil {
		job.Status = "failed"
		job.Err = err.Error()
		job.UpdatedAt = time.Now()
		_ = a.DB.Save(&job).Error
		if err == errImportEmpty {
			httperr.BadRequest(c, err.Error())
			return
		}
		httperr.Internal(c, "导入失败")
		return
	}
	c.JSON(consts.StatusOK, viewJob(job))
}

func (a *API) advanceImport(job *model.ImportJob) error {
	now := time.Now()
	if job.Status == "done" {
		return nil
	}
	job.Status = "pending"
	if job.Step == "" || job.Step == "split" {
		parts := split.Split(job.Text)
		if len(parts) == 0 {
			return errImportEmpty
		}
		raw, err := json.Marshal(parts)
		if err != nil {
			return err
		}
		job.PartsJSON = string(raw)
		job.TotalParts = len(parts)
		job.Heuristic = false
		for _, p := range parts {
			if p.Heuristic {
				job.Heuristic = true
				break
			}
		}
		job.Step = "chapters"
		job.DoneParts = 0
		if err := a.prepareStartIdx(job); err != nil {
			return err
		}
		job.UpdatedAt = now
		if err := a.DB.Save(job).Error; err != nil {
			return err
		}
	}
	var parts []split.Part
	if err := json.Unmarshal([]byte(job.PartsJSON), &parts); err != nil {
		return err
	}
	chapterIDs := parseIDList(job.ChapterIDsJSON)
	if job.Step == "chapters" {
		end := job.DoneParts + importBatch
		if end > len(parts) {
			end = len(parts)
		}
		for i := job.DoneParts; i < end; i++ {
			p := parts[i]
			src := "import"
			if p.Heuristic {
				src = "heuristic"
			}
			ch := model.Chapter{
				ID: id.New(), WorkID: job.WorkID, Idx: job.StartIdx + i, Title: p.Title,
				Status: "draft", Body: p.Body, Source: src, NeedsSplit: p.Heuristic,
				CreatedAt: now, UpdatedAt: now,
			}
			if err := a.DB.Create(&ch).Error; err != nil {
				return err
			}
			chapterIDs = append(chapterIDs, ch.ID)
		}
		job.ChapterIDsJSON = mustJSON(chapterIDs)
		job.DoneParts = end
		job.UpdatedAt = now
		if job.DoneParts < job.TotalParts {
			job.Note = "已切章 " + itoa(job.DoneParts) + "/" + itoa(job.TotalParts) + "，可继续导入"
			return a.DB.Save(job).Error
		}
		job.Step = "names"
		if err := a.DB.Save(job).Error; err != nil {
			return err
		}
	}
	if job.Step == "names" {
		var existing []model.Character
		a.DB.Where("work_id = ?", job.WorkID).Find(&existing)
		existNames := make([]string, 0, len(existing))
		for _, ch := range existing {
			existNames = append(existNames, ch.Name)
		}
		hits := names.Extract(job.Text, existNames, 40)
		var created []string
		for _, hit := range hits {
			chrc := model.Character{
				ID: id.New(), WorkID: job.WorkID, Name: hit.Name, Role: "导入待校对",
				Bio: "从正文对话抽取，尚未校对。", FrozenJSON: "[]", Source: "import",
				Status: "pending", NeedsReview: true, AliasesJSON: "[]",
				CreatedAt: now, UpdatedAt: now,
			}
			if err := a.DB.Create(&chrc).Error; err != nil {
				return err
			}
			created = append(created, chrc.ID)
		}
		job.CharIDsJSON = mustJSON(created)
		job.NameCount = len(created)
		job.Step = "index"
		job.UpdatedAt = now
		if err := a.DB.Save(job).Error; err != nil {
			return err
		}
	}
	if job.Step == "index" {
		var chars []model.Character
		a.DB.Where("work_id = ?", job.WorkID).Find(&chars)
		for _, cid := range parseIDList(job.ChapterIDsJSON) {
			var ch model.Chapter
			if err := a.DB.First(&ch, "id = ?", cid).Error; err != nil {
				continue
			}
			a.indexAppearancesWith(ch, chars)
		}
		job.Step = "canvas"
		job.UpdatedAt = now
		if err := a.DB.Save(job).Error; err != nil {
			return err
		}
	}
	if job.Step == "canvas" {
		var created []model.Character
		ids := parseIDList(job.CharIDsJSON)
		if len(ids) > 0 {
			a.DB.Where("id IN ?", ids).Find(&created)
		}
		a.placeOnCanvas(job.WorkID, created)
		job.Step = "done"
		job.Status = "done"
		note := "关系未自动写入画布。导入角色需校对后才视为作者事实。"
		if job.Heuristic {
			note = "未识别到章标题，已按长度切分（待人工分章）。" + note
		}
		job.Note = "已切 " + itoa(job.TotalParts) + " 章，抽取 " + itoa(job.NameCount) + " 个待校对角色。" + note
		job.UpdatedAt = now
		_ = a.DB.Model(&model.Work{}).Where("id = ?", job.WorkID).Update("updated_at", now).Error
		return a.DB.Save(job).Error
	}
	return a.DB.Save(job).Error
}

var errImportEmpty = errStr("未能切出任何章节")

type errStr string

func (e errStr) Error() string { return string(e) }

func (a *API) prepareStartIdx(job *model.ImportJob) error {
	var old []model.Chapter
	if err := a.DB.Where("work_id = ?", job.WorkID).Order("idx asc").Find(&old).Error; err != nil {
		return err
	}
	replaceEmpty := true
	for _, ch := range old {
		if strings.TrimSpace(ch.Body) != "" || ch.Status == "confirmed" {
			replaceEmpty = false
			break
		}
	}
	if replaceEmpty && len(old) > 0 {
		ids := make([]string, 0, len(old))
		for _, ch := range old {
			ids = append(ids, ch.ID)
		}
		if err := a.DB.Where("id IN ?", ids).Delete(&model.Chapter{}).Error; err != nil {
			return err
		}
		job.StartIdx = 1
		return nil
	}
	if len(old) > 0 {
		job.StartIdx = old[len(old)-1].Idx + 1
	} else {
		job.StartIdx = 1
	}
	return nil
}

func parseIDList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func (a *API) indexAppearancesWith(ch model.Chapter, chars []model.Character) {
	a.DB.Where("chapter_id = ?", ch.ID).Delete(&model.Appearance{})
	for _, chrc := range chars {
		labels := names.Labels(chrc.Name, chrc.AliasesJSON)
		n := names.CountAny(ch.Body, labels)
		if n <= 0 {
			continue
		}
		a.DB.Create(&model.Appearance{
			ID: id.New(), WorkID: ch.WorkID, ChapterID: ch.ID, CharacterID: chrc.ID,
			Count: n, Offset: names.FirstRuneOffset(ch.Body, labels),
		})
	}
}

func (a *API) placeOnCanvas(workID string, chars []model.Character) {
	if len(chars) == 0 {
		return
	}
	var page model.Page
	if err := a.DB.Where("work_id = ? AND kind = ?", workID, "relation").Order("sort asc").First(&page).Error; err != nil {
		return
	}
	doc := parseCanvas(page.CanvasJSON)
	have := map[string]bool{}
	for _, n := range doc.Nodes {
		have[n.EntityID] = true
	}
	base := len(doc.Nodes)
	for i, ch := range chars {
		if have[ch.ID] {
			continue
		}
		doc.Nodes = append(doc.Nodes, canvasNode{
			ID: "n-" + ch.ID, EntityID: ch.ID, Kind: "character",
			X: float64(80 + ((base+i)%5)*200),
			Y: float64(80 + ((base+i)/5)*180),
		})
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return
	}
	page.CanvasJSON = string(raw)
	page.UpdatedAt = time.Now()
	_ = a.DB.Save(&page).Error
}

func (a *API) latestImportJob(workID string) *model.ImportJob {
	var job model.ImportJob
	if err := a.DB.Where("work_id = ? AND status <> ?", workID, "done").Order("created_at desc").First(&job).Error; err != nil {
		return nil
	}
	return &job
}
