package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"gorm.io/gorm"

	"noveleditor/server/internal/agenttool"
	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

type relationEvidence struct {
	ID        string `json:"id,omitempty"`
	ChapterID string `json:"chapterId,omitempty"`
	Idx       int    `json:"idx,omitempty"`
	Title     string `json:"title,omitempty"`
	Missing   bool   `json:"missing,omitempty"`
}
type canvasStage struct {
	SceneID    string            `json:"sceneId,omitempty"`
	SceneTitle string            `json:"sceneTitle,omitempty"`
	Ord        int               `json:"ord"`
	Review     bool              `json:"review,omitempty"`
	ID         string            `json:"id"`
	ChapterID  string            `json:"chapterId"`
	Idx        int               `json:"idx"`
	Value      string            `json:"value"`
	Note       string            `json:"note"`
	Evidence   *relationEvidence `json:"evidence,omitempty"`
}
type relationGraphEdge struct {
	ID     string        `json:"id"`
	From   string        `json:"fromId"`
	To     string        `json:"toId"`
	Before string        `json:"before"`
	Value  string        `json:"value"`
	Change string        `json:"change"`
	Stages []canvasStage `json:"stages"`
}
type relationGraph struct {
	Tracks   []canvasTrack       `json:"tracks"`
	Edges    []relationGraphEdge `json:"edges"`
	Previous string              `json:"previousChapterId"`
	Compare  string              `json:"compareChapterId"`
	Revision string              `json:"revision"`
}

