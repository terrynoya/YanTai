package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"gorm.io/gorm"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/model"
	"noveleditor/server/internal/review"
)

type reviewItem struct {
	Character   model.Character `json:"character"`
	Appearances []reviewApp     `json:"appearances"`
	Total       int             `json:"total"`
}

type reviewApp struct {
	ChapterID string `json:"chapterId"`
	Idx       int    `json:"idx"`
	Title     string `json:"title"`
	Count     int    `json:"count"`
	Snippet   string `json:"snippet"`
}

func dropIgnored(chars []model.Character) []model.Character {
	var out []model.Character
	for _, ch := range chars {
		normalizeChar(&ch)
		if ch.Status == "ignored" {
			continue
		}
		out = append(out, ch)
	}
	return out
}

func normalizeChar(ch *model.Character) {
	if ch.AliasesJSON == "" {
		ch.AliasesJSON = "[]"
	}
	if ch.Status != "" {
		ch.NeedsReview = ch.Status == "pending"
		return
	}
	if ch.NeedsReview {
		ch.Status = "pending"
		return
	}
	ch.Status = "pinned"
}

func (a *API) GetReview(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	c.JSON(consts.StatusOK, a.workReview(work))
}
func (a *API) workReview(work model.Work) map[string]any {
	var chars []model.Character
	a.DB.Where("work_id = ?", work.ID).Order("created_at asc").Find(&chars)
	var chapters []model.Chapter
	a.DB.Where("work_id = ?", work.ID).Order("idx asc").Find(&chapters)
	var apps []model.Appearance
	a.DB.Where("work_id = ?", work.ID).Find(&apps)

	chMap := map[string]model.Chapter{}
	for _, ch := range chapters {
		chMap[ch.ID] = ch
	}
	byChar := map[string][]model.Appearance{}
	for _, ap := range apps {
		byChar[ap.CharacterID] = append(byChar[ap.CharacterID], ap)
	}

	var pending, none []reviewItem
	var names []review.Name
	var targets []map[string]string
	pinned, ignored := 0, 0
	for i := range chars {
		normalizeChar(&chars[i])
		ch := chars[i]
		names = append(names, review.Name{ID: ch.ID, Name: ch.Name, Status: ch.Status})
		switch ch.Status {
		case "ignored":
			ignored++
			continue
		case "pinned":
			pinned++
		}
		targets = append(targets, map[string]string{"id": ch.ID, "name": ch.Name, "status": ch.Status})
		item := reviewItem{Character: ch}
		for _, ap := range byChar[ch.ID] {
			chap := chMap[ap.ChapterID]
			item.Appearances = append(item.Appearances, reviewApp{
				ChapterID: ap.ChapterID, Idx: chap.Idx, Title: chap.Title, Count: ap.Count,
				Snippet: snippetAround(chap.Body, ch.Name, 36),
			})
			item.Total += ap.Count
		}
		if ch.Status == "pending" {
			pending = append(pending, item)
			if item.Total == 0 {
				none = append(none, item)
			}
		}
	}

	return map[string]any{
		"pending":      pending,
		"noAppearance": none,
		"mergePairs":   review.Suggest(names, 24),
		"pinned":       pinned,
		"ignored":      ignored,
		"targets":      targets,
	}
}

func (a *API) PinCharacter(ctx context.Context, c *app.RequestContext) {
	ch, err := a.loadChar(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "角色不存在")
		return
	}
	if ch.Status == "ignored" {
		httperr.BadRequest(c, "已忽略的角色不能直接钉死，请先恢复")
		return
	}
	now := time.Now()
	ch.Status = "pinned"
	ch.NeedsReview = false
	if ch.Role == "导入待校对" {
		ch.Role = "角色"
	}
	ch.UpdatedAt = now
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "钉死失败")
		return
	}
	c.JSON(consts.StatusOK, ch)
}

func (a *API) IgnoreCharacter(ctx context.Context, c *app.RequestContext) {
	ch, err := a.loadChar(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "角色不存在")
		return
	}
	if canvasCharacterLinked(a.DB, ch.WorkID, ch.ID) {
		httperr.Conflict(c, "角色存在场景安排或场末关系，请先解除")
		return
	}
	ch.Status = "ignored"
	ch.NeedsReview = false
	ch.UpdatedAt = time.Now()
	if err := a.DB.Save(&ch).Error; err != nil {
		httperr.Internal(c, "忽略失败")
		return
	}
	a.rewriteCanvas(ch.WorkID, nil, []string{ch.ID})
	c.JSON(consts.StatusOK, ch)
}

