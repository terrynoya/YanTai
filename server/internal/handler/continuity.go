package handler

import (
	"context"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/ledger"
	"noveleditor/server/internal/model"
	"noveleditor/server/internal/places"
)

type timelineBeat struct {
	ChapterID string   `json:"chapterId"`
	Idx       int      `json:"idx"`
	Title     string   `json:"title"`
	Count     int      `json:"count"`
	Event     string   `json:"event"`
	Facts     []string `json:"facts"`
}

type timelineLane struct {
	CharacterID string         `json:"characterId"`
	Name        string         `json:"name"`
	Beats       []timelineBeat `json:"beats"`
}

type timelineEvent struct {
	Label string `json:"label"`
	model.Event
	ActorIDs []string `json:"actorIds"`
	Place    string   `json:"place"`
}

type timelineChapter struct {
	Events  []timelineEvent `json:"events"`
	ID      string          `json:"id"`
	Idx     int             `json:"idx"`
	Title   string          `json:"title"`
	Status  string          `json:"status"`
	Summary string          `json:"summary"`
	EventID string          `json:"eventId"`
	Place   string          `json:"place"`
}

type placeView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Chapters []int  `json:"chapters"`
}

type proposalView struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind"`
	Status    string            `json:"status"`
	Text      string            `json:"text"`
	Chapter   int               `json:"chapter"`
	ChapterID string            `json:"chapterId,omitempty"`
	Payload   ledger.Payload    `json:"payload"`
	Fork      *sceneForkPayload `json:"fork,omitempty"`
}

func viewProposal(p model.PendingProposal, nameOf map[string]string) proposalView {
	v := proposalView{
		ID: p.ID, Kind: p.Kind, Status: p.Status, Text: formatProposalText(p, nameOf),
		Chapter: proposalChapterIdx(p), ChapterID: p.ChapterID,
		Payload: ledger.DecodePayload(p.PayloadJSON),
	}
	if p.Kind == "scene_fork" {
		if fork, ok := parseSceneFork(p.PayloadJSON); ok {
			v.Fork = &fork
		}
	}
	return v
}

