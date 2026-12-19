package handler

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
	"sort"
	"strings"
)

type scenePart struct {
	span
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Tension int    `json:"tension"`
}
type sceneCommand struct {
	Target   string          `json:"targetChapterId"`
	Ord      int             `json:"ord"`
	Time     model.StoryTime `json:"time"`
	move     *timelineInput
	Op       string             `json:"op"`
	Chapter  string             `json:"chapterId"`
	Through  string             `json:"throughChapterId"`
	Revision string             `json:"revision"`
	Scene    string             `json:"sceneId"`
	Event    string             `json:"eventId"`
	Role     string             `json:"role"`
	Label    string             `json:"readerLabel"`
	ID       string             `json:"id"`
	Parts    []scenePart        `json:"parts"`
	Order    []string           `json:"order"`
	Edges    []model.EventCause `json:"edges"`
	Remove   []string           `json:"remove"`
	Relation string             `json:"relationId"`
	Kind     string             `json:"kind"`
	Note     string             `json:"note"`
}

func planScene(tx *gorm.DB, w string, in sceneCommand, save bool) (relationPreview, error) {
	p := relationPreview{work: w, scene: &in, Impact: "仅更新故事结构，正文与原时间线定位保持不变"}
	b, err := loadBook(tx, w, in.Chapter, in.Through)
	if err != nil {
		return p, err
	}
	p.version = digest(b)
	if p.version != in.Revision {
		return p, errPreviewChanged
	}
	p.Label = fmt.Sprintf("第 %d 章 · ", b.Chapter.Idx)
	var target model.SceneUnit
	rows := b.rows()
	for _, s := range rows {
		if s.ID == in.Scene {
			target = s
		}
	}
	if in.Scene != "" && target.ID == "" {
		return p, canvasInvalid
	}
	p.Before = target.Title
	events := b.events()
	event := events[in.Event]
	switch in.Op {
	case "move_chapter", "move_story_time":
		if event.Source != "planned" || in.Through != "" {
			return p, canvasInvalid
		}
		state, e := currentHistory(tx, w)
		if e != nil {
			return p, e
		}
		if !save {
			in.move = &timelineInput{RequestID: id.New(), EventID: in.Event, BaseRevision: state.revision(), Op: in.Op, ChapterID: in.Target, Ord: in.Ord, Story: model.StoryDetail{Time: in.Time}}
		}
		if in.move == nil || state.revision() != in.move.BaseRevision {
			return p, errPreviewChanged
		}
		var out timelineResult
		if e := applyTimeline(tx, w, *in.move, !save, &out); e != nil {
			return p, e
		}
		in.move.PreviewHash = out.PreviewHash
		p.Label += "移动计划 · " + event.Title
		p.Before = fmt.Sprintf("第 %d 章", event.Idx)
		p.After = fmt.Sprintf("第 %d 章 · 顺序 %d（故事时间不变）", b.idx(in.Target), in.Ord)
		if in.Op == "move_story_time" {
			p.After = fmt.Sprintf("章序不变 · %s %v", in.Time.Clock, in.Time.Raw)
			if in.Time.Start != nil {
				p.Note = fmt.Sprintf("目标刻度 %d", *in.Time.Start)
			}
		}
		p.Impact = strings.Join(out.Impact, "；") + " · 只写时间线移动记录，可从时间线撤销。正文不变。"
	case "split", "bind":
		p.Label += "核实正文范围"
		if len(in.Parts) == 0 || len(in.Parts) > 100 || in.Op == "bind" && (target.ID == "" || len(in.Parts) != 1) || in.Op == "split" && in.Scene != "" {
			return p, canvasInvalid
		}
		body := []rune(b.Chapter.Body)
		var used []span
		next := 0
		for _, s := range rows {
			next = max(next, s.Ord+1)
			if s.ID == in.Scene {
				continue
			}
			if s.BodyEnd > s.BodyStart && s.BodyStart >= 0 && s.BodyEnd <= len(body) {
				used = append(used, span{s.BodyStart, s.BodyEnd})
			}
		}
		sort.SliceStable(in.Parts, func(i, j int) bool { return in.Parts[i].Start < in.Parts[j].Start })
		for i, r := range in.Parts {
			if r.Start < 0 || r.End <= r.Start || r.End > len(body) || strings.TrimSpace(string(body[r.Start:r.End])) == "" || r.Tension < 0 || r.Tension > 5 {
				return p, errors.New("请选择非空且未越界的正文，张力可留空或填 1–5")
			}
			for _, u := range used {
				if r.Start < u.End && u.Start < r.End {
					return p, errors.New("场景范围重叠，请调整边界或先解绑旧范围")
				}
			}
			used = append(used, r.span)
			s := target
			if in.Op == "split" {
				if strings.TrimSpace(r.Title) == "" || len([]rune(r.Title)) > 80 {
					return p, errors.New("请填写 80 字以内的场景标题")
				}
				s = model.SceneUnit{ID: id.New(), WorkID: w, ChapterID: in.Chapter, Ord: next + i, Title: r.Title, Summary: r.Summary, Status: "draft", Tension: r.Tension, CastJSON: "[]", PlacesJSON: "[]", TagsJSON: "[]"}
			}
			s.BodyStart, s.BodyEnd = r.Start, r.End
			text := body[r.Start:r.End]
			p.After += fmt.Sprintf("%s [%d,%d)「%s … %s」%s\n", s.Title, r.Start, r.End, string(text[:min(14, len(text))]), string(text[max(0, len(text)-14):]), s.Summary)
			if save {
				if err := tx.Save(&s).Error; err != nil {
					return p, err
				}
				if err := tx.Where("scene_id=? AND work_id=?", s.ID, w).Delete(&model.SceneBinding{}).Error; err != nil {
					return p, err
				}
				link := model.SceneBinding{ID: id.New(), WorkID: w, ChapterID: in.Chapter, SceneID: s.ID, BodyDigest: digest(b.Chapter.Body), QuoteDigest: digest(string(text)), Prefix: string(body[max(0, r.Start-18):r.Start]), Suffix: string(body[r.End:min(len(body), r.End+18)])}
				if err := tx.Create(&link).Error; err != nil {
					return p, err
				}
			}
		}
		p.Evidence = "已保存正文 · 码点区间"
		for _, g := range gaps(body, used) {
			p.Evidence += fmt.Sprintf(" · 未覆盖 %d–%d", g.Start, g.End)
		}
	case "outline":
		if target.ID == "" || target.Status == "locked" || len(in.Parts) != 1 {
			return p, errors.New("请选择未锁定的场景")
		}
		part := in.Parts[0]
		if strings.TrimSpace(part.Title) == "" || len([]rune(part.Title)) > 80 || part.Tension < 0 || part.Tension > 5 {
			return p, canvasInvalid
		}
		p.Label += "调整场景提纲"
		p.Before = fmt.Sprintf("%s · %s · 张力 %d", target.Title, target.Summary, target.Tension)
		p.After = fmt.Sprintf("%s · %s · 张力 %d", part.Title, part.Summary, part.Tension)
		p.Impact = "仅调整本场提纲和张力，0 表示未设。原文、绑定和场序不动。"
		if save {
			err = tx.Model(&target).Updates(map[string]any{"title": part.Title, "summary": part.Summary, "tension": part.Tension}).Error
		}
	case "unbind":
		if target.ID == "" || target.BodyEnd <= target.BodyStart {
			return p, canvasInvalid
		}
		p.Label += "解除正文绑定"
		p.After = "保留场景，清除定位范围"
		if save {
			if err := tx.Where("scene_id=? AND work_id=?", target.ID, w).Delete(&model.SceneBinding{}).Error; err != nil {
				return p, err
			}
			err = tx.Model(&target).Updates(map[string]any{"body_start": 0, "body_end": 0}).Error
		}
	case "present":
		roles := map[string]string{"occurrence": "发生", "discovery": "发现", "mention": "提及", "flashback": "回放"}
		if target.ID == "" || event.ID == "" || roles[in.Role] == "" || len([]rune(in.Label)) > 180 {
			return p, canvasInvalid
		}
		if in.Role == "occurrence" && event.Chapter != in.Chapter {
			return p, errors.New("主呈现必须与事件同章")
		}
		if in.Role != "occurrence" && strings.TrimSpace(in.Label) == "" {
			return p, errors.New("请填写读者在此处可见的一句话")
		}
		ord := 0
		for _, l := range b.Presentations {
			if l.EventID == in.Event && l.Role == in.Role && (in.Role == "occurrence" || l.SceneID == in.Scene) {
				return p, errors.New("已有相同呈现或主呈现，请先解除")
			}
			if l.SceneID == in.Scene {
				ord = max(ord, l.Ord+1)
			}
		}
		p.Label += "关联事件"
		p.After = roles[in.Role] + " · " + event.Title
		p.Evidence = in.Label
		if save {
			err = tx.Create(&model.EventPresentation{ID: id.New(), WorkID: w, SceneID: in.Scene, EventID: in.Event, Role: in.Role, ReaderLabel: in.Label, Ord: ord}).Error
		}
	case "detach":
		var found model.EventPresentation
		for _, l := range b.Presentations {
			if l.SceneID == target.ID && l.ID == in.ID {
				found = l
			}
		}
		if found.ID == "" {
			return p, canvasInvalid
		}
		p.Label += "解除呈现"
		p.After = "保留事件 · " + found.ReaderLabel
		if save {
			err = tx.Delete(&found).Error
		}
	case "order":
		p.Label += "同章编排"
		if len(rows) != len(in.Order) || len(rows) == 0 {
			return p, canvasInvalid
		}
		p.Evidence, err = orderImpact(tx, w, in.Chapter, in.Order, rows)
		if err != nil {
			return p, err
		}
		pool := map[string]model.SceneUnit{}
		for _, s := range rows {
			pool[s.ID] = s
			p.Before += s.Title + " → "
		}
		for i, k := range in.Order {
			s, ok := pool[k]
			if !ok {
				return p, canvasInvalid
			}
			delete(pool, k)
			if s.Status == "locked" && rows[i].ID != k {
				return p, errors.New("锁定场不可移动，请保留原位置")
			}
			p.After += s.Title + " → "
			if rows[i].ID != k {
				p.Note += fmt.Sprintf("第 %d 场改为「%s」，场前状态需复核。", i+1, s.Title)
			}
			if save && s.Ord != i {
				if err := tx.Model(&s).Update("ord", i).Error; err != nil {
					return p, err
				}
			}
		}
		p.Before = strings.TrimSuffix(p.Before, " → ")
		p.After = strings.TrimSuffix(p.After, " → ")
		p.Impact = "重新计算场前、场后与后续关系。成稿段落及绑定区间不移动，请核对原文字序。"
	case "turn", "remove_turn":
		if target.ID == "" || in.Event != "" && event.ID == "" {
			return p, canvasInvalid
		}
		if in.Op == "turn" && (strings.TrimSpace(in.Kind) == "" || len([]rune(in.Kind)) > 80) {
			return p, errRelationInput
		}
		g, e := projectRelations(tx, w, b.Chapter.ID, "", nil, 1)
		if e != nil {
			return p, e
		}
		var line relationGraphEdge
		for _, v := range g.Edges {
			if v.ID == in.Relation {
				line = v
			}
		}
		if line.ID == "" {
			return p, canvasInvalid
		}
		names := map[string]string{}
		for _, actor := range g.Tracks {
			names[actor.ID] = actor.Name
		}
		p.Label += target.Title + " · " + names[line.From] + " → " + names[line.To]
		p.Before = stateAt(line, target, true)
		p.After = strings.TrimSpace(in.Kind)
		p.Note = in.Note
		var old model.SceneRelationTurn
		for _, t := range b.Turns {
			if t.SceneID == target.ID && t.RelationID == in.Relation && t.Status == "active" {
				old = t
			}
		}
		if old.ID != in.ID || in.Op == "remove_turn" && in.ID == "" {
			return p, errStageConflict
		}
		if old.ID != "" {
			p.Before = old.Kind
		}
		if in.Op == "remove_turn" {
			p.After = "解除转折，沿用场前状态"
		}
		p.Evidence = "独立记录"
		if in.Event != "" {
			p.Evidence = fmt.Sprintf("第 %d 章 · %s", event.Idx, event.Title)
		}
		p.Impact = "从本场末开始，延续至下一转折。明确章末记录优先，正文不变。"
		if save {
			if old.ID != "" {
				if err := tx.Model(&old).Update("status", "superseded").Error; err != nil {
					return p, err
				}
			}
			if in.Op == "turn" {
				err = tx.Create(&model.SceneRelationTurn{ID: id.New(), WorkID: w, SceneID: target.ID, RelationID: line.ID, SourceEventID: in.Event, Kind: p.After, Note: in.Note, Status: "active", ReplacesID: old.ID}).Error
			}
		}
	case "causes":
		p.Label += "事件因果"
		err = editCauses(tx, &b, &p, in, save)
	default:
		return p, canvasInvalid
	}
	return p, err
}

