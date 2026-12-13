package handler

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"gorm.io/gorm"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

type workBundle struct {
	model.Work
	Pages         []model.Page      `json:"pages"`
	Chapters      []model.Chapter   `json:"chapters"`
	Characters    []model.Character `json:"characters"`
	Relations     []model.Relation  `json:"relations"`
	WordCount     int               `json:"wordCount"`
	ReviewPending int               `json:"reviewPending"`
	Appearances   []appearanceView  `json:"appearances"`
	ImportJob     *importJobView    `json:"importJob,omitempty"`
	Locations     []model.Location  `json:"locations"`
	Events        []eventView       `json:"events"`
}

type eventView struct {
	ID         string `json:"id"`
	ChapterID  string `json:"chapterId"`
	Idx        int    `json:"idx"`
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	LocationID string `json:"locationId"`
	Place      string `json:"place"`
	Source     string `json:"source"`
}

type appearanceView struct {
	CharacterID string `json:"characterId"`
	ChapterID   string `json:"chapterId"`
	Idx         int    `json:"idx"`
	Title       string `json:"title"`
	Count       int    `json:"count"`
	Offset      int    `json:"offset"`
}

func (a *API) ListWorks(ctx context.Context, c *app.RequestContext) {
	var works []model.Work
	if err := a.DB.Order("updated_at desc").Find(&works).Error; err != nil {
		httperr.Internal(c, "读取作品失败")
		return
	}
	c.JSON(consts.StatusOK, map[string]any{"items": works})
}

func (a *API) CreateWork(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Title string `json:"title"`
		Genre string `json:"genre"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		httperr.BadRequest(c, "请填写作品标题")
		return
	}
	work, err := a.createWork(req.Title, strings.TrimSpace(req.Genre))
	if err != nil {
		httperr.Internal(c, "创建作品失败")
		return
	}
	c.JSON(consts.StatusCreated, work)
}

func (a *API) createWork(title, genre string) (model.Work, error) {
	now := time.Now()
	work := model.Work{ID: id.New(), Title: title, Genre: genre, CreatedAt: now, UpdatedAt: now}
	page := model.Page{
		ID: id.New(), WorkID: work.ID, Title: "关系", Kind: "relation", Sort: 0,
		CanvasJSON: emptyCanvas(), CreatedAt: now, UpdatedAt: now,
	}
	ch := model.Chapter{
		ID: id.New(), WorkID: work.ID, Idx: 1, Title: "第一章", Status: "draft",
		Body: "", CreatedAt: now, UpdatedAt: now,
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&work).Error; err != nil {
			return err
		}
		if err := tx.Create(&page).Error; err != nil {
			return err
		}
		return tx.Create(&ch).Error
	})
	return work, err
}

func (a *API) SeedDevWork() {
	var n int64
	a.DB.Model(&model.Work{}).Count(&n)
	if n > 0 {
		return
	}
	w, err := a.createWork("开发作品", "测试")
	if err != nil {
		return
	}
	log.Printf("空库已创建「开发作品」 %s", w.ID)
}

func (a *API) GetWork(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	bundle, err := a.bundle(work)
	if err != nil {
		httperr.Internal(c, "读取作品失败")
		return
	}
	c.JSON(consts.StatusOK, bundle)
}

func (a *API) loadWork(id string) (model.Work, error) {
	var w model.Work
	err := a.DB.First(&w, "id = ?", id).Error
	return w, err
}

func (a *API) bundle(w model.Work) (workBundle, error) {
	a.purgeFalseNames(w.ID)
	var chapters []model.Chapter
	if err := a.DB.Where("work_id = ?", w.ID).Order("idx asc").Find(&chapters).Error; err != nil {
		return workBundle{}, err
	}
	for _, ch := range chapters {
		if strings.TrimSpace(ch.Body) != "" {
			a.harvestFromChapter(ch, "text")
		}
	}
	out := workBundle{Work: w}
	if err := a.DB.Where("work_id = ?", w.ID).Order("sort asc").Find(&out.Pages).Error; err != nil {
		return out, err
	}
	if err := a.DB.Where("work_id = ?", w.ID).Order("idx asc").Find(&out.Chapters).Error; err != nil {
		return out, err
	}
	if err := a.DB.Where("work_id = ?", w.ID).Order("created_at asc").Find(&out.Characters).Error; err != nil {
		return out, err
	}
	if err := a.DB.Where("work_id = ?", w.ID).Order("created_at asc").Find(&out.Relations).Error; err != nil {
		return out, err
	}
	n := 0
	pending := 0
	for _, ch := range out.Chapters {
		n += len([]rune(ch.Body))
	}
	for i := range out.Characters {
		normalizeChar(&out.Characters[i])
		if out.Characters[i].Status == "pending" {
			pending++
		}
	}
	var apps []model.Appearance
	if err := a.DB.Where("work_id = ?", w.ID).Find(&apps).Error; err != nil {
		return out, err
	}
	chMap := map[string]model.Chapter{}
	for _, ch := range out.Chapters {
		chMap[ch.ID] = ch
	}
	for _, ap := range apps {
		chap := chMap[ap.ChapterID]
		out.Appearances = append(out.Appearances, appearanceView{
			CharacterID: ap.CharacterID, ChapterID: ap.ChapterID,
			Idx: chap.Idx, Title: chap.Title, Count: ap.Count, Offset: ap.Offset,
		})
	}
	out.WordCount = n
	out.ReviewPending = pending
	if job := a.latestImportJob(w.ID); job != nil {
		v := viewJob(*job)
		out.ImportJob = &v
	}
	if err := a.DB.Where("work_id = ?", w.ID).Order("name asc").Find(&out.Locations).Error; err != nil {
		return out, err
	}
	var events []model.Event
	if err := a.DB.Where("work_id = ?", w.ID).Order("idx asc").Find(&events).Error; err != nil {
		return out, err
	}
	locName := map[string]string{}
	for _, l := range out.Locations {
		locName[l.ID] = l.Name
	}
	for _, e := range events {
		out.Events = append(out.Events, eventView{
			ID: e.ID, ChapterID: e.ChapterID, Idx: e.Idx, Title: e.Title,
			Summary: e.Summary, LocationID: e.LocationID, Place: locName[e.LocationID], Source: e.Source,
		})
	}
	return out, nil
}