func (a *API) AdmitChapter(ch model.Chapter) map[string]int {
	out := map[string]int{"events": 0, "ledger": 0, "proposals": 0, "places": 0, "threads": 0}
	a.indexAppearances(ch)
	now := time.Now()
	var apps []model.Appearance
	a.DB.Where("chapter_id = ?", ch.ID).Find(&apps)
	var ev model.Event
	if err := a.DB.Where("chapter_id = ? AND source = ?", ch.ID, "confirm").Order("created_at, id").First(&ev).Error; err != nil {
		ev = model.Event{
			ID: id.New(), WorkID: ch.WorkID, ChapterID: ch.ID, Idx: ch.Idx,
			Title: ch.Title, Summary: ch.Summary, Source: "confirm",
			CreatedAt: now, UpdatedAt: now,
		}
		_ = a.DB.Create(&ev).Error
		out["events"] = 1
	} else {
		ev.Title = ch.Title
		ev.Summary = ch.Summary
		ev.Idx = ch.Idx
		ev.UpdatedAt = now
		_ = a.DB.Save(&ev).Error
	}
	a.DB.Where("event_id = ?", ev.ID).Delete(&model.EventCharacter{})
	seen := map[string]bool{}
	var appIn []ledger.Appearance
	for _, ap := range apps {
		if ap.Count <= 0 || seen[ap.CharacterID] {
			continue
		}
		seen[ap.CharacterID] = true
		_ = a.DB.Create(&model.EventCharacter{EventID: ev.ID, CharacterID: ap.CharacterID}).Error
		appIn = append(appIn, ledger.Appearance{CharacterID: ap.CharacterID, Count: ap.Count})
		var exist model.StateLedger
		q := a.DB.Where("work_id = ? AND character_id = ? AND chapter_id = ? AND field = ? AND status = ?",
			ch.WorkID, ap.CharacterID, ch.ID, "present", "active").First(&exist)
		if q.Error != nil {
			_ = a.DB.Create(&model.StateLedger{
				ID: id.New(), WorkID: ch.WorkID, CharacterID: ap.CharacterID, ChapterID: ch.ID,
				Field: "present", Value: "出场", FromChapter: ch.Idx, Source: "canon", Status: "active",
				CreatedAt: now,
			}).Error
			out["ledger"]++
		}
	}
	foundPlaces := places.Extract(ch.Body)
	var locID string
	for _, name := range foundPlaces {
		var loc model.Location
		if a.DB.Where("work_id = ? AND name = ?", ch.WorkID, name).First(&loc).Error != nil {
			loc = model.Location{ID: id.New(), WorkID: ch.WorkID, Name: name, AliasesJSON: "[]", CreatedAt: now}
			_ = a.DB.Create(&loc).Error
			out["places"]++
		}
		if locID == "" {
			locID = loc.ID
		}
		var fact model.StateLedger
		if a.DB.Where("work_id = ? AND chapter_id = ? AND field = ? AND value = ? AND status = ?",
			ch.WorkID, ch.ID, "place", name, "active").First(&fact).Error != nil {
			_ = a.DB.Create(&model.StateLedger{
				ID: id.New(), WorkID: ch.WorkID, ChapterID: ch.ID,
				Field: "place", Value: name, FromChapter: ch.Idx, Source: "canon", Status: "active",
				CreatedAt: now,
			}).Error
			out["ledger"]++
		}
	}
	if locID != "" && ev.LocationID == "" {
		ev.LocationID = locID
		_ = a.DB.Save(&ev).Error
	}
	if cue := threadCue(ch.Body); cue != "" {
		payload := ledger.EncodeThread(cue, ch.Idx, ch.Idx+1)
		var exist model.PendingProposal
		if a.DB.Where("work_id = ? AND kind = ? AND payload_json = ?", ch.WorkID, "thread", payload).First(&exist).Error != nil {
			_ = a.DB.Create(&model.PendingProposal{
				ID: id.New(), WorkID: ch.WorkID, ChapterID: ch.ID, Kind: "thread",
				PayloadJSON: payload, Status: "pending", CreatedAt: now,
			}).Error
			out["threads"]++
			out["proposals"]++
		}
	}
	for _, pair := range ledger.CoAppears(appIn) {
		payload := ledger.EncodeCoAppear(pair.LeftID, pair.RightID, ch.Idx)
		var exist model.PendingProposal
		if a.DB.Where("work_id = ? AND kind = ? AND payload_json = ?", ch.WorkID, "coappear", payload).First(&exist).Error == nil {
			continue
		}
		_ = a.DB.Create(&model.PendingProposal{
			ID: id.New(), WorkID: ch.WorkID, ChapterID: ch.ID, Kind: "coappear",
			PayloadJSON: payload, Status: "pending", CreatedAt: now,
		}).Error
		out["proposals"]++
	}
	return out
}

func threadCue(body string) string {
	switch {
	case strings.Contains(body, "见面再说"):
		return "见面再说"
	case strings.Contains(body, "回头再说"):
		return "回头再说"
	case strings.Contains(body, "改日"):
		return "改日再谈"
	case strings.Contains(body, "明天"):
		return "明天的约定"
	default:
		return ""
	}
}

func (a *API) backfillCanon(workID string) {
	var chs []model.Chapter
	a.DB.Where("work_id = ? AND status = ?", workID, "confirmed").Order("idx asc").Find(&chs)
	for _, ch := range chs {
		a.AdmitChapter(ch)
	}
	a.pruneBadPlaces(workID)
}

func (a *API) pruneBadPlaces(workID string) {
	var locs []model.Location
	a.DB.Where("work_id = ?", workID).Find(&locs)
	for _, l := range locs {
		if places.Keep(l.Name) {
			continue
		}
		_ = a.DB.Where("work_id = ? AND field = ? AND value = ?", workID, "place", l.Name).Delete(&model.StateLedger{}).Error
		_ = a.DB.Model(&model.Event{}).Where("work_id = ? AND location_id = ?", workID, l.ID).Update("location_id", "").Error
		_ = a.DB.Delete(&model.Location{}, "id = ?", l.ID).Error
	}
}