func projectRelations(tx *gorm.DB, w, through, compare string, focus []string, depth int) (relationGraph, error) {
	return projectAtScene(tx, w, through, compare, focus, depth, "", false)
}
func projectAtScene(tx *gorm.DB, w, through, compare string, focus []string, depth int, sceneID string, before bool) (relationGraph, error) {
	out := relationGraph{Tracks: []canvasTrack{}, Edges: []relationGraphEdge{}}
	if len(focus) > 2 || depth < 1 || depth > 2 || through == "" {
		return out, canvasInvalid
	}
	var chs []model.Chapter
	if err := tx.Select("id,idx").Where("work_id=?", w).Order("idx,id").Find(&chs).Error; err != nil {
		return out, err
	}
	ids := map[string]int{}
	for i, ch := range chs {
		ids[ch.ID] = ch.Idx
		if ch.ID == through {
			if i > 0 {
				out.Previous = chs[i-1].ID
			}
			break
		}
	}
	cut, ok := ids[through]
	if !ok {
		return out, canvasInvalid
	}
	if compare == "" {
		compare = out.Previous
	}
	if compare != "" && (ids[compare] == 0 || ids[compare] > cut) {
		return out, canvasInvalid
	}
	out.Compare = compare
	var people []model.Character
	if err := tx.Select("id,name,status").Where("work_id=? AND coalesce(status,'')<>'ignored'", w).Order("created_at,id").Find(&people).Error; err != nil {
		return out, err
	}
	valid := map[string]bool{}
	for _, p := range people {
		valid[p.ID] = true
	}
	for _, p := range focus {
		if !valid[p] {
			return out, canvasInvalid
		}
	}
	var rels []model.Relation
	if err := tx.Where("work_id=?", w).Order("id").Find(&rels).Error; err != nil {
		return out, err
	}
	if err := attachStages(tx, w, rels); err != nil {
		return out, err
	}
	var links []model.RelationStageSource
	if err := tx.Where("work_id=?", w).Find(&links).Error; err != nil {
		return out, err
	}
	evidence := map[string]*relationEvidence{}
	if len(links) > 0 {
		var events []model.Event
		if err := tx.Select("id,chapter_id,title,source").Where("work_id=? AND id IN (?)", w, tx.Model(&model.RelationStageSource{}).Select("event_id").Where("work_id=?", w)).Find(&events).Error; err != nil {
			return out, err
		}
		byID := map[string]model.Event{}
		for _, e := range events {
			byID[e.ID] = e
		}
		for _, link := range links {
			e, exists := byID[link.EventID]
			if !exists || isPlan(e) {
				evidence[link.LedgerID] = &relationEvidence{Missing: true}
				continue
			}
			if i, ok := ids[e.ChapterID]; ok {
				evidence[link.LedgerID] = &relationEvidence{ID: e.ID, ChapterID: e.ChapterID, Idx: i, Title: e.Title}
			}
		}
	}
	turns, err := readTurns(tx, w, ids)
	if err != nil {
		return out, err
	}
	var scene *model.SceneUnit
	if sceneID != "" {
		scene = &model.SceneUnit{}
		if err := tx.Where("work_id=? and chapter_id=? and id=?", w, through, sceneID).First(scene).Error; err != nil {
			return out, err
		}
	}
	adj := map[string][]string{}
	var edges []relationGraphEdge
	for _, r := range rels {
		if !valid[r.FromID] || !valid[r.ToID] {
			continue
		}
		e := relationGraphEdge{ID: r.ID, From: r.FromID, To: r.ToID, Before: r.Kind, Value: r.Kind, Change: "same"}
		if r.Kind != "" {
			e.Stages = append(e.Stages, canvasStage{Value: r.Kind, Note: r.Note})
		}
		for _, s := range r.Stages {
			i, ok := ids[s.ChapterID]
			if !ok {
				continue
			}
			e.Stages = append(e.Stages, canvasStage{ID: s.ID, ChapterID: s.ChapterID, Idx: i, Value: s.Value, Note: s.Note, Evidence: evidence[s.ID]})
			e.Value = s.Value
			if i <= ids[compare] {
				e.Before = s.Value
			}
		}
		e.Stages = append(e.Stages, turns[r.ID]...)
		projectEdge(&e, ids[compare], scene, before)
		if e.Value == "" {
			continue
		}
		if e.Before == "" {
			e.Change = "new"
		} else if e.Value != e.Before {
			e.Change = "changed"
		}
		adj[e.From] = append(adj[e.From], e.To)
		adj[e.To] = append(adj[e.To], e.From)
		edges = append(edges, e)
	}
	seen := map[string]bool{}
	for _, p := range focus {
		seen[p] = true
	}
	frontier := focus
	for i := 0; i < depth; i++ {
		var next []string
		for _, p := range frontier {
			for _, v := range adj[p] {
				if !seen[v] {
					seen[v] = true
					next = append(next, v)
				}
			}
		}
		frontier = next
	}
	for _, p := range people {
		if seen[p.ID] || len(focus) == 0 && len(adj[p.ID]) > 0 {
			out.Tracks = append(out.Tracks, canvasTrack{p.ID, p.Name, p.Status == "pinned"})
		}
	}
	for _, e := range edges {
		if len(focus) == 0 || seen[e.From] && seen[e.To] {
			out.Edges = append(out.Edges, e)
		}
	}
	out.Revision = digest(out)
	return out, nil
}
func (a *API) CanvasRelations(_ context.Context, c *app.RequestContext) {
	q := canvasHTTPQuery(c)
	depth := 1
	if c.Query("depth") == "2" {
		depth = 2
	} else if c.Query("depth") != "" && c.Query("depth") != "1" {
		httperr.BadRequest(c, "只支持一层或两层关系")
		return
	}
	var out relationGraph
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		out, err = projectAtScene(tx, c.Param("id"), q.Through, c.Query("compareChapterId"), q.Focus, depth, c.Query("sceneId"), c.Query("at") == "before")
		return err
	})
	if err != nil {
		canvasRelationError(c, err)
		return
	}
	c.JSON(200, out)
}

type relationPatch struct {
	relationInput
	RelationID string `json:"relationId"`
	EventID    string `json:"eventId"`
	Through    string `json:"throughChapterId"`
}
type relationPreview struct {
	scene                *sceneCommand
	SceneRevision        string      `json:"sceneRevision,omitempty"`
	Operation            string      `json:"operation,omitempty"`
	Parts                []scenePart `json:"parts,omitempty"`
	Chapter              string      `json:"chapterId,omitempty"`
	ID                   string      `json:"previewId"`
	RequestID            string      `json:"requestId"`
	Label                string      `json:"label"`
	Before               string      `json:"before"`
	After                string      `json:"after"`
	Note                 string      `json:"note"`
	Impact               string      `json:"impact"`
	Evidence             string      `json:"evidence"`
	Expires              time.Time   `json:"expiresAt"`
	work, lease, version string
	patch                relationPatch
}
type relationPreviewCache struct {
	sync.Mutex
	items map[string]relationPreview
}

