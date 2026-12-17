package handler

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"noveleditor/server/internal/id"
	"noveleditor/server/internal/ledger"
	"noveleditor/server/internal/model"
)

type sceneForkScene struct {
	ID          string   `json:"id,omitempty"`
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
	Beat        string   `json:"beat,omitempty"`
	Tension     int      `json:"tension,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	CastIds     []string `json:"castIds,omitempty"`
	PlaceNames  []string `json:"placeNames,omitempty"`
	TargetWords int      `json:"targetWords,omitempty"`
}

type sceneForkPayload struct {
	ChapterID string           `json:"chapterId"`
	Chapter   int              `json:"chapter"`
	Label     string           `json:"label"`
	Note      string           `json:"note,omitempty"`
	Scenes    []sceneForkScene `json:"scenes"`
	Baseline  []sceneForkScene `json:"baseline,omitempty"`
}

func parseSceneFork(raw string) (sceneForkPayload, bool) {
	var p sceneForkPayload
	if strings.TrimSpace(raw) == "" {
		return p, false
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return p, false
	}
	return p, len(p.Scenes) > 0
}

func sceneForkFromMap(m map[string]any, i int) sceneForkScene {
	title := strArg(m, "title")
	if title == "" {
		title = fmt.Sprintf("场景%d", i+1)
	}
	tw := intArg(m, "targetWords", 0)
	if tw < 0 {
		tw = 0
	}
	return sceneForkScene{
		ID:          strArg(m, "id"),
		Title:       clipRunes(title, 20),
		Summary:     strings.TrimSpace(fmt.Sprint(m["summary"])),
		Beat:        strArg(m, "beat"),
		Tension:     clampTension(intArg(m, "tension", 0)),
		Tags:        strSliceArg(m, "tags"),
		CastIds:     strSliceArg(m, "castIds"),
		PlaceNames:  strSliceArg(m, "placeNames"),
		TargetWords: tw,
	}
}

func snapshotScenes(rows []model.SceneUnit) []sceneForkScene {
	out := make([]sceneForkScene, 0, len(rows))
	for _, s := range rows {
		out = append(out, sceneForkScene{
			ID: s.ID, Title: s.Title, Summary: s.Summary, Beat: s.Beat,
			Tension: s.Tension, Tags: decodeStringSlice(s.TagsJSON),
			CastIds: decodeStringSlice(s.CastJSON), PlaceNames: decodeStringSlice(s.PlacesJSON),
			TargetWords: s.TargetWords,
		})
	}
	return out
}

func (a *API) applySceneFork(p model.PendingProposal, ords []int) error {
	fork, ok := parseSceneFork(p.PayloadJSON)
	if !ok {
		return fmt.Errorf("无效的场景方案")
	}
	chapterID := strings.TrimSpace(p.ChapterID)
	if chapterID == "" {
		chapterID = strings.TrimSpace(fork.ChapterID)
	}
	if chapterID == "" {
		return fmt.Errorf("方案缺少章节")
	}
	if len(ords) > 0 {
		return a.patchScenesFromFork(p.WorkID, chapterID, fork.Scenes, ords)
	}
	return a.replaceScenesFromFork(p.WorkID, chapterID, fork.Scenes)
}

func sceneRowFromFork(workID, chapterID string, ord int, in sceneForkScene, now time.Time) model.SceneUnit {
	row := model.SceneUnit{
		ID: id.New(), WorkID: workID, ChapterID: chapterID, Ord: ord,
		Title: clipRunes(in.Title, 20), Summary: strings.TrimSpace(in.Summary),
		Beat: in.Beat, Tension: clampTension(in.Tension),
		TagsJSON: encodeStringSlice(in.Tags), CastJSON: encodeStringSlice(in.CastIds),
		PlacesJSON: encodeStringSlice(in.PlaceNames), TargetWords: in.TargetWords,
		Status: "draft", CreatedAt: now, UpdatedAt: now,
	}
	if row.Title == "" {
		row.Title = fmt.Sprintf("场景%d", ord+1)
	}
	if row.TargetWords < 0 {
		row.TargetWords = 0
	}
	if row.TagsJSON == "" {
		row.TagsJSON = "[]"
	}
	if row.CastJSON == "" {
		row.CastJSON = "[]"
	}
	if row.PlacesJSON == "" {
		row.PlacesJSON = "[]"
	}
	return row
}

func applyForkFields(row *model.SceneUnit, in sceneForkScene, now time.Time) {
	if t := clipRunes(in.Title, 20); t != "" {
		row.Title = t
	}
	if strings.TrimSpace(in.Summary) != "" {
		row.Summary = strings.TrimSpace(in.Summary)
	}
	row.Beat = in.Beat
	row.Tension = clampTension(in.Tension)
	if in.Tags != nil {
		row.TagsJSON = encodeStringSlice(in.Tags)
	}
	if in.CastIds != nil {
		row.CastJSON = encodeStringSlice(in.CastIds)
	}
	if in.PlaceNames != nil {
		row.PlacesJSON = encodeStringSlice(in.PlaceNames)
	}
	if in.TargetWords > 0 {
		row.TargetWords = in.TargetWords
	}
	row.UpdatedAt = now
}

func (a *API) replaceScenesFromFork(workID, chapterID string, incoming []sceneForkScene) error {
	if len(incoming) == 0 {
		return fmt.Errorf("方案没有场景")
	}
	if len(incoming) > 12 {
		return fmt.Errorf("单章场景不宜超过 12 场")
	}
	existing := a.listSceneUnits(workID, chapterID)
	var locked []model.SceneUnit
	for _, s := range existing {
		if s.Status == "locked" {
			locked = append(locked, s)
		}
	}
	now := time.Now()
	return a.DB.Transaction(func(tx *gorm.DB) error {
		for _, s := range existing {
			if s.Status == "locked" {
				continue
			}
			if err := tx.Delete(&s).Error; err != nil {
				return err
			}
		}
		created := make([]model.SceneUnit, 0, len(incoming))
		for i, in := range incoming {
			row := sceneRowFromFork(workID, chapterID, i, in, now)
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			created = append(created, row)
		}
		merged := mergeLockedScenes(created, locked)
		for i, s := range merged {
			if err := tx.Model(&model.SceneUnit{}).Where("id = ?", s.ID).Update("ord", i).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func mergeLockedScenes(newRows, locked []model.SceneUnit) []model.SceneUnit {
	sort.Slice(locked, func(i, j int) bool { return locked[i].Ord > locked[j].Ord })
	out := append([]model.SceneUnit{}, newRows...)
	for _, L := range locked {
		at := L.Ord
		if at < 0 {
			at = 0
		}
		if at > len(out) {
			at = len(out)
		}
		out = append(out[:at], append([]model.SceneUnit{L}, out[at:]...)...)
	}
	return out
}

func (a *API) patchScenesFromFork(workID, chapterID string, incoming []sceneForkScene, ords []int) error {
	existing := a.listSceneUnits(workID, chapterID)
	byOrd := map[int]model.SceneUnit{}
	for _, s := range existing {
		byOrd[s.Ord] = s
	}
	now := time.Now()
	return a.DB.Transaction(func(tx *gorm.DB) error {
		nextOrd := len(existing)
		for _, o := range ords {
			if o < 0 || o >= len(incoming) {
				continue
			}
			in := incoming[o]
			if row, ok := byOrd[o]; ok {
				if row.Status == "locked" {
					continue
				}
				applyForkFields(&row, in, now)
				if err := tx.Save(&row).Error; err != nil {
					return err
				}
				continue
			}
			row := sceneRowFromFork(workID, chapterID, nextOrd, in, now)
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			nextOrd++
		}
		return nil
	})
}

func formatProposalText(p model.PendingProposal, nameOf map[string]string) string {
	if p.Kind == "scene_fork" {
		fork, ok := parseSceneFork(p.PayloadJSON)
		label := strings.TrimSpace(fork.Label)
		if label == "" {
			label = "场景方案"
		}
		n := 0
		if ok {
			n = len(fork.Scenes)
		}
		return fmt.Sprintf("场景方案「%s」· %d 场", label, n)
	}
	pl := ledger.DecodePayload(p.PayloadJSON)
	if p.Kind == "thread" {
		return "线索「" + pl.Title + "」建议第" + itoa(pl.Due) + "章到期"
	}
	left := nameOf[pl.LeftID]
	right := nameOf[pl.RightID]
	if left == "" {
		left = "?"
	}
	if right == "" {
		right = "?"
	}
	kind := pl.Kind
	if kind == "" {
		kind = p.Kind
	}
	return left + " 与 " + right + " " + kind
}

func proposalChapterIdx(p model.PendingProposal) int {
	if p.Kind == "scene_fork" {
		if fork, ok := parseSceneFork(p.PayloadJSON); ok && fork.Chapter > 0 {
			return fork.Chapter
		}
	}
	return ledger.DecodePayload(p.PayloadJSON).Chapter
}