func (a *API) GetTimeline(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	a.backfillCanon(work.ID)
	var chapters []model.Chapter
	a.DB.Where("work_id = ?", work.ID).Order("idx asc").Find(&chapters)
	var events []model.Event
	a.DB.Where("work_id = ?", work.ID).Order("idx, created_at, id").Find(&events)
	var links []model.EventCharacter
	a.DB.Where("event_id IN (?)", a.DB.Model(&model.Event{}).Select("id").Where("work_id = ?", work.ID)).Order("character_id").Find(&links)
	actors := map[string][]string{}
	for _, link := range links {
		actors[link.EventID] = append(actors[link.EventID], link.CharacterID)
	}
	var locs []model.Location
	a.DB.Where("work_id = ?", work.ID).Order("name asc").Find(&locs)
	locName := map[string]string{}
	for _, l := range locs {
		locName[l.ID] = l.Name
	}
	evByCh := map[string][]timelineEvent{}
	eventViews := make([]timelineEvent, 0, len(events))
	for _, e := range events {
		place := locName[e.LocationID]
		label := strings.TrimSpace(e.Title)
		if label == "" {
			label = "事件"
		}
		runes := []rune(label)
		if len(runes) > 10 {
			label = string(runes[:10]) + "…"
		}
		if e.Source == "plan" {
			label = "计划·" + label
		}
		view := timelineEvent{Event: e, ActorIDs: actors[e.ID], Place: place, Label: label}
		eventViews = append(eventViews, view)
		evByCh[e.ChapterID] = append(evByCh[e.ChapterID], view)
	}
	var cols []timelineChapter
	for _, ch := range chapters {
		col := timelineChapter{ID: ch.ID, Idx: ch.Idx, Title: ch.Title, Status: ch.Status, Summary: ch.Summary}
		col.Events = evByCh[ch.ID]
		// Keep a representative event for older clients, preferring confirmed text.
		for _, e := range col.Events {
			if col.EventID == "" || e.Source == "confirm" {
				col.EventID, col.Place = e.ID, e.Place
				if e.Source == "confirm" {
					break
				}
			}
		}
		cols = append(cols, col)
	}
	var chars []model.Character
	a.DB.Where("work_id = ? AND status <> ?", work.ID, "ignored").Order("created_at asc").Find(&chars)
	var apps []model.Appearance
	a.DB.Where("work_id = ?", work.ID).Find(&apps)
	appMap := map[string]map[string]model.Appearance{}
	for _, ap := range apps {
		if appMap[ap.CharacterID] == nil {
			appMap[ap.CharacterID] = map[string]model.Appearance{}
		}
		appMap[ap.CharacterID][ap.ChapterID] = ap
	}
	var facts []model.StateLedger
	a.DB.Where("work_id = ? AND status = ?", work.ID, "active").Find(&facts)
	names := map[string]string{}
	for _, ch := range chars {
		names[ch.ID] = ch.Name
	}
	var relations []model.Relation
	a.DB.Where("work_id = ?", work.ID).Find(&relations)
	byRelation := map[string]model.Relation{}
	for _, r := range relations {
		byRelation[r.ID] = r
	}
	factMap := map[string][]string{}
	for _, f := range facts {
		if f.Field == "present" {
			continue
		}
		if r, ok := byRelation[f.RelationID]; ok && f.Field == "relation" {
			for id, other := range map[string]string{r.FromID: r.ToID, r.ToID: r.FromID} {
				if names[other] != "" {
					key := id + "|" + f.ChapterID
					factMap[key] = append(factMap[key], "与"+names[other]+f.Value)
				}
			}
		} else if f.CharacterID != "" {
			key := f.CharacterID + "|" + f.ChapterID
			factMap[key] = append(factMap[key], f.Value)
		}
	}
	var lanes []timelineLane
	for _, ch := range chars {
		lane := timelineLane{CharacterID: ch.ID, Name: ch.Name}
		byCh := appMap[ch.ID]
		for _, col := range cols {
			ap, ok := byCh[col.ID]
			values := factMap[ch.ID+"|"+col.ID]
			if !ok && len(values) == 0 {
				continue
			}
			evTitle := ""
			for _, e := range col.Events {
				if e.ID == col.EventID {
					evTitle = e.Title
					break
				}
			}
			lane.Beats = append(lane.Beats, timelineBeat{
				ChapterID: col.ID, Idx: col.Idx, Title: col.Title,
				Count: ap.Count, Event: evTitle,
				Facts: values,
			})
		}
		if len(lane.Beats) > 0 {
			lanes = append(lanes, lane)
		}
	}
	var pending int64
	a.DB.Model(&model.PendingProposal{}).Where("work_id = ? AND status = ?", work.ID, "pending").Count(&pending)
	var pendingList []model.PendingProposal
	a.DB.Where("work_id = ? AND status = ?", work.ID, "pending").Order("created_at asc").Limit(20).Find(&pendingList)
	var proposalItems []proposalView
	for _, p := range pendingList {
		proposalItems = append(proposalItems, viewProposal(p, names))
	}
	var threads []model.NarrativeThread
	a.DB.Where("work_id = ?", work.ID).Order("planted_chapter asc").Find(&threads)
	placeCh := map[string][]int{}
	var placeFacts []model.StateLedger
	a.DB.Where("work_id = ? AND field = ? AND status = ?", work.ID, "place", "active").Find(&placeFacts)
	idxOf := map[string]int{}
	for _, ch := range chapters {
		idxOf[ch.ID] = ch.Idx
	}
	for _, f := range placeFacts {
		if idxOf[f.ChapterID] > 0 {
			placeCh[f.Value] = append(placeCh[f.Value], idxOf[f.ChapterID])
		}
	}
	for i := range cols {
		if cols[i].Place != "" {
			continue
		}
		for _, f := range placeFacts {
			if f.ChapterID == cols[i].ID && places.Keep(f.Value) {
				cols[i].Place = f.Value
				break
			}
		}
	}
	var placeViews []placeView
	for _, l := range locs {
		if !places.Keep(l.Name) {
			continue
		}
		placeViews = append(placeViews, placeView{ID: l.ID, Name: l.Name, Chapters: placeCh[l.Name]})
	}
	c.JSON(consts.StatusOK, map[string]any{
		"chapters":      cols,
		"lanes":         lanes,
		"events":        eventViews,
		"proposalCount": pending,
		"proposals":     proposalItems,
		"threads":       threads,
		"places":        placeViews,
	})
}