var errPreviewExpired = errors.New("预览已过期或不属于当前会话，请重新预览")
var errEvidence = errors.New("请选择本作品中已发生的具体事件，不能使用计划或章概述")
var errPreviewChanged = errors.New("人物、关系、章节或证据已变化，请刷新并重新预览")

func planRelation(tx *gorm.DB, w string, in relationPatch) (relationPreview, error) {
	p := relationPreview{work: w}
	in.Kind = strings.TrimSpace(in.Kind)
	in.Note = strings.TrimSpace(in.Note)
	if in.Kind == "" || utf8.RuneCountInString(in.Kind) > 80 || in.ChapterID == "" || in.RelationID == "" && in.ReplaceID != "" {
		return p, errRelationInput
	}
	var chs []model.Chapter
	if err := tx.Select("id,idx,title").Where("work_id=?", w).Order("idx,id").Find(&chs).Error; err != nil {
		return p, err
	}
	idx := map[string]int{}
	for _, c := range chs {
		idx[c.ID] = c.Idx
	}
	at := idx[in.ChapterID]
	if at == 0 || in.Through != "" && at > idx[in.Through] {
		return p, canvasInvalid
	}
	if in.RelationID != "" {
		var r model.Relation
		if err := tx.Where("work_id=? AND id=?", w, in.RelationID).First(&r).Error; err != nil {
			return p, err
		}
		if in.FromID != "" && in.FromID != r.FromID || in.ToID != "" && in.ToID != r.ToID {
			return p, errEndpoints
		}
		in.FromID, in.ToID = r.FromID, r.ToID
	}
	var people []model.Character
	if err := tx.Select("id,name,status").Where("work_id=? AND id IN ? AND COALESCE(status,'') <> 'ignored'", w, []string{in.FromID, in.ToID}).Order("id").Find(&people).Error; err != nil {
		return p, err
	}
	if len(people) != 2 {
		return p, errEndpoints
	}
	names := map[string]string{}
	for _, person := range people {
		names[person.ID] = person.Name
	}
	var rels []model.Relation
	if err := tx.Where("work_id=? AND from_id=? AND to_id=?", w, in.FromID, in.ToID).Order("id").Find(&rels).Error; err != nil {
		return p, err
	}
	if err := attachStages(tx, w, rels); err != nil {
		return p, err
	}
	turns, err := readTurns(tx, w, idx)
	if err != nil {
		return p, err
	}
	p.Impact = "从本章起生效，后续已记录的转折保持不变"
	action := "新建关系线"
	for _, r := range rels {
		if r.ID != in.RelationID {
			continue
		}
		action = "新增转折"
		p.Before = r.Kind
		replace := ""
		visible := r.Kind != ""
		for _, s := range chronologicalStages(r, turns[r.ID]) {
			if in.Through == "" || s.FromChapter <= idx[in.Through] {
				visible = true
			}
			if s.FromChapter <= at {
				p.Before = s.Value
			}
			if s.ChapterID == in.ChapterID && s.Source != "canvas_scene" {
				replace = s.ID
				action = "修正本章"
			}
			if s.FromChapter > at {
				if in.Through == "" || s.FromChapter <= idx[in.Through] {
					p.Impact = fmt.Sprintf("生效至第 %d 章末，第 %d 章起保留原转折", s.FromChapter-1, s.FromChapter)
				}
				break
			}
		}
		if !visible || replace != in.ReplaceID {
			return p, errStageConflict
		}
	}
	var event model.Event
	var body string
	if in.EventID != "" {
		if err := tx.Where("work_id=? AND id=? AND source='manual'", w, in.EventID).First(&event).Error; err != nil {
			return p, errEvidence
		}
		n := idx[event.ChapterID]
		if n == 0 || in.Through != "" && n > idx[in.Through] {
			return p, errEvidence
		}
		p.Evidence = fmt.Sprintf("第 %d 章 · %s", n, event.Title)
		if n != at {
			p.Evidence += "（跨章依据）"
		}
		if event.Story.Evidence != nil {
			if err := tx.Model(&model.Chapter{}).Select("body").Where("work_id=? AND id=?", w, event.ChapterID).Scan(&body).Error; err != nil {
				return p, err
			}
			if evidenceState(event.Story.Evidence, body) != "bound" {
				return p, errEvidence
			}
		} else {
			p.Evidence += " · 未绑定原文"
		}
	} else {
		p.Evidence = "无关联事件"
	}
	p.Label = fmt.Sprintf("%s · 第 %d 章 · %s → %s", action, at, names[in.FromID], names[in.ToID])
	p.After = in.Kind
	p.Note = in.Note
	p.patch = in
	p.version = digest([]any{people, rels, chs, event, body, turns[in.RelationID]})
	return p, nil
}