func editCauses(tx *gorm.DB, b *sceneBook, p *relationPreview, in sceneCommand, save bool) error {
	if n := len(in.Edges) + len(in.Remove); n == 0 || n > 100 {
		return canvasInvalid
	}
	events := b.events()
	remove := map[string]bool{}
	for _, k := range in.Remove {
		remove[k] = true
	}
	adj := map[string][]string{}
	pairs := map[[2]string]bool{}
	for _, e := range b.Causes {
		if remove[e.ID] {
			if events[e.FromEventID].ID == "" || events[e.ToEventID].ID == "" {
				return canvasInvalid
			}
			delete(remove, e.ID)
			p.Before += "解除 " + events[e.FromEventID].Title + " → " + events[e.ToEventID].Title + "\n"
			if save {
				if err := tx.Delete(&e).Error; err != nil {
					return err
				}
			}
			continue
		}
		pairs[[2]string{e.FromEventID, e.ToEventID}] = true
		if e.Kind == "cause" {
			adj[e.FromEventID] = append(adj[e.FromEventID], e.ToEventID)
		}
	}
	if len(remove) > 0 {
		return canvasInvalid
	}
	p.Impact = "保留下游事件、正文、日期与人物关系。"
	for _, edge := range in.Edges {
		f, t := edge.FromEventID, edge.ToEventID
		label := map[string]string{"cause": "导致", "related": "相关", "uncertain": "依据不足"}[edge.Kind]
		if events[f].ID == "" || events[t].ID == "" || f == t || label == "" || pairs[[2]string{f, t}] {
			return errors.New("请选两个不同的可见事件，避免重复连线")
		}
		if edge.Kind == "cause" {
			if path := causePath(adj, t, f); len(path) > 0 {
				names := []string{events[f].Title}
				for _, v := range path {
					if events[v].ID == "" {
						return errors.New("与范围外的因果形成闭环，请改为相关")
					}
					names = append(names, events[v].Title)
				}
				return fmt.Errorf("因果闭环 %s，请改为相关", strings.Join(names, " → "))
			}
			adj[f] = append(adj[f], t)
		}
		pairs[[2]string{f, t}] = true
		p.After += events[f].Title + " · " + label + " → " + events[t].Title + " " + edge.Reason + "\n"
		if save {
			if err := tx.Create(&model.EventCause{ID: id.New(), WorkID: b.Chapter.WorkID, FromEventID: f, ToEventID: t, Kind: edge.Kind, Reason: edge.Reason}).Error; err != nil {
				return err
			}
		}
	}
	if p.After == "" {
		p.After = "移除连线"
	}
	for _, e := range b.Causes {
		for _, k := range in.Remove {
			if e.ID == k {
				for _, v := range adj[e.ToEventID] {
					if events[v].ID != "" {
						p.Impact += " 后续需复核 · " + events[v].Title
					}
				}
			}
		}
	}
	return nil
}
func causePath(adj map[string][]string, start, end string) []string {
	prev := map[string]string{start: ""}
	q := []string{start}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		if cur == end {
			path := []string{}
			for v := end; v != ""; v = prev[v] {
				path = append(path, v)
			}
			for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
				path[i], path[j] = path[j], path[i]
			}
			return path
		}
		for _, v := range adj[cur] {
			if _, ok := prev[v]; !ok {
				prev[v] = cur
				q = append(q, v)
			}
		}
	}
	return nil
}