func (a *API) ListProposals(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var list []model.PendingProposal
	a.DB.Where("work_id = ? AND status = ?", work.ID, "pending").Order("created_at asc").Find(&list)
	nameOf := map[string]string{}
	var chars []model.Character
	a.DB.Where("work_id = ?", work.ID).Find(&chars)
	for _, ch := range chars {
		nameOf[ch.ID] = ch.Name
	}
	var items []proposalView
	for _, p := range list {
		items = append(items, viewProposal(p, nameOf))
	}
	c.JSON(consts.StatusOK, map[string]any{"items": items})
}

func (a *API) AcceptProposal(ctx context.Context, c *app.RequestContext) {
	var p model.PendingProposal
	if err := a.DB.First(&p, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "建议不存在")
		return
	}
	if p.Status != "pending" {
		httperr.BadRequest(c, "该建议已处理")
		return
	}
	var req struct {
		Ords []int `json:"ords"`
	}
	_ = c.BindAndValidate(&req)
	if p.Kind == "scene_fork" {
		if err := a.applySceneFork(p, req.Ords); err != nil {
			httperr.BadRequest(c, err.Error())
			return
		}
		closed := len(req.Ords) == 0
		if closed {
			p.Status = "accepted"
			_ = a.DB.Save(&p).Error
		}
		c.JSON(consts.StatusOK, map[string]any{"ok": true, "kind": "scene_fork", "closed": closed})
		return
	}
	pl := ledger.DecodePayload(p.PayloadJSON)
	now := time.Now()
	if p.Kind == "thread" && strings.TrimSpace(pl.Title) != "" {
		_ = a.DB.Create(&model.NarrativeThread{
			ID: id.New(), WorkID: p.WorkID, Title: pl.Title, Kind: "hook",
			PlantedChapter: pl.Chapter, DueChapter: pl.Due, Status: "open", CreatedAt: now,
		}).Error
	}
	if p.Kind == "coappear" && pl.LeftID != "" && pl.RightID != "" {
		var exist model.Relation
		err := a.DB.Where("work_id = ? AND from_id = ? AND to_id = ? AND kind = ?", p.WorkID, pl.LeftID, pl.RightID, "共同出场").First(&exist).Error
		if err != nil {
			_ = a.DB.Where("work_id = ? AND from_id = ? AND to_id = ? AND kind = ?", p.WorkID, pl.RightID, pl.LeftID, "共同出场").First(&exist).Error
		}
		if exist.ID == "" {
			rel := model.Relation{
				ID: id.New(), WorkID: p.WorkID, FromID: pl.LeftID, ToID: pl.RightID,
				Kind: "共同出场", Note: "第" + itoa(pl.Chapter) + "章确认稿", CreatedAt: now, UpdatedAt: now,
			}
			_ = a.DB.Create(&rel).Error
			_ = a.DB.Create(&model.StateLedger{
				ID: id.New(), WorkID: p.WorkID, RelationID: rel.ID, ChapterID: p.ChapterID,
				Field: "relation", Value: "共同出场", FromChapter: pl.Chapter, Source: "author", Status: "active",
				CreatedAt: now,
			}).Error
		}
	}
	p.Status = "accepted"
	_ = a.DB.Save(&p).Error
	c.JSON(consts.StatusOK, map[string]any{"ok": true})
}

