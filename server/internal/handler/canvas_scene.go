package handler

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/model"
)

type sceneEvent struct {
	ID      string `json:"id"`
	Chapter string `json:"chapterId"`
	Idx     int    `json:"idx"`
	Title   string `json:"title"`
	Source  string `json:"source"`
}
type sceneBook struct {
	indexes       map[string]int
	Chapter       model.Chapter
	Chapters      []model.Chapter
	Scenes        []model.SceneUnit
	Bindings      []model.SceneBinding
	Presentations []model.EventPresentation
	Events        []model.Event
	Causes        []model.EventCause
	Turns         []model.SceneRelationTurn
	Relations     []model.Relation
	Through       string
}

func loadBook(tx *gorm.DB, w, ch, through string) (sceneBook, error) {
	b := sceneBook{Through: through}
	if err := tx.Where("work_id=? AND id=?", w, ch).First(&b.Chapter).Error; err != nil {
		return b, err
	}
	if err := tx.Select("id,idx").Where("work_id=?", w).Order("idx,id").Find(&b.Chapters).Error; err != nil {
		return b, err
	}
	b.indexes = map[string]int{}
	for _, c := range b.Chapters {
		b.indexes[c.ID] = c.Idx
	}
	if through != "" && b.idx(through) < b.Chapter.Idx {
		return b, canvasInvalid
	}
	if err := tx.Select("id,chapter_id,title,source,updated_at,narrative_ord").Where("work_id=? AND source IN ?", w, []string{"manual", "planned"}).Order("idx,narrative_ord,id").Find(&b.Events).Error; err != nil {
		return b, err
	}
	if err := tx.Where("work_id=?", w).Order("chapter_id,ord,id").Find(&b.Scenes).Error; err != nil {
		return b, err
	}
	for _, rows := range []any{&b.Bindings, &b.Presentations, &b.Causes, &b.Turns, &b.Relations} {
		if err := tx.Where("work_id=?", w).Order("id").Find(rows).Error; err != nil {
			return b, err
		}
	}
	return b, attachStages(tx, w, b.Relations)
}
func (b *sceneBook) idx(id string) int { return b.indexes[id] }
func (b *sceneBook) visible(ch string) bool {
	return b.idx(ch) > 0 && (b.Through == "" || b.idx(ch) <= b.idx(b.Through))
}
func (b *sceneBook) events() map[string]sceneEvent {
	m := map[string]sceneEvent{}
	for _, e := range b.Events {
		if b.visible(e.ChapterID) && (b.Through == "" || e.Source != "planned") {
			m[e.ID] = sceneEvent{e.ID, e.ChapterID, b.idx(e.ChapterID), e.Title, e.Source}
		}
	}
	return m
}
func (b *sceneBook) rows() []model.SceneUnit {
	var out []model.SceneUnit
	for _, s := range b.Scenes {
		if s.ChapterID == b.Chapter.ID {
			out = append(out, s)
		}
	}
	return out
}

type sceneCard struct {
	model.SceneUnit
	Binding       string                    `json:"binding"`
	Quote         string                    `json:"quote,omitempty"`
	Presentations []model.EventPresentation `json:"presentations"`
}
type scenePage struct {
	Body        string           `json:"body,omitempty"`
	Scenes      []sceneCard      `json:"scenes"`
	Events      []sceneEvent     `json:"events"`
	Pending     []string         `json:"pending"`
	Revision    string           `json:"revision"`
	BodyVersion string           `json:"bodyVersion"`
	Gaps        []span           `json:"gaps"`
	Links       []map[string]any `json:"links"`
}
type span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

