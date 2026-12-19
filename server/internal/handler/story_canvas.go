package handler

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/model"
)

type canvasQuery struct {
	Scope   string   `json:"scope"`
	Through string   `json:"throughChapterId"`
	From    string   `json:"fromChapterId"`
	Focus   []string `json:"focusIds"`
	Plans   bool     `json:"includePlans"`
	Limit   int      `json:"limit"`
}
type canvasChapter struct {
	ID      string `json:"id"`
	Idx     int    `json:"idx"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}
type canvasTrack struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Pinned bool   `json:"pinned"`
}
type canvasEvent struct {
	ID          string          `json:"id"`
	ChapterID   string          `json:"chapterId"`
	Ord         int             `json:"ord"`
	Title       string          `json:"title"`
	Summary     string          `json:"summary"`
	Source      string          `json:"source"`
	Actors      []string        `json:"actorIds"`
	Mentions    []string        `json:"mentionIds"`
	Evidence    string          `json:"evidenceState"`
	Time        model.StoryTime `json:"time"`
	Timing      storyPosition   `json:"timing"`
	AnchorTitle string          `json:"anchorTitle,omitempty"`
	Line        string          `json:"line"`
	Place       string          `json:"place"`
	Match       string          `json:"matchState,omitempty"`
}
type canvasTurn struct {
	From    string `json:"fromId"`
	To      string `json:"toId"`
	Chapter string `json:"chapterId"`
	Value   string `json:"value"`
	Note    string `json:"note"`
}
type canvasData struct {
	Work        string                  `json:"workId"`
	Scope       string                  `json:"scope"`
	Through     string                  `json:"throughChapterId,omitempty"`
	Chapters    []canvasChapter         `json:"chapters"`
	Tracks      []canvasTrack           `json:"tracks"`
	Events      []canvasEvent           `json:"events"`
	Appearances []model.Appearance      `json:"appearances"`
	Threads     []model.NarrativeThread `json:"threads"`
	Turns       []canvasTurn            `json:"turns"`
	Prev        string                  `json:"prevCursor,omitempty"`
	Next        string                  `json:"nextCursor,omitempty"`
	Revision    string                  `json:"viewRevision"`
}

var canvasInvalid = errors.New("画布范围或选择无效，请重新选择")

func canvasHTTPQuery(c *app.RequestContext) canvasQuery {
	n, _ := strconv.Atoi(c.Query("limit"))
	q := canvasQuery{Scope: c.Query("scope"), Through: c.Query("throughChapterId"), From: c.Query("fromChapterId"), Plans: c.Query("includePlans") == "true", Limit: n}
	if ids := c.Query("focusIds"); ids != "" {
		q.Focus = strings.Split(ids, ",")
	}
	return q
}

func (a *API) StoryCanvas(_ context.Context, c *app.RequestContext) {
	q := canvasHTTPQuery(c)
	if ch := c.Param("chapter"); ch != "" {
		q.From = ch
		q.Limit = 1
	}
	var data any
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		w := c.Param("id")
		if event := c.Param("event"); event != "" {
			var ev model.Event
			if err := tx.Select("chapter_id").First(&ev, "work_id=? AND id=?", w, event).Error; err != nil {
				return err
			}
			q.From = ev.ChapterID
			q.Limit = 1
		}
		d, err := canvasProjection(tx, w, q)
		if err != nil {
			return err
		}
		data = d
		if ch := c.Param("chapter"); ch != "" && c.Query("start") == "" {
			b, err := loadBook(tx, w, ch, q.Through)
			if err != nil {
				return err
			}
			page := b.page()
			data = struct {
				canvasData
				Scenes        []sceneCard `json:"scenes"`
				Pending       []string    `json:"pending"`
				SceneRevision string      `json:"sceneRevision"`
			}{d, page.Scenes, page.Pending, page.Revision}
		}
		if ch := c.Param("chapter"); ch != "" && c.Query("start") != "" {
			start, a := strconv.Atoi(c.Query("start"))
			end, b := strconv.Atoi(c.Query("end"))
			if a != nil || b != nil || start < 0 || end <= start {
				return canvasInvalid
			}
			ids, err := selectionEvents(tx, d, ch, start, end)
			if err != nil {
				return err
			}
			data = map[string]any{"eventIds": ids}
		}
		if event := c.Param("event"); event != "" {
			data, err = canvasEvidence(tx, d, event)
		}
		return err
	})
	if errors.Is(err, canvasInvalid) {
		httperr.BadRequest(c, err.Error())
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		httperr.NotFound(c, "当前范围内没有该内容")
		return
	}
	if err != nil {
		httperr.Internal(c, "故事画布读取失败")
		return
	}
	c.JSON(200, data)
}

// Build the visible set before resolving times or grouping people. A hidden
// chapter cannot supply an anchor, participant, stage or thread outcome.
func canvasProjection(tx *gorm.DB, w string, q canvasQuery) (canvasData, error) {
	if q.Scope == "" {
		q.Scope = "author"
	}
	d := canvasData{Work: w, Scope: q.Scope, Chapters: []canvasChapter{}, Tracks: []canvasTrack{}, Events: []canvasEvent{}, Threads: []model.NarrativeThread{}, Turns: []canvasTurn{}, Appearances: []model.Appearance{}}
	limited := q.Scope == "through"
	if (!limited && q.Scope != "author") || limited && q.Through == "" || len(q.Focus) > 2 || q.Limit < 0 {
		return d, canvasInvalid
	}
	if q.Focus != nil && len(q.Focus) == 2 && q.Focus[0] == q.Focus[1] {
		return d, canvasInvalid
	}
	if q.Limit == 0 {
		q.Limit = 24
	}
	q.Limit = min(60, q.Limit)
	var work model.Work
	if err := tx.Select("id").First(&work, "id=?", w).Error; err != nil {
		return d, err
	}
	var chapters []model.Chapter
	if err := tx.Select("id,idx,title,summary").Where("work_id=?", w).Order("idx,id").Find(&chapters).Error; err != nil {
		return d, err
	}
	positions := map[string]int{}
	for i, ch := range chapters {
		positions[ch.ID] = i
	}
	if limited {
		i, ok := positions[q.Through]
		if !ok {
			return d, canvasInvalid
		}
		chapters = chapters[:i+1]
		d.Through = q.Through
	}
	start := 0
	if q.From != "" {
		i, ok := positions[q.From]
		if !ok || i >= len(chapters) {
			return d, canvasInvalid
		}
		start = i
	}
	end := min(start+q.Limit, len(chapters))
	if start > 0 {
		d.Prev = chapters[max(0, start-q.Limit)].ID
	}
	if end < len(chapters) {
		d.Next = chapters[end].ID
	}
	visible := map[string]bool{}
	window := map[string]bool{}
	byIdx := map[int]string{}
	for i, ch := range chapters {
		visible[ch.ID] = true
		byIdx[ch.Idx] = ch.ID
		if i >= start && i < end {
			window[ch.ID] = true
		}
	}
	summary := map[string]string{}
	var outlines []model.ChapterOutline
	if q.Plans {
		if err := tx.Select("chapter_id,beat,synopsis,theme").Where("work_id=?", w).Find(&outlines).Error; err != nil {
			return d, err
		}
		for _, o := range outlines {
			for _, text := range []string{o.Beat, o.Theme, o.Synopsis} {
				if strings.TrimSpace(text) != "" {
					summary[o.ChapterID] = text
					break
				}
			}
		}
	}
	var events []model.Event
	if err := tx.Where("work_id=?", w).Order("narrative_ord,created_at,id").Find(&events).Error; err != nil {
		return d, err
	}
	names := map[string]string{}
	var actual []model.Event
	var chapterEvents = map[string][]model.Event{}
	for _, e := range events {
		if !visible[e.ChapterID] || isPlan(e) && !q.Plans {
			continue
		}
		if e.Source == "confirm" || e.Source == "plan" {
			if summary[e.ChapterID] == "" {
				summary[e.ChapterID] = e.Summary
			}
			continue
		}
		names[e.ID] = e.Title
		actual = append(actual, e)
		chapterEvents[e.ChapterID] = append(chapterEvents[e.ChapterID], e)
	}
	for i := range actual {
		t := &actual[i].Story.Time
		if t.Anchor != "" && names[t.Anchor] == "" {
			*t = model.StoryTime{Mode: "unknown", Raw: "当前范围无法确定"}
		}
	}
	times, err := resolveTimes(actual)
	if err != nil {
		return d, err
	}
	var people []model.Character
	if err := tx.Select("id,name,status").Where("work_id=? AND status<>?", w, "ignored").Order("created_at,id").Find(&people).Error; err != nil {
		return d, err
	}
	allowed := map[string]bool{}
	for _, p := range people {
		allowed[p.ID] = true
	}
	used := map[string]bool{}
	var links []model.EventCharacter
	if err := tx.Where("event_id IN (?)", tx.Model(&model.Event{}).Select("id").Where("work_id=?", w)).Order("event_id,character_id").Find(&links).Error; err != nil {
		return d, err
	}
	actors := map[string][]string{}
	for _, l := range links {
		if _, ok := names[l.EventID]; ok && allowed[l.CharacterID] {
			actors[l.EventID] = append(actors[l.EventID], l.CharacterID)
			used[l.CharacterID] = true
		}
	}
	for _, e := range actual {
		for _, p := range e.Story.Mentions {
			used[p] = true
		}
	}
	var apps []model.Appearance
	if err := tx.Where("work_id=?", w).Order("chapter_id,character_id").Find(&apps).Error; err != nil {
		return d, err
	}
	for _, ap := range apps {
		if visible[ap.ChapterID] && allowed[ap.CharacterID] {
			used[ap.CharacterID] = true
			if window[ap.ChapterID] {
				d.Appearances = append(d.Appearances, ap)
			}
		}
	}
	var rels []model.Relation
	if err := tx.Where("work_id=?", w).Order("id").Find(&rels).Error; err != nil {
		return d, err
	}
	if err := attachStages(tx, w, rels); err != nil {
		return d, err
	}
	chapterNumbers := map[string]int{}
	for _, ch := range chapters {
		chapterNumbers[ch.ID] = ch.Idx
	}
	sceneTurns, err := readTurns(tx, w, chapterNumbers)
	if err != nil {
		return d, err
	}
	for _, r := range rels {
		if !allowed[r.FromID] || !allowed[r.ToID] {
			continue
		}
		if r.Kind != "" {
			used[r.FromID], used[r.ToID] = true, true
		}
		for _, t := range sceneTurns[r.ID] {
			used[r.FromID], used[r.ToID] = true, true
			if window[t.ChapterID] {
				d.Turns = append(d.Turns, canvasTurn{r.FromID, r.ToID, t.ChapterID, t.Value, t.SceneTitle + " · 场末 " + t.Note})
			}
		}
		for _, s := range r.Stages {
			key := s.ChapterID
			if key == "" {
				key = byIdx[s.FromChapter]
			}
			if !visible[key] {
				continue
			}
			used[r.FromID], used[r.ToID] = true, true
			if window[key] {
				d.Turns = append(d.Turns, canvasTurn{r.FromID, r.ToID, key, s.Value, s.Note})
			}
		}
	}
	for _, p := range people {
		if !limited || used[p.ID] {
			d.Tracks = append(d.Tracks, canvasTrack{p.ID, p.Name, p.Status == "pinned"})
		}
	}
	for _, id := range q.Focus {
		if !allowed[id] || limited && !used[id] {
			return d, canvasInvalid
		}
	}
	for _, ch := range chapters[start:end] {
		s := summary[ch.ID]
		if s == "" {
			s = ch.Summary
		}
		d.Chapters = append(d.Chapters, canvasChapter{ch.ID, ch.Idx, ch.Title, truncateRunes(s, 110)})
		for _, e := range chapterEvents[ch.ID] {
			a := actors[e.ID]
			if a == nil {
				a = []string{}
			}
			m := []string{}
			for _, p := range e.Story.Mentions {
				if allowed[p] && !slices.Contains(a, p) {
					m = append(m, p)
				}
			}
			ev := "unbound"
			if e.Story.Evidence != nil {
				ev = "unchecked"
			}
			tm := e.Story.Time
			if tm.Anchor != "" && names[tm.Anchor] == "" {
				tm = model.StoryTime{Mode: "unknown", Raw: "当前范围无法确定"}
			}
			match := e.Story.MatchState
			if limited {
				match = ""
			}
			d.Events = append(d.Events, canvasEvent{e.ID, ch.ID, e.NarrativeOrd, e.Title, truncateRunes(e.Summary, 300), e.Source, a, m, ev, tm, times[e.ID], names[tm.Anchor], e.Story.Line, e.Story.Place, match})
		}
	}
	threads, err := timelineThreads(tx, w, chapters)
	if err != nil {
		return d, err
	}
	for _, t := range threads {
		if t.PlantID == "" {
			t.PlantID = byIdx[t.PlantedChapter]
		}
		if !visible[t.PlantID] {
			continue
		}
		if len(t.Points) == 0 {
			t.Points = []model.ThreadPoint{{ChapterID: t.PlantID, Kind: "plant"}}
		}
		points := []model.ThreadPoint{}
		if limited {
			t.Status = "unknown"
			t.DueChapter = 0
			t.DueID = ""
			t.Version = 0
		}
		for _, p := range t.Points {
			if !visible[p.ChapterID] {
				continue
			}
			if _, ok := names[p.EventID]; !ok {
				p.EventID = ""
			}
			if limited && p.Kind == "resolve" {
				p.Inactive = false
			}
			points = append(points, p)
		}
		t.Points = points
		if !limited && t.DueID == "" {
			t.DueID = byIdx[t.DueChapter]
		}
		// Only return threads which intersect this window, keeping earlier
		// planting information for continuing threads.
		intersects := window[t.PlantID] || window[t.DueID]
		active := true
		for _, p := range points {
			if window[p.ChapterID] {
				intersects = true
			}
			if p.Kind == "resolve" && !p.Inactive && positions[p.ChapterID] < start {
				active = false
			}
		}
		if intersects || active && positions[t.PlantID] < end {
			d.Threads = append(d.Threads, t)
		}
	}
	d.Revision = digest(d)
	return d, nil
}

// Match an editor selection in one pass. Never fall back to a text search.
func selectionEvents(tx *gorm.DB, d canvasData, ch string, start, end int) ([]string, error) {
	var chapter model.Chapter
	if err := tx.Select("body").First(&chapter, "id=? AND work_id=?", ch, d.Work).Error; err != nil {
		return nil, err
	}
	var events []model.Event
	if err := tx.Select("id,story").Where("chapter_id=? AND work_id=?", ch, d.Work).Find(&events).Error; err != nil {
		return nil, err
	}
	body := []rune(chapter.Body)
	version := digest(chapter.Body)
	matches := map[string]bool{}
	for _, e := range events {
		ev := e.Story.Evidence
		if ev == nil || ev.Hash != version || ev.Start < 0 || ev.Start > start {
			continue
		}
		n := len([]rune(ev.Quote))
		if ev.Start <= len(body)-n && ev.Start+n >= end && string(body[ev.Start:ev.Start+n]) == ev.Quote {
			matches[e.ID] = true
		}
	}
	ids := []string{}
	for _, e := range d.Events {
		if matches[e.ID] {
			ids = append(ids, e.ID)
		}
	}
	return ids, nil
}

type canvasExcerpt struct {
	State   string `json:"state"`
	Chapter string `json:"chapterId"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Quote   string `json:"quote"`
	Prefix  string `json:"prefix"`
	Suffix  string `json:"suffix"`
	Version string `json:"bodyVersion"`
}

