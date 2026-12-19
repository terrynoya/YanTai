package handler

import (
	"context"
	"errors"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

// Only an unambiguous chapter number may be converted into a durable reference.
func chapterKey(db *gorm.DB, work string, idx int) string {
	if idx <= 0 {
		return ""
	}
	var ids []string
	db.Model(&model.Chapter{}).Where("work_id=? AND idx=?", work, idx).Limit(2).Pluck("id", &ids)
	if len(ids) == 1 {
		return ids[0]
	}
	return ""
}
func bindThread(db *gorm.DB, t *model.NarrativeThread) {
	if t.PlantID == "" {
		t.PlantID = chapterKey(db, t.WorkID, t.PlantedChapter)
	}
	if t.DueID == "" {
		t.DueID = chapterKey(db, t.WorkID, t.DueChapter)
	}
	if t.PlantID != "" && len(t.Points) == 0 {
		t.Points = []model.ThreadPoint{{Kind: "plant", ChapterID: t.PlantID}}
	}
}
func projectThread(t *model.NarrativeThread, indices map[string]int) {
	if n := indices[t.PlantID]; n > 0 {
		t.PlantedChapter = n
	}
	if n := indices[t.DueID]; n > 0 {
		t.DueChapter = n
	}
}
func timelineThreads(db *gorm.DB, work string, chs []model.Chapter) ([]model.NarrativeThread, error) {
	var rows []model.NarrativeThread
	if err := db.Where("work_id=?", work).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	indices := map[string]int{}
	for _, ch := range chs {
		indices[ch.ID] = ch.Idx
	}
	for i := range rows {
		projectThread(&rows[i], indices)
	}
	return rows, nil
}

func migrateThreads(db *gorm.DB) error {
	var rows []model.NarrativeThread
	if err := db.Where("coalesce(plant_id,'')='' OR coalesce(due_id,'')=''").Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		prev := digest(row)
		bindThread(db, &row)
		if prev != digest(row) {
			if err := db.Save(&row).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

type pointInput struct {
	Index     *int   `json:"index"`
	ChapterID string `json:"chapterId"`
	EventID   string `json:"eventId"`
	Note      string `json:"note"`
	By        int    `json:"by"`
	Version   *int   `json:"version"`
}

func validatePoint(db *gorm.DB, work string, p model.ThreadPoint) (int, error) {
	var chapter model.Chapter
	if p.ChapterID == "" || db.Where("work_id=? AND id=?", work, p.ChapterID).First(&chapter).Error != nil {
		return 0, errors.New("请选择本作品的章节")
	}
	if p.EventID != "" {
		var e model.Event
		if db.Where("work_id=? AND chapter_id=? AND id=?", work, p.ChapterID, p.EventID).First(&e).Error != nil || isPlan(e) {
			return 0, errors.New("请选择本章已发生的事件")
		}
	}
	return chapter.Idx, nil
}

type plantInput struct {
	Title     string `json:"title"`
	Planted   int    `json:"plantedChapter"`
	Due       int    `json:"dueChapter"`
	ChapterID string `json:"chapterId"`
	EventID   string `json:"eventId"`
	Note      string `json:"note"`
}

func preparePlant(tx *gorm.DB, workID string, req plantInput, th *model.NarrativeThread) error {
	if strings.TrimSpace(req.Title) == "" {
		return errors.New("请填写线索标题")
	}
	*th = model.NarrativeThread{ID: id.New(), WorkID: workID, Title: strings.TrimSpace(req.Title), Kind: "hook", Status: "open", PlantID: req.ChapterID, PlantedChapter: req.Planted, DueChapter: req.Due}
	bindThread(tx, th)
	p := model.ThreadPoint{Kind: "plant", ChapterID: th.PlantID, EventID: req.EventID, Note: strings.TrimSpace(req.Note)}
	idx, err := validatePoint(tx, workID, p)
	if err != nil {
		return err
	}
	if req.Due < 0 || req.Due > 0 && req.Due < idx {
		return errors.New("预计回收章不能早于埋设章")
	}
	th.PlantedChapter = idx
	th.Points = []model.ThreadPoint{p}
	return nil
}
func (a *API) CreateNarrativeThread(_ context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req plantInput
	if c.BindAndValidate(&req) != nil || strings.TrimSpace(req.Title) == "" {
		httperr.BadRequest(c, "请填写线索标题")
		return
	}
	var th model.NarrativeThread
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if err := preparePlant(tx, work.ID, req, &th); err != nil {
			return err
		}
		return tx.Create(&th).Error
	})
	if err != nil {
		httperr.BadRequest(c, err.Error())
		return
	}
	c.JSON(201, th)
}
func changeThread(tx *gorm.DB, key, op string, in pointInput) (model.NarrativeThread, error) {
	return updateThread(tx, key, op, in, false)
}
func updateThread(tx *gorm.DB, key, op string, in pointInput, preview bool) (model.NarrativeThread, error) {
	var row model.NarrativeThread
	if err := tx.Where("id=?", key).First(&row).Error; err != nil {
		return row, errors.New("线索不存在")
	}
	if in.Version != nil && *in.Version != row.Version {
		return row, timelineConflict
	}
	bindThread(tx, &row)
	var chs []model.Chapter
	if err := tx.Select("id,idx").Where("work_id=?", row.WorkID).Find(&chs).Error; err != nil {
		return row, err
	}
	idx := map[string]int{}
	for _, ch := range chs {
		idx[ch.ID] = ch.Idx
	}
	projectThread(&row, idx)
	if op != "detach" && (op == "reopen") != (row.Status == "resolved") {
		return row, errors.New("线索状态已变化，请刷新")
	}
	switch op {
	case "detach":
		if in.Index == nil || *in.Index < 0 || *in.Index >= len(row.Points) || in.Version == nil || in.EventID == "" || row.Points[*in.Index].EventID != in.EventID {
			return row, timelineConflict
		}
		row.Points[*in.Index].EventID = ""
	case "reopen":
		row.Status = "open"
		for i, p := range row.Points {
			if p.Kind == "resolve" {
				row.Points[i].Inactive = true
			}
		}
	case "defer":
		if in.By <= 0 {
			in.By = 1
		}
		if in.By > 20 {
			in.By = 20
		}
		if row.DueChapter <= 0 {
			row.DueChapter = row.PlantedChapter
		}
		row.DueChapter += in.By
		row.DueID = chapterKey(tx, row.WorkID, row.DueChapter)
	case "mention", "resolve":
		// Old callers may resolve without a chapter. Do not manufacture a recovery point.
		if in.ChapterID != "" || in.EventID != "" || op == "mention" {
			p := model.ThreadPoint{Kind: op, ChapterID: in.ChapterID, EventID: in.EventID, Note: strings.TrimSpace(in.Note)}
			n, err := validatePoint(tx, row.WorkID, p)
			if err != nil {
				return row, err
			}
			if n < row.PlantedChapter {
				return row, errors.New("节点不能早于埋设章")
			}
			for _, prior := range row.Points {
				if prior == p {
					return row, errors.New("该节点已记录")
				}
				if op == "resolve" && prior.Kind == "mention" && idx[prior.ChapterID] > n {
					return row, errors.New("回收章早于已有提及")
				}
			}
			row.Points = append(row.Points, p)
		}
		if op == "resolve" {
			row.Status = "resolved"
		}
	default:
		return row, errors.New("无效线索操作")
	}
	if preview {
		return row, nil
	}
	row.Version++
	result := tx.Model(&model.NarrativeThread{}).Where("id=? AND version=?", key, row.Version-1).Select("Status", "PlantID", "DueID", "PlantedChapter", "DueChapter", "Points", "Version").Updates(&row)
	if result.Error != nil {
		return row, result.Error
	}
	if result.RowsAffected != 1 {
		return row, timelineConflict
	}
	return row, nil
}
func (a *API) threadAction(c *app.RequestContext, op string) {
	var in pointInput
	if len(c.Request.Body()) > 0 && c.BindAndValidate(&in) != nil {
		httperr.BadRequest(c, "无效请求")
		return
	}
	var row model.NarrativeThread
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		row, err = changeThread(tx, c.Param("id"), op, in)
		return err
	})
	if errors.Is(err, timelineConflict) {
		httperr.Write(c, 409, "TIMELINE_CONFLICT", err.Error())
		return
	}
	if err != nil {
		httperr.BadRequest(c, err.Error())
		return
	}
	c.JSON(200, row)
}
func (a *API) ResolveThread(_ context.Context, c *app.RequestContext) { a.threadAction(c, "resolve") }
func (a *API) DeferThread(_ context.Context, c *app.RequestContext)   { a.threadAction(c, "defer") }
func (a *API) MentionThread(_ context.Context, c *app.RequestContext) { a.threadAction(c, "mention") }
func (a *API) ReopenThread(_ context.Context, c *app.RequestContext)  { a.threadAction(c, "reopen") }
func (a *API) DetachThreadPoint(_ context.Context, c *app.RequestContext) {
	a.threadAction(c, "detach")
}