func (a *API) MergeCharacter(ctx context.Context, c *app.RequestContext) {
	src, err := a.loadChar(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "角色不存在")
		return
	}
	var req struct {
		IntoID string `json:"intoId"`
	}
	if err := c.BindAndValidate(&req); err != nil || req.IntoID == "" {
		httperr.BadRequest(c, "需要 intoId")
		return
	}
	if req.IntoID == src.ID {
		httperr.BadRequest(c, "不能与自己合并")
		return
	}
	dst, err := a.loadChar(req.IntoID)
	if err != nil || dst.WorkID != src.WorkID {
		httperr.NotFound(c, "目标角色不存在")
		return
	}
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if canvasCharacterLinked(tx, src.WorkID, src.ID) {
			return fmt.Errorf("角色存在场景安排或场末关系，请先解除")
		}
		aliases := parseAliases(dst.AliasesJSON)
		aliases = appendAlias(aliases, src.Name)
		for _, al := range parseAliases(src.AliasesJSON) {
			aliases = appendAlias(aliases, al)
		}
		raw, _ := json.Marshal(aliases)
		dst.AliasesJSON = string(raw)
		if dst.Status == "pending" && src.Status == "pinned" {
			dst.Status = "pinned"
			dst.NeedsReview = false
		}
		dst.UpdatedAt = time.Now()
		if err := tx.Save(&dst).Error; err != nil {
			return err
		}
		var apps []model.Appearance
		tx.Where("character_id = ?", src.ID).Find(&apps)
		for _, ap := range apps {
			var exist model.Appearance
			q := tx.Where("chapter_id = ? AND character_id = ?", ap.ChapterID, dst.ID).First(&exist)
			if q.Error == nil {
				exist.Count += ap.Count
				if err := tx.Save(&exist).Error; err != nil {
					return err
				}
				if err := tx.Delete(&ap).Error; err != nil {
					return err
				}
			} else {
				ap.CharacterID = dst.ID
				if err := tx.Save(&ap).Error; err != nil {
					return err
				}
			}
		}
		if err := tx.Model(&model.Relation{}).Where("from_id = ?", src.ID).Update("from_id", dst.ID).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.Relation{}).Where("to_id = ?", src.ID).Update("to_id", dst.ID).Error; err != nil {
			return err
		}
		return tx.Delete(&src).Error
	})
	if err != nil {
		httperr.Internal(c, "合并失败")
		return
	}
	a.rewriteCanvas(dst.WorkID, map[string]string{src.ID: dst.ID}, []string{src.ID})
	normalizeChar(&dst)
	c.JSON(consts.StatusOK, dst)
}

func (a *API) SplitCharacter(ctx context.Context, c *app.RequestContext) {
	src, err := a.loadChar(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "角色不存在")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = c.BindAndValidate(&req)
	name := strings.TrimSpace(req.Name)
	aliases := parseAliases(src.AliasesJSON)
	if name == "" || name == src.Name {
		httperr.BadRequest(c, "请指定要拆出的别名")
		return
	}
	kept := make([]string, 0, len(aliases))
	found := false
	for _, al := range aliases {
		if al == name {
			found = true
			continue
		}
		kept = append(kept, al)
	}
	if !found {
		httperr.BadRequest(c, "该名称不在别名中")
		return
	}
	raw, _ := json.Marshal(kept)
	src.AliasesJSON = string(raw)
	src.UpdatedAt = time.Now()
	now := time.Now()
	neu := model.Character{
		ID: id.New(), WorkID: src.WorkID, Name: name, Role: "导入待校对",
		Bio: "从「" + src.Name + "」拆出，待校对。", FrozenJSON: "[]",
		Source: "split", Status: "pending", NeedsReview: true, AliasesJSON: "[]",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := a.DB.Save(&src).Error; err != nil {
		httperr.Internal(c, "拆分失败")
		return
	}
	if err := a.DB.Create(&neu).Error; err != nil {
		httperr.Internal(c, "拆分失败")
		return
	}
	c.JSON(consts.StatusOK, map[string]any{"from": src, "created": neu})
}

func (a *API) loadChar(id string) (model.Character, error) {
	var ch model.Character
	err := a.DB.First(&ch, "id = ?", id).Error
	if err == nil {
		normalizeChar(&ch)
	}
	return ch, err
}

func (a *API) rewriteCanvas(workID string, replace map[string]string, remove []string) {
	var page model.Page
	if err := a.DB.Where("work_id = ? AND kind = ?", workID, "relation").Order("sort asc").First(&page).Error; err != nil {
		return
	}
	doc := parseCanvas(page.CanvasJSON)
	drop := map[string]bool{}
	for _, id := range remove {
		drop[id] = true
	}
	var nodes []canvasNode
	for _, n := range doc.Nodes {
		if to, ok := replace[n.EntityID]; ok {
			n.EntityID = to
			n.ID = "n-" + to
		}
		if drop[n.EntityID] {
			continue
		}
		nodes = append(nodes, n)
	}
	doc.Nodes = nodes
	raw, err := json.Marshal(doc)
	if err != nil {
		return
	}
	page.CanvasJSON = string(raw)
	page.UpdatedAt = time.Now()
	_ = a.DB.Save(&page).Error
}

func parseAliases(raw string) []string {
	var out []string
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func appendAlias(list []string, name string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return list
	}
	for _, x := range list {
		if x == name {
			return list
		}
	}
	return append(list, name)
}

func snippetAround(body, name string, radius int) string {
	if name == "" || body == "" {
		return ""
	}
	i := strings.Index(body, name)
	if i < 0 {
		return ""
	}
	rs := []rune(body)
	// find rune index
	startByte := i
	prefix := []rune(body[:startByte])
	at := len(prefix)
	from := at - radius
	if from < 0 {
		from = 0
	}
	to := at + utf8.RuneCountInString(name) + radius
	if to > len(rs) {
		to = len(rs)
	}
	s := string(rs[from:to])
	if from > 0 {
		s = "…" + s
	}
	if to < len(rs) {
		s += "…"
	}
	return strings.ReplaceAll(s, "\n", " ")
}
