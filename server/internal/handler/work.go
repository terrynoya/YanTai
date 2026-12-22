package handler

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"gorm.io/gorm"

	"noveleditor/server/internal/config"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

type workBundle struct {
	model.Work
	WordsPerChapter int               `json:"wordsPerChapter"`
	Pages           []model.Page      `json:"pages"`
	Chapters        []model.Chapter   `json:"chapters"`
	Characters      []model.Character `json:"characters"`
	Relations       []model.Relation  `json:"relations"`
	WordCount       int               `json:"wordCount"`
	ReviewPending   int               `json:"reviewPending"`
	Appearances     []appearanceView  `json:"appearances"`
	ImportJob       *importJobView    `json:"importJob,omitempty"`
	Locations       []model.Location  `json:"locations"`
	Events          []eventView       `json:"events"`
}

// WordsPerChapter 派生建议每章字数；未定调时返回 0。
func WordsPerChapter(w model.Work) int {
	if w.WordsPerChapterLocked && w.WordsPerChapterOverride > 0 {
		return w.WordsPerChapterOverride
	}
	if w.ChapterCount > 0 && w.TargetWords > 0 {
		n := int(math.Round(float64(w.TargetWords) / float64(w.ChapterCount)))
		if n < 800 {
			n = 800
		}
		return n
	}
	if w.WordsPerChapterOverride > 0 {
		return w.WordsPerChapterOverride
	}
	return 0
}

// DefaultDraftMaxChars Agent 起草默认字数：优先定调派生值；未定调用配置 draft.default_chars。
func DefaultDraftMaxChars(w model.Work) int {
	return defaultDraftMaxChars(w, config.Draft{}.WithDefaults(0))
}

func defaultDraftMaxChars(w model.Work, d config.Draft) int {
	d = d.WithDefaults(0)
	n := WordsPerChapter(w)
	if n <= 0 {
		return d.DefaultChars
	}
	if n < d.MinChars {
		return d.MinChars
	}
	return n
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
	work := model.Work{ID: id.New(), Title: title, Genre: genre, Language: "zh", CreatedAt: now, UpdatedAt: now}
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

type workSetupPatch struct {
	Title                   *string
	Genre                   *string
	Audience                *string
	Language                *string
	POV                     *string
	ChapterCount            *int
	TargetWords             *int
	WordsPerChapterOverride *int
	WordsPerChapterLocked   *bool
	StyleGuide              *string
	ThemeOneLiner           *string
}

func applyWorkSetup(w *model.Work, p workSetupPatch) error {
	if p.Title != nil {
		t := strings.TrimSpace(*p.Title)
		if t == "" {
			return fmt.Errorf("请填写作品标题")
		}
		w.Title = t
	}
	if p.Genre != nil {
		w.Genre = strings.TrimSpace(*p.Genre)
	}
	if p.Audience != nil {
		w.Audience = strings.TrimSpace(*p.Audience)
	}
	if p.Language != nil {
		w.Language = strings.TrimSpace(*p.Language)
	}
	if p.POV != nil {
		w.POV = strings.TrimSpace(*p.POV)
	}
	if p.ChapterCount != nil {
		if *p.ChapterCount < 0 {
			return fmt.Errorf("计划章数不能为负")
		}
		w.ChapterCount = *p.ChapterCount
	}
	if p.TargetWords != nil {
		if *p.TargetWords < 0 {
			return fmt.Errorf("目标字数不能为负")
		}
		w.TargetWords = *p.TargetWords
	}
	if p.WordsPerChapterOverride != nil {
		if *p.WordsPerChapterOverride < 0 {
			return fmt.Errorf("每章字数不能为负")
		}
		w.WordsPerChapterOverride = *p.WordsPerChapterOverride
	}
	if p.WordsPerChapterLocked != nil {
		w.WordsPerChapterLocked = *p.WordsPerChapterLocked
	}
	if p.StyleGuide != nil {
		w.StyleGuide = strings.TrimSpace(*p.StyleGuide)
	}
	if p.ThemeOneLiner != nil {
		w.ThemeOneLiner = strings.TrimSpace(*p.ThemeOneLiner)
	}
	if w.Language == "" {
		w.Language = "zh"
	}
	w.UpdatedAt = time.Now()
	return nil
}

func workSetupView(w model.Work) map[string]any {
	return workSetupViewDraft(w, config.Draft{}.WithDefaults(0))
}

func workSetupViewDraft(w model.Work, d config.Draft) map[string]any {
	d = d.WithDefaults(0)
	wpc := WordsPerChapter(w)
	note := ""
	if wpc <= 0 {
		note = fmt.Sprintf("未定调时，Agent 起草默认约 %d 字", d.DefaultChars)
	}
	return map[string]any{
		"title":                   w.Title,
		"genre":                   w.Genre,
		"audience":                w.Audience,
		"language":                w.Language,
		"pov":                     w.POV,
		"chapterCount":            w.ChapterCount,
		"targetWords":             w.TargetWords,
		"wordsPerChapterOverride": w.WordsPerChapterOverride,
		"wordsPerChapterLocked":   w.WordsPerChapterLocked,
		"wordsPerChapter":         wpc,
		"styleGuide":              w.StyleGuide,
		"themeOneLiner":           w.ThemeOneLiner,
		"draftMaxCharsDefault":    defaultDraftMaxChars(w, d),
		"draftBatchChars":         d.BatchChars,
		"note":                    note,
	}
}

func (a *API) UpdateWork(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		Title                   *string `json:"title"`
		Genre                   *string `json:"genre"`
		Audience                *string `json:"audience"`
		Language                *string `json:"language"`
		POV                     *string `json:"pov"`
		ChapterCount            *int    `json:"chapterCount"`
		TargetWords             *int    `json:"targetWords"`
		WordsPerChapterOverride *int    `json:"wordsPerChapterOverride"`
		WordsPerChapterLocked   *bool   `json:"wordsPerChapterLocked"`
		StyleGuide              *string `json:"styleGuide"`
		ThemeOneLiner           *string `json:"themeOneLiner"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	if err := applyWorkSetup(&work, workSetupPatch{
		Title: req.Title, Genre: req.Genre, Audience: req.Audience, Language: req.Language, POV: req.POV,
		ChapterCount: req.ChapterCount, TargetWords: req.TargetWords,
		WordsPerChapterOverride: req.WordsPerChapterOverride, WordsPerChapterLocked: req.WordsPerChapterLocked,
		StyleGuide: req.StyleGuide, ThemeOneLiner: req.ThemeOneLiner,
	}); err != nil {
		httperr.BadRequest(c, err.Error())
		return
	}
	if err := a.DB.Save(&work).Error; err != nil {
		httperr.Internal(c, "保存定调失败")
		return
	}
	c.JSON(consts.StatusOK, map[string]any{
		"work":            work,
		"wordsPerChapter": WordsPerChapter(work),
	})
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
	out := workBundle{Work: w, WordsPerChapter: WordsPerChapter(w)}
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
	if err := attachStages(a.DB,w.ID,out.Relations); err != nil {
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
		place := locName[e.LocationID]
		if e.Story.Place != "" {
			place = e.Story.Place
		}
		out.Events = append(out.Events, eventView{
			ID: e.ID, ChapterID: e.ChapterID, Idx: e.Idx, Title: e.Title,
			Summary: e.Summary, LocationID: e.LocationID, Place: place, Source: e.Source,
		})
	}
	return out, nil
}
