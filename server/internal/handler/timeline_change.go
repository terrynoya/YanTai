package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

// Run at startup, never from GET. One transaction per missing confirmation.
func (a *API) RepairTimeline() error {
	var chapters []model.Chapter
	if err := a.DB.Where("status = ? AND NOT EXISTS (SELECT 1 FROM events WHERE events.work_id=chapters.work_id AND origin_key='confirm/' || chapters.id)", "confirmed").Find(&chapters).Error; err != nil {
		return err
	}
	for _, ch := range chapters {
		err := a.DB.Transaction(func(tx *gorm.DB) error {
			repair := &API{DB: tx}
			repair.AdmitChapter(ch)
			return tx.Where("work_id=? AND origin_key=?", ch.WorkID, "confirm/"+ch.ID).First(&model.Event{}).Error
		})
		if err != nil {
			return err
		}
	}
	return migrateThreads(a.DB)
}

type timelineInput struct {
	RequestID    string            `json:"requestId"`
	BaseRevision string            `json:"baseRevision"`
	PreviewHash  string            `json:"previewHash"`
	Op           string            `json:"op"`
	EventID      string            `json:"eventId"`
	ChapterID    string            `json:"chapterId"`
	Title        string            `json:"title"`
	Summary      string            `json:"summary"`
	Ord          int               `json:"ord"`
	Planned      bool              `json:"planned"`
	Actors       []string          `json:"actorIds"`
	Story        model.StoryDetail `json:"story"`
}

type timelineResult struct {
	ID          string   `json:"id"`
	PreviewHash string   `json:"previewHash"`
	Impact      []string `json:"impact"`
	Affected    []string `json:"affected"`
}

func (a *API) PreviewTimeline(_ context.Context, c *app.RequestContext) { a.handleTimeline(c, true) }
func (a *API) ChangeTimeline(_ context.Context, c *app.RequestContext)  { a.handleTimeline(c, false) }

var timelineConflict = errors.New("时间线或正文已变化，请刷新后核对草稿")

func (a *API) handleTimeline(c *app.RequestContext, preview bool) {
	var in timelineInput
	if err := c.BindAndValidate(&in); err != nil || in.RequestID == "" || len(in.RequestID) > 100 {
		httperr.BadRequest(c, "无效的时间线请求")
		return
	}
	workID := c.Param("id")
	if _, err := a.loadWork(workID); err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var result timelineResult
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		return applyTimeline(tx, workID, in, preview, &result)
	})
	if errors.Is(err, timelineConflict) {
		httperr.Write(c, 409, "TIMELINE_CONFLICT", err.Error())
		return
	}
	if err != nil {
		httperr.Write(c, 422, "INVALID_TIMELINE", err.Error())
		return
	}
	c.JSON(200, result)
}

// Both read and preview must use identical ordering for the revision fingerprint.
func timelineRows(db *gorm.DB, work string) (chapters []model.Chapter, events []model.Event, links []model.EventCharacter, err error) {
	if err = db.Where("work_id = ?", work).Order("idx,id").Find(&chapters).Error; err != nil {
		return
	}
	if err = db.Where("work_id = ?", work).Order("idx,narrative_ord,created_at,id").Find(&events).Error; err != nil {
		return
	}
	err = db.Where("event_id IN (?)", db.Model(&model.Event{}).Select("id").Where("work_id = ?", work)).Order("event_id,character_id").Find(&links).Error
	return
}

