package handler

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"

	"noveleditor/server/internal/assemble"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/model"
)

func validateFacts(tx *gorm.DB, work string, actors []string, s model.StoryDetail) error {
	ids := map[string]bool{}
	for _, actor := range actors {
		ids[actor] = true
	}
	seen := map[string]bool{}
	for _, id := range s.Mentions {
		if ids[id] || seen[id] {
			return errors.New("仅提及的人物不能同时参与事件")
		}
		seen[id] = true
	}
	if len(seen) > 0 {
		var count int64
		if err := tx.Model(&model.Character{}).Where("work_id=? AND id IN ?", work, s.Mentions).Count(&count).Error; err != nil {
			return err
		}
		if count != int64(len(seen)) {
			return errors.New("提及人物不属于本作品")
		}
	}
	for _, f := range s.Facts {
		if !ids[f.CharacterID] || strings.TrimSpace(f.Value) == "" {
			return errors.New("请为参与人填写状态值")
		}
		switch f.Field {
		case "位置", "身份", "伤势", "生死":
		case "持有物", "关系", "知情":
			if strings.TrimSpace(f.Subject) == "" {
				return errors.New("请填写物品、关系对象或知情事项")
			}
		default:
			return errors.New("不支持的人物状态")
		}
	}
	return nil
}

type stateEntry struct {
	model.StoryFact
	EventID  string `json:"eventId"`
	Chapter  int    `json:"chapter"`
	Conflict bool   `json:"conflict"`
}

type stateGraph struct {
	chapters     map[string]model.Chapter
	positions    map[string]storyPosition
	events       []model.Event
	participants map[string]map[string]bool
}

func loadStateGraph(db *gorm.DB, work string) (stateGraph, error) {
	g := stateGraph{chapters: map[string]model.Chapter{}, participants: map[string]map[string]bool{}}
	chapters, events, links, err := timelineRows(db, work)
	if err != nil {
		return g, err
	}
	for _, chapter := range chapters {
		g.chapters[chapter.ID] = chapter
	}
	for _, l := range links {
		if g.participants[l.EventID] == nil {
			g.participants[l.EventID] = map[string]bool{}
		}
		g.participants[l.EventID][l.CharacterID] = true
	}
	g.events = events
	g.positions, err = resolveTimes(events)
	return g, err
}

// The latest non-overlapping facts survive. Overlapping incompatible values are
// alternatives, never guessed into a single state.
func (g stateGraph) project(character string, cut model.Event, audit bool) []stateEntry {
	limit := g.positions[cut.ID]
	chapter := g.chapters[cut.ChapterID]
	groups := map[[3]string][]stateEntry{}
	for _, e := range g.events {
		if len(e.Story.Facts) == 0 || isPlan(e) || e.Source == "confirm" {
			continue
		}
		ch := g.chapters[e.ChapterID]
		ev := e.Story.Evidence
		if ch.Status != "confirmed" || evidenceState(ev, ch.Body) != "bound" {
			continue
		}
		p := g.positions[e.ID]
		if limit.Start == nil || p.Start == nil || p.Clock != limit.Clock {
			continue
		}
		if !audit {
			if ch.Idx > chapter.Idx {
				continue
			}
			if ch.Idx == chapter.Idx {
				at := cut.Story.Evidence
				if evidenceState(at, chapter.Body) != "bound" || ev.Start+utf8.RuneCountInString(ev.Quote) > at.Start {
					continue
				}
			}
			if *p.End > *limit.Start {
				continue
			}
		} else if *p.Start > *limit.Start {
			continue
		}
		for _, fact := range e.Story.Facts {
			if (character != "" && fact.CharacterID != character) || !g.participants[e.ID][fact.CharacterID] {
				continue
			}
			k := [3]string{fact.CharacterID, fact.Field, fact.Subject}
			groups[k] = append(groups[k], stateEntry{StoryFact: fact, EventID: e.ID, Chapter: ch.Idx})
		}
	}
	result := []stateEntry{}
	for _, rows := range groups {
		latest := *g.positions[rows[0].EventID].Start
		for _, r := range rows {
			if n := *g.positions[r.EventID].Start; n > latest {
				latest = n
			}
		}
		values := map[string]bool{}
		for _, r := range rows {
			if *g.positions[r.EventID].End > latest {
				values[r.Value] = true
			}
		}
		for _, r := range rows {
			if *g.positions[r.EventID].End <= latest {
				continue
			}
			r.Conflict = len(values) > 1
			result = append(result, r)
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i], result[j]
		return a.CharacterID+a.Field+a.Subject < b.CharacterID+b.Field+b.Subject
	})
	return result
}

func (a *API) TimelineState(_ context.Context, c *app.RequestContext) {
	g, err := loadStateGraph(a.DB, c.Param("id"))
	if err != nil {
		httperr.Internal(c, "读取状态失败")
		return
	}
	for _, e := range g.events {
		if e.ID == c.Query("eventId") {
			c.JSON(200, map[string]any{"items": g.project(c.Query("characterId"), e, c.Query("purpose") == "audit"), "located": g.positions[e.ID].Start != nil})
			return
		}
	}
	httperr.NotFound(c, "找不到查询时点")
}

// Drafting has no reliable intra-chapter cursor. Require a single clock and
// choose the earliest dated event; never infer a character's knowledge from a mention.
func (a *API) storyPrompt(ch model.Chapter, names map[string]string) []assemble.Fact {
	g, err := loadStateGraph(a.DB, ch.WorkID)
	if err != nil {
		return nil
	}
	var cut model.Event
	for _, e := range g.events {
		if e.ChapterID != ch.ID || e.Source == "confirm" || e.Source == "plan" {
			continue
		}
		p := g.positions[e.ID]
		if p.Start == nil {
			return nil
		}
		if cut.ID != "" && g.positions[cut.ID].Clock != p.Clock {
			return nil
		}
		if cut.ID == "" || *p.Start < *g.positions[cut.ID].Start {
			cut = e
		}
	}
	if cut.ID == "" {
		return nil
	}
	cut.Story.Evidence = nil
	var out []assemble.Fact
	for _, r := range g.project("", cut, false) {
		if name := names[r.CharacterID]; name != "" && !r.Conflict {
			out = append(out, assemble.Fact{Name: name, Text: fmt.Sprintf("%s %s：%s", r.Field, r.Subject, r.Value), From: r.Chapter})
		}
	}
	return out
}
