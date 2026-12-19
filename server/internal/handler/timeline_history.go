package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/model"
)

type undoInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type historyState struct {
	hash string
	seq  int64
	undo *undoInfo
}

func (s historyState) revision() string { return fmt.Sprintf("%d-%s", s.seq, s.hash) }
func readHistory(tx *gorm.DB, work string, events []model.Event, chs []model.Chapter, links []model.EventCharacter, threads []model.NarrativeThread) (historyState, error) {
	var s historyState
	s.hash = digest([]any{timelineDigest(events, chs, links), threads})
	if err := tx.Model(&model.TimelineChange{}).Where("work_id=?", work).Select("coalesce(max(sequence),0)").Scan(&s.seq).Error; err != nil {
		return s, err
	}
	var rows []model.TimelineChange
	err := tx.Select("request_id,label,result_hash").Where("work_id=? AND sequence>0 AND undo_of='' AND request_id NOT IN (?)", work,
		tx.Model(&model.TimelineChange{}).Select("undo_of").Where("work_id=? AND undo_of<>''", work)).Order("sequence DESC").Limit(1).Find(&rows).Error
	if len(rows) > 0 && rows[0].ResultHash == s.hash {
		s.undo = &undoInfo{rows[0].RequestID, rows[0].Label}
	}
	return s, err
}
func currentHistory(tx *gorm.DB, work string) (historyState, error) {
	chs, events, links, err := timelineRows(tx, work)
	if err != nil {
		return historyState{}, err
	}
	threads, err := timelineThreads(tx, work, chs)
	if err != nil {
		return historyState{}, err
	}
	return readHistory(tx, work, events, chs, links, threads)
}
func recordChange(tx *gorm.DB, c model.TimelineChange) error {
	state, err := currentHistory(tx, c.WorkID)
	if err != nil {
		return err
	}
	c.Sequence = state.seq + 1
	c.ResultHash = state.hash
	return tx.Create(&c).Error
}

// Only invert the latest still-applied operation on an unchanged work snapshot.
func undoChange(tx *gorm.DB, work, change, request, base string) error {
	if request == "" || len(request) > 100 {
		return errors.New("请求编号无效")
	}
	var prev []model.TimelineChange
	if err := tx.Where("work_id=? AND request_id=?", work, request).Find(&prev).Error; err != nil {
		return err
	}
	key := digest([]string{"undo", change, base})
	if len(prev) > 0 {
		if prev[0].Digest == key {
			return nil
		}
		return timelineConflict
	}
	state, err := currentHistory(tx, work)
	if err != nil {
		return err
	}
	if state.revision() != base || state.undo == nil || state.undo.ID != change {
		return timelineConflict
	}
	var log model.TimelineChange
	if err := tx.Where("work_id=? AND request_id=?", work, change).First(&log).Error; err != nil {
		return err
	}
	var old struct {
		Event    model.Event
		ActorIDs []string
	}
	if err := json.Unmarshal([]byte(log.Before), &old); err != nil {
		return err
	}
	if old.Event.ID != "" && (old.Event.ID != log.EventID || old.Event.WorkID != work) {
		return timelineConflict
	}
	if err := checkCanvasEvent(tx, work, log.EventID, old.Event.ChapterID, old.Event.ID == ""); err != nil {
		return err
	}
	if len(old.ActorIDs) > 0 {
		var n int64
		if err := tx.Model(&model.Character{}).Where("work_id=? AND id IN ?", work, old.ActorIDs).Count(&n).Error; err != nil {
			return err
		}
		if n != int64(len(old.ActorIDs)) {
			return timelineConflict
		}
	}
	if err := tx.Where("event_id=?", log.EventID).Delete(&model.EventCharacter{}).Error; err != nil {
		return err
	}
	if old.Event.ID == "" {
		if err := tx.Where("work_id=? AND id=?", work, log.EventID).Delete(&model.Event{}).Error; err != nil {
			return err
		}
	} else {
		if err := tx.Session(&gorm.Session{SkipHooks: true}).Save(&old.Event).Error; err != nil {
			return err
		}
		for _, actor := range old.ActorIDs {
			if err := tx.Create(&model.EventCharacter{EventID: log.EventID, CharacterID: actor}).Error; err != nil {
				return err
			}
		}
	}
	return recordChange(tx, model.TimelineChange{WorkID: work, RequestID: request, UndoOf: change, Digest: key, EventID: log.EventID, Before: log.After, After: log.Before, Label: "撤销 " + log.Label})
}
func (a *API) UndoTimeline(_ context.Context, c *app.RequestContext) {
	var req timelineInput
	if c.BindAndValidate(&req) != nil {
		httperr.BadRequest(c, "撤销参数无效")
		return
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		return undoChange(tx, c.Param("id"), c.Param("change"), req.RequestID, req.BaseRevision)
	})
	if err != nil {
		httperr.Write(c, 409, "TIMELINE_CONFLICT", "记录已变化，无法撤销，请刷新核对")
		return
	}
	var log model.TimelineChange
	a.DB.Select("event_id").Where("work_id=? AND request_id=?", c.Param("id"), req.RequestID).First(&log)
	c.JSON(200, map[string]any{"ok": true, "eventId": log.EventID})
}

func planMove(in *timelineInput, old model.Event, links []model.EventCharacter) error {
	if old.Source != "planned" {
		return errors.New("仅可移动独立计划")
	}
	in.Title, in.Summary, in.Planned = old.Title, old.Summary, true
	in.Actors = nil
	for _, link := range links {
		if link.EventID == old.ID {
			in.Actors = append(in.Actors, link.CharacterID)
		}
	}
	if in.Op == "move_story_time" {
		if in.ChapterID != "" || in.Ord != 0 {
			return errors.New("故事时间轴不可改章序")
		}
		t := in.Story.Time
		if t.Mode == "" || t.Mode == "unknown" || t.Mode == "fuzzy" {
			return errors.New("请先指定目标时间")
		}
		in.Story = old.Story
		in.Story.Time = t
		in.ChapterID, in.Ord = old.ChapterID, old.NarrativeOrd
	} else {
		if in.Story.Time.Mode != "" {
			return errors.New("章序轴不可改时间")
		}
		in.Story = old.Story
	}
	return nil
}