// Existing outline and Agent entry points share the same complete-permutation and lock checks.
func reorderCanvasScenes(db *gorm.DB, w, ch string, ids []string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		b, err := loadBook(tx, w, ch, "")
		if err != nil {
			return err
		}
		_, err = planScene(tx, w, sceneCommand{Op: "order", Chapter: ch, Order: ids, Revision: digest(b)}, true)
		return err
	})
}
func checkCanvasEvent(tx *gorm.DB, w, event, ch string, remove bool) error {
	var n int64
	if remove {
		if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM event_presentations WHERE work_id=? AND event_id=? UNION ALL SELECT 1 FROM event_causes WHERE work_id=? AND (from_event_id=? OR to_event_id=?) UNION ALL SELECT 1 FROM scene_relation_turns WHERE work_id=? AND status='active' AND source_event_id=?)`, w, event, w, event, event, w, event).Scan(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return errors.New("请先解除事件的场景呈现、因果连线和场末转折来源")
		}
	} else {
		if err := tx.Table("event_presentations p").Joins("JOIN scene_units s ON s.id=p.scene_id").Where("p.work_id=? AND p.event_id=? AND p.role='occurrence' AND s.chapter_id<>?", w, event, ch).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return errors.New("请先解除原章主呈现")
		}
	}
	return nil
}
func canvasCharacterLinked(tx *gorm.DB, w, key string) bool {
	var n int64
	err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM scene_relation_turns t JOIN relations r ON r.id=t.relation_id WHERE t.work_id=? AND t.status='active' AND (r.from_id=? OR r.to_id=?)
 UNION ALL SELECT 1 FROM scene_units s, json_each(CASE WHEN json_valid(s.cast_json) THEN s.cast_json ELSE '[]' END) j WHERE s.work_id=? AND j.value=?)`, w, key, key, w, key).Scan(&n).Error
	return err != nil || n != 0
}
