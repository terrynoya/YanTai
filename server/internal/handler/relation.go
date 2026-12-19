package handler

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"gorm.io/gorm"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
)

type relationInput struct {
	FromID    string `json:"fromId"`
	ToID      string `json:"toId"`
	ChapterID string `json:"chapterId"`
	Kind      string `json:"kind"`
	Note      string `json:"note"`
	ReplaceID string `json:"replaceId"`
}

func (a *API) CreateRelation(_ context.Context, c *app.RequestContext) {
	a.saveRelation(c, "")
}
func (a *API) AddRelationStage(_ context.Context, c *app.RequestContext) {
	a.saveRelation(c, c.Param("relation"))
}

var errStageConflict = errors.New("该章的关系已经变化，请刷新后选择对应记录修正")
var errEndpoints = errors.New("请选择本作品中两个不同的有效角色")

var errRelationInput = errors.New("请填写关系类型（1–80 字）及有效的生效范围")

func (a *API) saveRelation(c *app.RequestContext, relID string) {
	var in relationInput
	if c.BindAndValidate(&in) != nil {
		httperr.BadRequest(c, errRelationInput.Error())
		return
	}
	out, err := a.writeRelation(c.Param("id"), relID, in)
	switch {
	case errors.Is(err, errStageConflict):
		httperr.Conflict(c, err.Error())
	case errors.Is(err, errEndpoints), errors.Is(err, errRelationInput):
		httperr.BadRequest(c, err.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		httperr.NotFound(c, "作品、关系或章节不存在")
	case err != nil:
		httperr.Internal(c, "保存关系失败")
	default:
		c.JSON(consts.StatusCreated, out)
	}
}

func (a *API) writeRelation(workID, relID string, in relationInput) (model.Relation, error) {
	var out model.Relation
	err := a.DB.Transaction(func(tx *gorm.DB) error { return writeRelationTx(tx, workID, relID, in, &out) })
	return out, err
}
func writeRelationTx(tx *gorm.DB, workID, relID string, in relationInput, out *model.Relation) error {
	if strings.TrimSpace(in.Kind) == "" || utf8.RuneCountInString(in.Kind) > 80 ||
		(relID != "" && in.ChapterID == "") || (relID == "" && in.ReplaceID != "") {
		return errRelationInput
	}
	var work model.Work
	if err := tx.First(&work, "id = ?", workID).Error; err != nil {
		return err
	}
	now := time.Now()
	r := model.Relation{ID: id.New(), WorkID: workID, FromID: in.FromID, ToID: in.ToID, CreatedAt: now, UpdatedAt: now}
	if relID != "" {
		r = model.Relation{}
		if err := tx.First(&r, "id = ? AND work_id = ?", relID, workID).Error; err != nil {
			return err
		}
	}
	var n int64
	if err := tx.Model(&model.Character{}).Where("work_id = ? AND id IN ? AND COALESCE(status,'') <> 'ignored'", workID, []string{r.FromID, r.ToID}).Count(&n).Error; err != nil {
		return err
	}
	if n != 2 {
		return errEndpoints
	}
	if in.ChapterID == "" {
		r.Kind, r.Note = strings.TrimSpace(in.Kind), strings.TrimSpace(in.Note)
	}
	if relID == "" {
		if err := tx.Create(&r).Error; err != nil {
			return err
		}
	} else if err := tx.Model(&r).Update("updated_at", now).Error; err != nil {
		return err
	}
	if in.ChapterID != "" {
		var ch model.Chapter
		if err := tx.First(&ch, "id = ? AND work_id = ?", in.ChapterID, workID).Error; err != nil {
			return err
		}
		var active []model.StateLedger
		if err := tx.Where("work_id=? AND relation_id=? AND chapter_id=? AND field='relation' AND status='active'", workID, r.ID, ch.ID).Find(&active).Error; err != nil {
			return err
		}
		if len(active) > 1 || (len(active) == 0 && in.ReplaceID != "") || (len(active) == 1 && in.ReplaceID != active[0].ID) {
			return errStageConflict
		}
		if len(active) == 1 {
			if err := tx.Model(&active[0]).Update("status", "superseded").Error; err != nil {
				return err
			}
		}
		stage := model.StateLedger{ID: id.New(), WorkID: workID, RelationID: r.ID, ChapterID: ch.ID, FromChapter: ch.Idx, Field: "relation", Value: strings.TrimSpace(in.Kind), Note: strings.TrimSpace(in.Note), Source: "author", Status: "active", CreatedAt: now}
		if err := tx.Create(&stage).Error; err != nil {
			return err
		}
	}
	rows := []model.Relation{r}
	if err := attachStages(tx, workID, rows); err != nil {
		return err
	}
	*out = rows[0]
	return nil
}

// Resolve stable chapter IDs against the current order, including backfilled stages.
func attachStages(db *gorm.DB, workID string, rels []model.Relation) error {
	if len(rels) == 0 {
		return nil
	}
	ids := make([]string, 0, len(rels))
	byID := map[string]*model.Relation{}
	for i := range rels {
		r := &rels[i]
		r.Stages = nil
		ids = append(ids, r.ID)
		byID[r.ID] = r
	}
	var rows []model.StateLedger
	q := db.Model(&model.StateLedger{}).Table("state_ledgers AS l").
		Select("l.id,l.work_id,l.relation_id,l.chapter_id,l.field,l.value,l.note,l.source,l.status,l.created_at,c.idx AS from_chapter").
		Joins("JOIN chapters AS c ON c.id=l.chapter_id AND c.work_id=l.work_id").
		Where("l.work_id=? AND l.relation_id IN ? AND l.field='relation' AND l.status='active'", workID, ids).
		Order("c.idx,l.created_at,l.id")
	if err := q.Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		r := byID[row.RelationID]
		// Accepted co-appearance suggestions predate stages and already have a ledger entry.
		if r.Kind == "共同出场" && strings.HasSuffix(r.Note, "章确认稿") {
			r.Kind, r.Note = "", ""
		}
		r.Stages = append(r.Stages, row)
	}
	return nil
}

func relationsBefore(db *gorm.DB, workID string, rels []model.Relation, chapter *model.Chapter) []model.Relation {
	if attachStages(db, workID, rels) != nil {
		return nil
	}
	var chapters []model.Chapter
	if db.Select("id,idx").Where("work_id=?", workID).Find(&chapters).Error != nil {
		return nil
	}
	ids := map[string]int{}
	for _, ch := range chapters {
		ids[ch.ID] = ch.Idx
	}
	turns, err := readTurns(db, workID, ids)
	if err != nil {
		return nil
	}
	var result []model.Relation
	for _, r := range rels {
		for _, stage := range chronologicalStages(r, turns[r.ID]) {
			if chapter != nil && stage.FromChapter >= chapter.Idx {
				break
			}
			r.Kind, r.Note = stage.Value, stage.Note
		}
		r.Stages = nil
		if r.Kind != "" {
			result = append(result, r)
		}
	}
	return result
}