func relationLease(tx *gorm.DB, w, lease string) error {
	var n int64
	if err := tx.Model(&model.WorkLease{}).Where("work_id=? AND lease_id=? AND until>?", w, lease, time.Now()).Count(&n).Error; err != nil {
		return err
	}
	if lease == "" || n != 1 {
		return errLeaseStolen
	}
	return nil
}
func (a *API) prepareRelation(w, lease string, in relationPatch) (relationPreview, error) {
	var p relationPreview
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := relationLease(tx, w, lease); err != nil {
			return err
		}
		var err error
		p, err = planRelation(tx, w, in)
		return err
	})
	if err != nil {
		return p, err
	}
	return a.cachePreview(p, lease), nil
}
func (a *API) cachePreview(p relationPreview, lease string) relationPreview {
	p.ID = id.New()
	p.RequestID = id.New()
	p.lease = lease
	p.Expires = time.Now().Add(15 * time.Minute)
	cache := &a.relationPreviews
	cache.Lock()
	defer cache.Unlock()
	if cache.items == nil {
		cache.items = map[string]relationPreview{}
	}
	for k, v := range cache.items {
		if time.Now().After(v.Expires) {
			delete(cache.items, k)
		}
	}
	cache.items[p.ID] = p
	return p
}

type relationCommit struct {
	PreviewID string `json:"previewId"`
	RequestID string `json:"requestId"`
}
type relationReceipt struct {
	ID         string `json:"changeId"`
	RelationID string `json:"relationId"`
	ChapterID  string `json:"chapterId"`
}

