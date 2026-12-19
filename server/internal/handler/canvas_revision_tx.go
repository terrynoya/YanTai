package handler

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
	"noveleditor/server/internal/names"
	"sort"
	"strings"
	"time"
)

type revisionCommit struct {
	Request  string   `json:"requestId"`
	Preview  string   `json:"previewId"`
	Selected []string `json:"selectedItemIds"`
	Keep     []string `json:"keepDifferences,omitempty"`
}
type revisionReceipt struct {
	ID       string   `json:"changeId"`
	Chapter  string   `json:"chapterId"`
	Scene    string   `json:"sceneId"`
	Affected []string `json:"affectedIds"`
	Version  string   `json:"version"`
	Body     bool     `json:"bodyChanged"`
	Undo     string   `json:"undoOf,omitempty"`
}
type revisionInverse struct {
	Chapter, Scene, Through, Summary, BodyVersion, Turn, Previous string
	AdoptedSummary                                                string
	AdoptedText                                                   string
	Outline                                                       bool
}

var errRevisionConflict = errors.New("场景、正文、章节状态或关联依据已变化，请保留差异并重新预览")

func exact(r *gorm.DB) error {
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return errRevisionConflict
	}
	return nil
}
func revisionSplice(tx *gorm.DB, st revisionState, text string) (string, error) {
	b, s := st.book, st.target
	if msg := bodyBlock(b, s); msg != "" {
		return "", errors.New(msg)
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("不能用空文本替换正文")
	}
	old := b.Chapter
	body := []rune(old.Body)
	next := string(body[:s.BodyStart]) + text + string(body[s.BodyEnd:])
	delta := runeLen(text) - (s.BodyEnd - s.BodyStart)
	version := model.ChapterVersion{ID: id.New(), WorkID: old.WorkID, ChapterID: old.ID, Title: old.Title, Body: old.Body, Source: "canvas_revision"}
	if err := exact(tx.Create(&version)); err != nil {
		return "", err
	}
	if err := exact(tx.Model(&model.Chapter{}).Where("work_id=? AND id=? AND status='draft' AND body=?", old.WorkID, old.ID, old.Body).Update("body", next)); err != nil {
		return "", err
	}
	bindings := map[string]model.SceneBinding{}
	for _, l := range b.Bindings {
		bindings[l.SceneID] = l
	}
	chars := []rune(next)
	for _, row := range b.rows() {
		if row.BodyEnd <= row.BodyStart {
			continue
		}
		start, end := row.BodyStart, row.BodyEnd
		if row.ID == s.ID {
			end += delta
		} else if start >= s.BodyEnd {
			start += delta
			end += delta
		}
		quote := string(chars[start:end])
		if row.ID != s.ID && quote != string(body[row.BodyStart:row.BodyEnd]) {
			return "", errRevisionConflict
		}
		if start != row.BodyStart || end != row.BodyEnd {
			if err := exact(tx.Model(&model.SceneUnit{}).Where("id=? AND work_id=? AND body_start=? AND body_end=?", row.ID, old.WorkID, row.BodyStart, row.BodyEnd).Updates(map[string]any{"body_start": start, "body_end": end})); err != nil {
				return "", err
			}
		}
		if l, ok := bindings[row.ID]; ok {
			if err := exact(tx.Model(&l).Where("work_id=? AND body_digest=? AND quote_digest=?", old.WorkID, digest(old.Body), digest(string(body[row.BodyStart:row.BodyEnd]))).Updates(map[string]any{"body_digest": digest(next), "quote_digest": digest(quote), "prefix": string(chars[max(0, start-18):start]), "suffix": string(chars[end:min(len(chars), end+18)])})); err != nil {
				return "", err
			}
		}
	}
	// Rebuild the derived index without harvesting new characters or editing hand-drawn pages.
	var actors []model.Character
	if err := tx.Where("work_id=? AND status<>'ignored'", old.WorkID).Find(&actors).Error; err != nil {
		return "", err
	}
	if err := tx.Where("chapter_id=? AND work_id=?", old.ID, old.WorkID).Delete(&model.Appearance{}).Error; err != nil {
		return "", err
	}
	for _, person := range actors {
		labels := names.Labels(person.Name, person.AliasesJSON)
		if count := names.CountAny(next, labels); count > 0 {
			row := model.Appearance{ID: id.New(), WorkID: old.WorkID, ChapterID: old.ID, CharacterID: person.ID, Count: count, Offset: names.FirstRuneOffset(next, labels)}
			if err := exact(tx.Create(&row)); err != nil {
				return "", err
			}
		}
	}
	return version.ID, nil
}
func restoreBound(tx *gorm.DB, st revisionState, version string) error {
	var saved model.ChapterVersion
	c, s := st.book.Chapter, st.target
	if err := tx.First(&saved, "work_id=? AND chapter_id=? AND id=? AND source='canvas_revision'", c.WorkID, c.ID, version).Error; err != nil {
		return err
	}
	if st.view.Block != "" {
		return errRevisionConflict
	}
	a, b := []rune(saved.Body), []rune(c.Body)
	end := len(a) - (len(b) - s.BodyEnd)
	if end <= s.BodyStart || string(a[:s.BodyStart]) != string(b[:s.BodyStart]) || string(a[end:]) != string(b[s.BodyEnd:]) {
		return errRevisionConflict
	}
	_, err := revisionSplice(tx, st, string(a[s.BodyStart:end]))
	return err
}
func applyRevisionItems(tx *gorm.DB, st revisionState, v revisionView, in revisionCommit, inv *revisionInverse) error {
	selected := map[string]bool{}
	for _, k := range in.Selected {
		if selected[k] {
			return errors.New("重复选择")
		}
		selected[k] = true
	}
	if len(selected) == 0 && len(in.Keep) == 0 {
		return errors.New("请选择需要保存的项目")
	}
	n := 0
	for _, item := range v.Items {
		if !selected[item.ID] {
			continue
		}
		for _, dep := range item.Requires {
			if !selected[dep] {
				return errors.New("本项基于新提纲，请同时选择提纲或重新生成")
			}
		}
		n++
	}
	if n != len(selected) {
		return errors.New("存在未知候选")
	}
	s := st.target
	for _, item := range v.Items {
		if !selected[item.ID] {
			continue
		}
		switch item.ID {
		case "outline":
			inv.Outline = true
			inv.Summary = s.Summary
			inv.AdoptedSummary = item.After
			if err := exact(tx.Model(&model.SceneUnit{}).Where("id=? AND work_id=? AND status<>'locked' AND coalesce(summary,'')=?", s.ID, s.WorkID, s.Summary).Update("summary", item.After)); err != nil {
				return err
			}
		case "body":
			key, err := revisionSplice(tx, st, item.After)
			if err != nil {
				return err
			}
			inv.BodyVersion = key
			inv.AdoptedText = item.After
		case "turn":
			if _, ok := st.lines[item.Target]; !ok {
				return errRevisionConflict
			}
			var evidence string
			for _, t := range st.book.Turns {
				if t.Status != "active" || t.RelationID != item.Target || t.SceneID != s.ID {
					continue
				}
				inv.Previous = t.ID
				evidence = t.SourceEventID
				if err := exact(tx.Model(&t).Where("status='active'").Update("status", "superseded")); err != nil {
					return err
				}
			}
			inv.Turn = id.New()
			row := model.SceneRelationTurn{ID: inv.Turn, WorkID: s.WorkID, SceneID: s.ID, RelationID: item.Target, Status: "active", Kind: item.After, Note: v.Input.Summary, SourceEventID: evidence, ReplacesID: inv.Previous}
			if err := exact(tx.Create(&row)); err != nil {
				return err
			}
		default:
			return errors.New("候选类型不支持")
		}
	}
	return nil
}
func reviewVersion(st revisionState, key string) string {
	if key == "body" {
		return digest(st.book.Chapter.Body)
	}
	for _, s := range st.book.Scenes {
		if key == "scene:"+s.ID {
			return digest(s)
		}
	}
	return st.version
}
func recordReviews(tx *gorm.DB, st revisionState, v revisionView, in revisionCommit, change string) error {
	keep := map[string]bool{}
	for _, k := range in.Keep {
		keep[k] = true
	}
	written := map[string]bool{}
	for _, k := range in.Selected {
		if k == "turn" {
			written["relation:"+v.Input.Relation] = true
		}
		written[k] = true
	}
	for _, i := range v.Impacts {
		if written[i.Key] || strings.HasPrefix(i.Key, "evidence:") && !written["body"] {
			continue
		}
		decision := "pending"
		if keep[i.Key] {
			decision = "kept"
			delete(keep, i.Key)
		} else if len(in.Selected) == 0 {
			continue
		}
		row := model.CanvasReview{ID: id.New(), WorkID: st.target.WorkID, SourceKey: st.target.ID, TargetKey: i.Key, SourceVersion: digest(st.target), TargetVersion: reviewVersion(st, i.Key), Decision: decision, ChangeID: change, Reason: i.Label + " · " + i.Reason}
		if err := exact(tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "work_id"}, {Name: "source_key"}, {Name: "target_key"}, {Name: "source_version"}, {Name: "target_version"}}, DoUpdates: clause.AssignmentColumns([]string{"decision", "change_id", "reason"})}).Create(&row)); err != nil {
			return err
		}
	}
	if len(keep) > 0 {
		return errors.New("不能同时写入和保留同一项，或目标已失效")
	}
	return nil
}
func revisionJSON(data any) string { b, _ := json.Marshal(data); return string(b) }
func (a *API) commitRevision(w, lease string, in revisionCommit, undo string) (revisionReceipt, error) {
	var result revisionReceipt
	if in.Request == "" || len(in.Request) > 100 {
		return result, errors.New("请求编号无效")
	}
	sort.Strings(in.Selected)
	sort.Strings(in.Keep)
	key := digest([]any{in, undo})
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := relationLease(tx, w, lease); err != nil {
			return err
		}
		var prior []model.CanvasChange
		if err := tx.Where("work_id=? AND request_id=?", w, in.Request).Find(&prior).Error; err != nil {
			return err
		}
		if len(prior) > 0 {
			if prior[0].RequestDigest != key {
				return errRevisionConflict
			}
			return json.Unmarshal([]byte(prior[0].TargetIDs), &result)
		}
		change := model.CanvasChange{ID: id.New(), WorkID: w, RequestID: in.Request, RequestDigest: key, Kind: "revise_scene"}
		var inv revisionInverse
		var v revisionView
		var base string
		if undo != "" {
			var original model.CanvasChange
			if err := tx.First(&original, "work_id=? AND id=? AND kind='revise_scene'", w, undo).Error; err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(original.Before), &inv); err != nil {
				return err
			}
			var count int64
			if err := tx.Model(&model.CanvasChange{}).Where("work_id=? AND kind='undo_scene' AND before=?", w, undo).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return errRevisionConflict
			}
			v.Input = revisionInput{Scene: inv.Scene, Chapter: inv.Chapter, Through: inv.Through}
			base = original.ResultVersions
			change.Kind = "undo_scene"
			change.Before = undo
		} else {
			var row model.CanvasPreview
			if err := tx.First(&row, "id=? AND work_id=? AND owner=?", in.Preview, w, digest(lease)).Error; err != nil {
				return err
			}
			if row.Status == "superseded" {
				return errRevisionConflict
			}
			if row.Status != "open" || time.Now().After(row.ExpiresAt) {
				return errPreviewExpired
			}
			if err := json.Unmarshal([]byte(row.Payload), &v); err != nil {
				return err
			}
			if v.Stale || row.InputDigest != digest(v.Input) {
				return errRevisionConflict
			}
			base = row.BaseVersions
			inv = revisionInverse{Scene: v.Input.Scene, Chapter: v.Input.Chapter, Through: v.Input.Through}
		}
		st, err := inspectRevision(tx, w, v.Input)
		if err != nil {
			return err
		}
		if st.version != base || st.target.Status == "locked" {
			return errRevisionConflict
		}
		if undo != "" {
			if inv.BodyVersion != "" {
				if err := restoreBound(tx, st, inv.BodyVersion); err != nil {
					return err
				}
			}
			if inv.Outline {
				if err := exact(tx.Model(&st.target).Update("summary", inv.Summary)); err != nil {
					return err
				}
			}
			if inv.Turn != "" {
				if err := exact(tx.Model(&model.SceneRelationTurn{}).Where("work_id=? AND id=? AND status='active'", w, inv.Turn).Update("status", "superseded")); err != nil {
					return err
				}
				if inv.Previous != "" {
					if err := exact(tx.Model(&model.SceneRelationTurn{}).Where("work_id=? AND id=? AND status='superseded'", w, inv.Previous).Update("status", "active")); err != nil {
						return err
					}
				}
			}
			if err := tx.Model(&model.CanvasReview{}).Where("work_id=? AND change_id=?", w, undo).Update("decision", "undone").Error; err != nil {
				return err
			}
		} else {
			if err := applyRevisionItems(tx, st, v, in, &inv); err != nil {
				return err
			}
			if err := exact(tx.Model(&model.CanvasPreview{}).Where("id=? AND status='open'", in.Preview).Update("status", "applied")); err != nil {
				return err
			}
			if err := tx.Model(&model.CanvasPreview{}).Where("work_id=? AND owner=? AND scene_id=? AND status='open' AND base_versions=?", w, digest(lease), v.Input.Scene, base).Update("status", "superseded").Error; err != nil {
				return err
			}
			change.Before = revisionJSON(inv)
		}
		next, err := inspectRevision(tx, w, v.Input)
		if err != nil {
			return err
		}
		if undo == "" {
			if err := recordReviews(tx, next, v, in, change.ID); err != nil {
				return err
			}
		}
		if err := relationLease(tx, w, lease); err != nil {
			return err
		}
		result = revisionReceipt{ID: change.ID, Chapter: inv.Chapter, Scene: inv.Scene, Version: next.version, Body: inv.BodyVersion != "", Undo: undo, Affected: []string{inv.Chapter, inv.Scene}}
		if inv.Turn != "" {
			result.Affected = append(result.Affected, inv.Turn)
		}
		change.TargetIDs = revisionJSON(result)
		change.After = revisionJSON(in)
		change.ResultVersions = next.version
		return exact(tx.Create(&change))
	})
	return result, err
}