func (a *API) RejectProposal(ctx context.Context, c *app.RequestContext) {
	var p model.PendingProposal
	if err := a.DB.First(&p, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "建议不存在")
		return
	}
	p.Status = "rejected"
	_ = a.DB.Save(&p).Error
	c.JSON(consts.StatusOK, map[string]any{"ok": true})
}

func (a *API) ledgerForPrompt(workID string, chapterIdx int, charIDs []string) []model.StateLedger {
	var list []model.StateLedger
	a.DB.Where("work_id = ? AND status = ? AND from_chapter < ?", workID, "active", chapterIdx).Order("from_chapter asc").Find(&list)
	if len(charIDs) == 0 {
		return list
	}
	want := map[string]bool{}
	for _, id := range charIDs {
		want[id] = true
	}
	var rels []model.Relation
	a.DB.Where("work_id = ?", workID).Find(&rels)
	relOK := map[string]bool{}
	for _, r := range rels {
		if want[r.FromID] || want[r.ToID] {
			relOK[r.ID] = true
		}
	}
	var out []model.StateLedger
	for _, f := range list {
		if f.Field == "place" || want[f.CharacterID] || relOK[f.RelationID] {
			out = append(out, f)
		}
	}
	return out
}

func (a *API) CreateNarrativeThread(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		Title   string `json:"title"`
		Planted int    `json:"plantedChapter"`
		Due     int    `json:"dueChapter"`
	}
	if err := c.BindAndValidate(&req); err != nil || strings.TrimSpace(req.Title) == "" {
		httperr.BadRequest(c, "请填写线索标题")
		return
	}
	th := model.NarrativeThread{
		ID: id.New(), WorkID: work.ID, Title: strings.TrimSpace(req.Title), Kind: "hook",
		PlantedChapter: req.Planted, DueChapter: req.Due, Status: "open", CreatedAt: time.Now(),
	}
	if err := a.DB.Create(&th).Error; err != nil {
		httperr.Internal(c, "创建线索失败")
		return
	}
	c.JSON(consts.StatusCreated, th)
}

func (a *API) ResolveThread(ctx context.Context, c *app.RequestContext) {
	var th model.NarrativeThread
	if err := a.DB.First(&th, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "线索不存在")
		return
	}
	th.Status = "resolved"
	if err := a.DB.Save(&th).Error; err != nil {
		httperr.Internal(c, "更新线索失败")
		return
	}
	c.JSON(consts.StatusOK, th)
}

func (a *API) DeferThread(ctx context.Context, c *app.RequestContext) {
	var th model.NarrativeThread
	if err := a.DB.First(&th, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "线索不存在")
		return
	}
	var req struct {
		By int `json:"by"`
	}
	_ = c.BindAndValidate(&req)
	if req.By <= 0 {
		req.By = 1
	}
	if req.By > 20 {
		req.By = 20
	}
	if th.DueChapter <= 0 {
		th.DueChapter = th.PlantedChapter + req.By
	} else {
		th.DueChapter += req.By
	}
	if err := a.DB.Save(&th).Error; err != nil {
		httperr.Internal(c, "延后线索失败")
		return
	}
	c.JSON(consts.StatusOK, th)
}

func (a *API) threadsForPrompt(workID string, chapterIdx int) []model.NarrativeThread {
	var list []model.NarrativeThread
	a.DB.Where("work_id = ? AND status = ?", workID, "open").Order("due_chapter asc").Find(&list)
	var out []model.NarrativeThread
	for _, th := range list {
		if th.PlantedChapter >= chapterIdx {
			continue
		}
		// 到期/逾期，或未填到期但已种下：写作本章须看到
		if th.DueChapter <= 0 || th.DueChapter <= chapterIdx {
			out = append(out, th)
		}
	}
	return out
}