func (a *API) commitRelation(w, lease string, in relationCommit) (relationReceipt, error) {
	var result relationReceipt
	if in.RequestID == "" || in.PreviewID == "" {
		return result, canvasInvalid
	}
	cache := &a.relationPreviews
	cache.Lock()
	defer cache.Unlock()
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := relationLease(tx, w, lease); err != nil {
			return err
		}
		key := digest(in)
		var records []model.CanvasChange
		if err := tx.Where("work_id=? AND request_id=?", w, in.RequestID).Find(&records).Error; err != nil {
			return err
		}
		if len(records) > 0 {
			if records[0].RequestDigest != key {
				return errPreviewChanged
			}
			return json.Unmarshal([]byte(records[0].TargetIDs), &result)
		}
		p, ok := cache.items[in.PreviewID]
		if !ok || p.work != w || p.lease != lease || time.Now().After(p.Expires) {
			return errPreviewExpired
		}
		if p.RequestID != in.RequestID {
			return errPreviewChanged
		}
		if p.scene != nil {
			next, err := planScene(tx, w, *p.scene, true)
			if err != nil {
				return err
			}
			if next.version != p.version {
				return errPreviewChanged
			}
			result = relationReceipt{id.New(), p.scene.Relation, p.scene.Chapter}
			return tx.Create(&model.CanvasChange{ID: result.ID, WorkID: w, RequestID: in.RequestID, RequestDigest: key, Kind: p.scene.Op, TargetIDs: agenttool.MustJSON(result), Before: p.Before, After: agenttool.MustJSON(p.scene), ResultVersions: digest(next)}).Error
		}
		next, err := planRelation(tx, w, p.patch)
		if err != nil || next.version != p.version {
			return errPreviewChanged
		}
		var rel model.Relation
		if err := writeRelationTx(tx, w, p.patch.RelationID, p.patch.relationInput, &rel); err != nil {
			return err
		}
		if p.patch.EventID != "" {
			var ledger string
			for _, s := range rel.Stages {
				if s.ChapterID == p.patch.ChapterID {
					ledger = s.ID
				}
			}
			if ledger == "" {
				return errStageConflict
			}
			if err := tx.Create(&model.RelationStageSource{ID: id.New(), WorkID: w, LedgerID: ledger, EventID: p.patch.EventID, Note: p.Note}).Error; err != nil {
				return err
			}
		}
		result = relationReceipt{id.New(), rel.ID, p.patch.ChapterID}
		return tx.Create(&model.CanvasChange{ID: result.ID, Kind: "relation_stage", WorkID: w, RequestID: in.RequestID, RequestDigest: key, TargetIDs: agenttool.MustJSON(result), Before: agenttool.MustJSON(map[string]string{"value": p.Before, "replaceId": p.patch.ReplaceID}), After: agenttool.MustJSON(p.patch), ResultVersions: digest(rel)}).Error
	})
	if err == nil {
		delete(cache.items, in.PreviewID)
	}
	return result, err
}
func canvasRelationError(c *app.RequestContext, err error) {
	switch {
	case errors.Is(err, errLeaseStolen):
		httperr.Code(c, 409, httperr.LeaseExpired)
	case errors.Is(err, errPreviewChanged), errors.Is(err, errStageConflict):
		httperr.Conflict(c, err.Error())
	case errors.Is(err, errPreviewExpired):
		httperr.Write(c, 410, "PREVIEW_EXPIRED", err.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		httperr.NotFound(c, "关系不存在")
	case errors.Is(err, canvasInvalid), errors.Is(err, errRelationInput), errors.Is(err, errEvidence), errors.Is(err, errEndpoints):
		httperr.Write(c, 422, "INVALID_RELATION", err.Error())
	default:
		httperr.Internal(c, "关系处理失败")
	}
}
func (a *API) PreviewCanvasRelation(ctx context.Context, c *app.RequestContext) {
	var kind struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(c.Request.Body(), &kind) == nil && kind.Kind == "revise_scene" {
		a.revisionPreviewHTTP(ctx, c)
		return
	}
	var op sceneCommand
	if json.Unmarshal(c.Request.Body(), &op) == nil && op.Op != "" {
		p, err := a.prepareScene(c.Param("id"), string(c.GetHeader("X-Lease-Id")), op)
		if err != nil {
			if errors.Is(err, errPreviewChanged) || errors.Is(err, errLeaseStolen) {
				canvasRelationError(c, err)
			} else {
				httperr.Write(c, 422, "CANVAS_INVALID", err.Error())
			}
			return
		}
		c.JSON(200, p)
		return
	}
	var in relationPatch
	if c.BindAndValidate(&in) != nil {
		httperr.BadRequest(c, "请核对关系参数")
		return
	}
	out, err := a.prepareRelation(c.Param("id"), string(c.GetHeader("X-Lease-Id")), in)
	if err != nil {
		canvasRelationError(c, err)
		return
	}
	c.JSON(200, out)
}
func (a *API) CommitCanvasRelation(ctx context.Context, c *app.RequestContext) {
	var keys map[string]json.RawMessage
	if json.Unmarshal(c.Request.Body(), &keys) == nil && keys["selectedItemIds"] != nil {
		a.CanvasRevisionCommit(ctx, c)
		return
	}
	var in relationCommit
	if c.BindAndValidate(&in) != nil {
		httperr.BadRequest(c, "请先预览")
		return
	}
	out, err := a.commitRelation(c.Param("id"), string(c.GetHeader("X-Lease-Id")), in)
	if err != nil {
		canvasRelationError(c, err)
		return
	}
	c.JSON(200, out)
}

func (a *API) prepareScene(w, lease string, in sceneCommand) (relationPreview, error) {
	var p relationPreview
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		if err := relationLease(tx, w, lease); err != nil {
			return err
		}
		var err error
		p, err = planScene(tx, w, in, false)
		return err
	})
	if err != nil {
		return p, err
	}
	p.SceneRevision = in.Revision
	p.Operation = in.Op
	p.Parts = in.Parts
	p.Chapter = in.Chapter
	return a.cachePreview(p, lease), nil
}
