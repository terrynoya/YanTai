package handler

import (
	"gorm.io/gorm"
	"noveleditor/server/internal/model"
	"sort"
)

func readTurns(tx *gorm.DB, w string, ids map[string]int) (map[string][]canvasStage, error) {
	var rows []struct {
		model.SceneRelationTurn
		ChapterID    string
		Title        string
		Ord          int
		EventTitle   string
		EventChapter string
	}
	err := tx.Table("scene_relation_turns AS t").Select("t.*, s.chapter_id,s.title,s.ord,e.title AS event_title,e.chapter_id AS event_chapter").
		Joins("JOIN scene_units s ON t.work_id=s.work_id AND t.scene_id=s.id").
		Joins("LEFT JOIN events e ON t.work_id=e.work_id AND t.source_event_id=e.id").
		Where("t.work_id=? AND t.status='active'", w).Order("s.ord,s.id").Find(&rows).Error
	out := map[string][]canvasStage{}
	for _, v := range rows {
		n, ok := ids[v.ChapterID]
		if !ok {
			continue
		}
		stage := canvasStage{ID: v.ID, ChapterID: v.ChapterID, Idx: n, Value: v.Kind, Note: v.Note, SceneID: v.SceneID, SceneTitle: v.Title, Ord: v.Ord}
		if v.SourceEventID != "" {
			if i, ok := ids[v.EventChapter]; ok {
				stage.Evidence = &relationEvidence{ID: v.SourceEventID, ChapterID: v.EventChapter, Idx: i, Title: v.EventTitle}
			} else if v.EventChapter == "" {
				stage.Evidence = &relationEvidence{Missing: true}
			}
		}
		out[v.RelationID] = append(out[v.RelationID], stage)
	}
	return out, err
}
func projectEdge(e *relationGraphEdge, compare int, scene *model.SceneUnit, before bool) {
	sort.SliceStable(e.Stages, func(i, j int) bool {
		a, b := e.Stages[i], e.Stages[j]
		if a.Idx != b.Idx {
			return a.Idx < b.Idx
		}
		return a.SceneID != "" && b.SceneID == ""
	})
	e.Before, e.Value = "", ""
	kept := e.Stages[:0]
	var previous canvasStage
	for _, s := range e.Stages {
		if scene != nil && s.ChapterID == scene.ChapterID && (s.SceneID == "" || s.Ord > scene.Ord || before && s.Ord == scene.Ord) {
			continue
		}
		if s.SceneID == "" && previous.SceneID != "" && s.ChapterID == previous.ChapterID && s.Value != previous.Value {
			s.Review = true
		}
		kept = append(kept, s)
		e.Value = s.Value
		if s.Idx <= compare {
			e.Before = s.Value
		}
		previous = s
	}
	e.Stages = kept
}
func stateAt(line relationGraphEdge, s model.SceneUnit, before bool) string {
	for i := len(line.Stages) - 1; i >= 0; i-- {
		v := line.Stages[i]
		if v.ChapterID != s.ChapterID || v.SceneID != "" && (v.Ord < s.Ord || v.Ord == s.Ord && !before) {
			return v.Value
		}
	}
	return "未知"
}

// Chapter consumers evaluate scene turns before the explicit end-of-chapter record.
// Never feed synthetic rows to ledger mutation or replacement code.
func chronologicalStages(r model.Relation, turns []canvasStage) []model.StateLedger {
	out := make([]model.StateLedger, 0, len(turns)+len(r.Stages))
	for _, t := range turns {
		out = append(out, model.StateLedger{ID: t.ID, ChapterID: t.ChapterID, FromChapter: t.Idx, Value: t.Value, Note: t.Note, Source: "canvas_scene"})
	}
	out = append(out, r.Stages...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].FromChapter < out[j].FromChapter })
	return out
}
func orderImpact(tx *gorm.DB, w, ch string, order []string, rows []model.SceneUnit) (string, error) {
	g, err := projectRelations(tx, w, ch, "", nil, 1)
	if err != nil {
		return "", err
	}
	names := map[string]string{}
	for _, v := range g.Tracks {
		names[v.ID] = v.Name
	}
	byID := map[string]model.SceneUnit{}
	for _, s := range rows {
		byID[s.ID] = s
	}
	summary := ""
	for _, line := range g.Edges {
		turns := map[string]string{}
		end := ""
		for _, s := range line.Stages {
			if s.ChapterID == ch {
				if s.SceneID != "" {
					turns[s.SceneID] = s.Value
				} else {
					end = s.Value
				}
			}
		}
		if len(turns) == 0 {
			continue
		}
		next := line.Before
		if next == "" {
			next = "未知"
		}
		for _, id := range order {
			s := byID[id]
			old := stateAt(line, s, true)
			if old != next {
				summary += "「" + s.Title + "」场前 " + names[line.From] + " → " + names[line.To] + "：" + old + " → " + next + "。"
			}
			if val := turns[id]; val != "" {
				next = val
			}
		}
		if end == "" && next != line.Value {
			summary += "章末 " + line.Value + " → " + next + "，影响延续至下一转折。"
		}
		if end != "" && end != next {
			summary += "末场 " + next + "，保留章末 " + end + "，请复核。"
		}
	}
	return summary, nil
}