func canvasEvidence(tx *gorm.DB, d canvasData, key string) (canvasExcerpt, error) {
	var out canvasExcerpt
	for _, e := range d.Events {
		if e.ID != key {
			continue
		}
		var row model.Event
		if err := tx.First(&row, "work_id=? AND id=?", d.Work, key).Error; err != nil {
			return out, err
		}
		out.Chapter = e.ChapterID
		out.State = "unbound"
		ev := row.Story.Evidence
		if ev == nil {
			return out, nil
		}
		var ch model.Chapter
		if err := tx.Select("body").First(&ch, "work_id=? AND id=?", d.Work, e.ChapterID).Error; err != nil {
			return out, err
		}
		out.State = "stale"
		out.Version = digest(ch.Body)
		body := []rune(ch.Body)
		n := len([]rune(ev.Quote))
		if ev.Hash != out.Version || ev.Start < 0 || n == 0 || ev.Start > len(body)-n || string(body[ev.Start:ev.Start+n]) != ev.Quote {
			return out, nil
		}
		out.State = "bound"
		out.Start = ev.Start
		out.End = ev.Start + n
		out.Quote = truncateRunes(ev.Quote, 400)
		out.Prefix = string(body[max(0, out.Start-55):out.Start])
		out.Suffix = string(body[out.End:min(len(body), out.End+55)])
		return out, nil
	}
	return out, gorm.ErrRecordNotFound
}