func (b *sceneBook) page() scenePage {
	d := scenePage{Scenes: []sceneCard{}, Events: []sceneEvent{}, Pending: []string{}, Links: []map[string]any{}, Revision: digest(b), BodyVersion: digest(b.Chapter.Body)}
	events := b.events()
	linked := map[string]bool{}
	bind := map[string]model.SceneBinding{}
	for _, v := range b.Bindings {
		bind[v.SceneID] = v
	}
	body := []rune(b.Chapter.Body)
	byScene := map[string][]model.EventPresentation{}
	for _, p := range b.Presentations {
		if _, ok := events[p.EventID]; !ok {
			p.EventID = ""
		}
		byScene[p.SceneID] = append(byScene[p.SceneID], p)
	}
	var ranges []span
	for _, s := range b.Scenes {
		if !b.visible(s.ChapterID) {
			continue
		}
		ps := byScene[s.ID]
		for _, p := range ps {
			if p.EventID != "" {
				d.Links = append(d.Links, map[string]any{"eventId": p.EventID, "sceneId": s.ID, "chapterId": s.ChapterID, "idx": b.idx(s.ChapterID), "title": s.Title, "role": p.Role})
			}
		}
		if s.ChapterID != b.Chapter.ID {
			continue
		}
		card := sceneCard{SceneUnit: s, Binding: "未绑定", Presentations: []model.EventPresentation{}}
		v, exists := bind[s.ID]
		if exists {
			card.Binding = "已失效"
		}
		if s.BodyStart >= 0 && s.BodyEnd > s.BodyStart && s.BodyEnd <= len(body) {
			quote := string(body[s.BodyStart:s.BodyEnd])
			if !exists {
				card.Binding = "待核实"
			} else if v.BodyDigest == d.BodyVersion && v.ChapterID == s.ChapterID && v.QuoteDigest == digest(quote) {
				card.Binding = "已绑定"
				ranges = append(ranges, span{s.BodyStart, s.BodyEnd})
			}
			if card.Binding != "已失效" {
				card.Quote = clipRunes(quote, 70)
			}
		}
		sort.SliceStable(ps, func(i, j int) bool { return ps[i].Ord < ps[j].Ord })
		for _, p := range ps {
			if p.Role == "occurrence" && events[p.EventID].Chapter == s.ChapterID {
				linked[p.EventID] = true
			}
			card.Presentations = append(card.Presentations, p)
		}
		d.Scenes = append(d.Scenes, card)
	}
	for _, e := range b.Events {
		if item, ok := events[e.ID]; ok {
			d.Events = append(d.Events, item)
			if item.Chapter == b.Chapter.ID && !linked[item.ID] {
				d.Pending = append(d.Pending, item.ID)
			}
		}
	}
	d.Gaps = gaps(body, ranges)
	return d
}
func gaps(body []rune, ranges []span) []span {
	out := []span{}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].Start < ranges[j].Start })
	at := 0
	for _, r := range append(ranges, span{len(body), len(body)}) {
		if at < r.Start && strings.TrimSpace(string(body[at:r.Start])) != "" {
			out = append(out, span{at, r.Start})
		}
		at = max(at, r.End)
	}
	return out
}
func (a *API) CanvasScenes(_ context.Context, c *app.RequestContext) {
	q := canvasHTTPQuery(c)
	if q.Scope == "through" && q.Through == "" {
		httperr.BadRequest(c, "缺少截止章")
		return
	}
	var d scenePage
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		b, err := loadBook(tx, c.Param("id"), c.Query("chapterId"), q.Through)
		if err != nil {
			return err
		}
		d = b.page()
		if c.Query("body") == "1" {
			d.Body = b.Chapter.Body
		}
		return nil
	})
	if err != nil {
		httperr.BadRequest(c, "无法读取此章场景")
		return
	}
	c.JSON(200, d)
}

type causePage struct {
	Events []sceneEvent       `json:"events"`
	Edges  []model.EventCause `json:"edges"`
	More   bool               `json:"more"`
}

func (b *sceneBook) causes(event string, depth int) (causePage, error) {
	d := causePage{Events: []sceneEvent{}, Edges: []model.EventCause{}}
	valid := b.events()
	if valid[event].ID == "" || depth < 1 || depth > 3 {
		return d, canvasInvalid
	}
	seen := map[string]int{event: 0}
	for layer := 0; layer <= depth; layer++ {
		for _, e := range b.Causes {
			if valid[e.FromEventID].ID == "" || valid[e.ToEventID].ID == "" {
				continue
			}
			for _, pair := range [][2]string{{e.FromEventID, e.ToEventID}, {e.ToEventID, e.FromEventID}} {
				n, ok := seen[pair[0]]
				if !ok || n != layer {
					continue
				}
				if _, ok := seen[pair[1]]; !ok {
					if layer == depth {
						d.More = true
					} else {
						seen[pair[1]] = layer + 1
					}
				}
			}
		}
	}
	for _, e := range b.Events {
		if _, ok := seen[e.ID]; ok {
			d.Events = append(d.Events, valid[e.ID])
		}
	}
	for _, e := range b.Causes {
		_, from := seen[e.FromEventID]
		_, to := seen[e.ToEventID]
		if from && to {
			d.Edges = append(d.Edges, e)
		}
	}
	return d, nil
}
func (a *API) CanvasCauses(_ context.Context, c *app.RequestContext) {
	q := canvasHTTPQuery(c)
	depth := 1
	if c.Query("depth") != "" {
		if _, err := fmt.Sscan(c.Query("depth"), &depth); err != nil {
			depth = 0
		}
	}
	var out causePage
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if q.Scope == "through" && q.Through == "" {
			return errors.New("缺少截止章")
		}
		var event model.Event
		if err := tx.Select("chapter_id").Where("work_id=? AND id=?", c.Param("id"), c.Query("eventId")).First(&event).Error; err != nil {
			return err
		}
		b, err := loadBook(tx, c.Param("id"), event.ChapterID, q.Through)
		if err != nil {
			return err
		}
		out, err = b.causes(c.Query("eventId"), depth)
		return err
	})
	if err != nil {
		httperr.BadRequest(c, "无法读取此范围内的因果")
		return
	}
	c.JSON(200, out)
}