func applyTimeline(tx *gorm.DB, work string, in timelineInput, preview bool, out *timelineResult) error {
	hash := in.PreviewHash
	in.PreviewHash = ""
	out.PreviewHash = digest(in)
	var prior []model.TimelineChange
	if err := tx.Where("work_id=? AND request_id=?", work, in.RequestID).Find(&prior).Error; err != nil {
		return err
	}
	if len(prior) > 0 {
		if prior[0].Digest != out.PreviewHash {
			return timelineConflict
		}
		out.ID = prior[0].EventID
		return nil
	}
	chapters, events, links, err := timelineRows(tx, work)
	if err != nil {
		return err
	}
	threads, err := timelineThreads(tx, work, chapters)
	if err != nil {
		return err
	}
	state, err := readHistory(tx, work, events, chapters, links, threads)
	if err != nil {
		return err
	}
	if in.BaseRevision != state.revision() || (!preview && hash != out.PreviewHash) {
		return timelineConflict
	}
	oldTimes, err := resolveTimes(events)
	if err != nil {
		return err
	}
	var old model.Event
	var next []model.Event
	for _, e := range events {
		if e.ID == in.EventID {
			old = e
		} else {
			next = append(next, e)
		}
	}
	e := old
	switch in.Op {
	case "move_chapter", "move_story_time":
		if err := planMove(&in, old, links); err != nil {
			return err
		}
	case "create":
		if in.EventID != "" {
			return errors.New("新事件不能指定已有 ID")
		}
		e = model.Event{ID: id.New(), WorkID: work, ChapterID: in.ChapterID, Source: "manual"}
	case "edit", "archive":
		if old.ID == "" {
			return errors.New("找不到事件")
		}
	default:
		return errors.New("不支持的事件操作")
	}
	if in.Op == "archive" || in.Op == "move_chapter" || in.Op == "edit" && in.ChapterID != "" {
		if err := checkCanvasEvent(tx, work, old.ID, in.ChapterID, in.Op == "archive"); err != nil {
			return err
		}
	}
	out.ID = e.ID
	derived := old.Source == "plan" || old.Source == "confirm"
	if in.Op == "archive" {
		if derived {
			return errors.New("请在来源页修改章级概述")
		}
	} else {
		var ch model.Chapter
		for _, v := range chapters {
			if v.ID == in.ChapterID {
				ch = v
			}
		}
		if ch.ID == "" {
			return errors.New("请指定本作品的章节")
		}
		if derived {
			if old.ChapterID != ch.ID {
				return errors.New("章级概述不能跨章")
			}
			e.Story.Time = in.Story.Time
			e.Story.Line = in.Story.Line
			e.Story.Cross = in.Story.Cross
		} else {
			if old.ID != "" && !isPlan(old) && old.ChapterID != ch.ID {
				return errors.New("正文事件不能直接移章")
			}
			e.Title = strings.TrimSpace(in.Title)
			if e.Title == "" || utf8.RuneCountInString(e.Title) > 200 || in.Ord < 0 {
				return errors.New("请输入 1–200 字标题和非负章内序号")
			}
			e.Summary, e.ChapterID, e.Idx, e.NarrativeOrd = in.Summary, ch.ID, ch.Idx, in.Ord
			e.Story = in.Story
			e.Story.Place = strings.TrimSpace(e.Story.Place)
			e.Source = "manual"
			if in.Planned {
				e.Source = "planned"
			}
			if ev := e.Story.Evidence; ev != nil {
				if in.Planned {
					return errors.New("有原文证据的事件不能标为计划")
				}
				body := []rune(ch.Body)
				end := ev.Start + utf8.RuneCountInString(ev.Quote)
				if ev.Start < 0 || end < ev.Start || end > len(body) || strings.TrimSpace(ev.Quote) == "" || string(body[ev.Start:end]) != ev.Quote || (ev.Hash != "" && ev.Hash != digest(ch.Body)) {
					return errors.New("原文已变化或尚未保存，请重新绑定选区")
				}
				bound := *ev
				bound.Hash = digest(ch.Body)
				e.Story.Evidence = &bound
			}
			if err := validateFacts(tx, work, in.Actors, e.Story); err != nil {
				return err
			}
			if len(in.Actors) > 0 {
				var count int64
				if err := tx.Model(&model.Character{}).Where("work_id=? AND id IN ?", work, in.Actors).Count(&count).Error; err != nil {
					return err
				}
				if count != int64(len(in.Actors)) {
					return errors.New("参与人物重复或不属于当前作品")
				}
			}
		}
		if e.Story.Time.Mode == "date" && e.Story.Time.Clock != "date" || (e.Story.Time.Mode == "range" || e.Story.Time.Mode == "day") && e.Story.Time.Clock != "day" || e.Story.Time.Mode == "custom" && (e.Story.Time.Clock == "date" || e.Story.Time.Clock == "day") {
			return errors.New("时间类型与时钟不符")
		}
		e.Story.Cross = append([]string(nil), e.Story.Cross...)
		e.Story.Line = strings.TrimSpace(e.Story.Line)
		if e.Story.Line == "" {
			e.Story.Line = "主线"
		}
		seen := map[string]bool{e.Story.Line: true}
		for i, line := range e.Story.Cross {
			line = strings.TrimSpace(line)
			e.Story.Cross[i] = line
			if seen[line] || strings.TrimSpace(line) == "" {
				return errors.New("交汇线不能与主归属重复")
			}
			seen[line] = true
		}
		next = append(next, e)
	}
	plans := map[string]bool{}
	for _, item := range next {
		plans[item.ID] = isPlan(item)
	}
	for _, item := range next {
		for _, m := range item.Story.Matches {
			if !plans[m] || isPlan(item) {
				return fmt.Errorf("请先解除「%s」的计划对应关系", item.Title)
			}
		}
		if in.Op == "archive" && item.Story.Time.Anchor == old.ID {
			return fmt.Errorf("请先解除「%s」的时间依赖", item.Title)
		}
	}
	positions, err := resolveTimes(next)
	if err != nil {
		return err
	}
	for _, item := range next {
		if item.ID != e.ID && digest(positions[item.ID]) != digest(oldTimes[item.ID]) {
			out.Affected = append(out.Affected, item.Title)
		}
	}
	if old.ID != "" {
		for _, th := range threads {
			for _, p := range th.Points {
				if p.EventID == old.ID && !p.Inactive {
					if in.Op == "archive" || isPlan(e) {
						return fmt.Errorf("事件仍是伏笔「%s」的证据，请先解除关联", th.Title)
					}
					out.Impact = append(out.Impact, "关联伏笔 · "+th.Title)
				}
			}
			if old.Source == "planned" && (th.PlantedChapter == old.Idx || th.PlantedChapter == e.Idx || th.DueChapter == old.Idx || th.DueChapter == e.Idx) {
				out.Impact = append(out.Impact, "涉及章节的伏笔 · "+th.Title+"（章号不变）")
			}
		}
		for _, item := range next {
			if item.ID == old.ID {
				continue
			}
			for _, m := range item.Story.Matches {
				if m == old.ID {
					out.Impact = append(out.Impact, "已对应 · "+item.Title)
				}
			}
			if item.ChapterID == e.ChapterID && item.NarrativeOrd == e.NarrativeOrd && item.Source == "planned" && in.Op == "move_chapter" {
				out.Impact = append(out.Impact, "同序号计划 · "+item.Title+"（按创建顺序排列）")
			}
		}
	}
	if preview {
		return nil
	}
	if in.Op == "archive" {
		if err := tx.Delete(&old).Error; err != nil {
			return err
		}
	} else if err := tx.Save(&e).Error; err != nil {
		return err
	}
	if !derived {
		if err := tx.Where("event_id=?", e.ID).Delete(&model.EventCharacter{}).Error; err != nil {
			return err
		}
		if in.Op != "archive" {
			for _, actor := range in.Actors {
				if err := tx.Create(&model.EventCharacter{EventID: e.ID, CharacterID: actor}).Error; err != nil {
					return err
				}
			}
		}
	}
	var oldActors []string
	for _, link := range links {
		if link.EventID == old.ID {
			oldActors = append(oldActors, link.CharacterID)
		}
	}
	before, _ := json.Marshal(map[string]any{"event": old, "actorIds": oldActors})
	after, _ := json.Marshal(in)
	label := map[string]string{"create": "新建", "archive": "移除", "edit": "编辑", "move_story_time": "调整时间", "move_chapter": "移动章节"}[in.Op] + " · " + e.Title
	return recordChange(tx, model.TimelineChange{WorkID: work, RequestID: in.RequestID, Digest: out.PreviewHash, EventID: e.ID, Before: string(before), After: string(after), Label: label})
}
