package handler

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/model"
)

type searchHit struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Label     string `json:"label"`
	Snippet   string `json:"snippet"`
	ChapterID string `json:"chapterId,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Idx       int    `json:"idx,omitempty"`
}

func (a *API) SearchWork(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	q := strings.TrimSpace(string(c.Query("q")))
	if utf8.RuneCountInString(q) < 1 {
		c.JSON(consts.StatusOK, map[string]any{"items": []searchHit{}})
		return
	}
	c.JSON(consts.StatusOK, map[string]any{"items": a.searchWork(work, q), "q": q})
}
func (a *API) searchWork(work model.Work, q string) []searchHit {
	qLower := strings.ToLower(q)
	var items []searchHit

	var chars []model.Character
	a.DB.Where("work_id = ? AND status <> ?", work.ID, "ignored").Find(&chars)
	for _, ch := range chars {
		if containsFold(ch.Name, q) || containsFold(ch.Role, q) || containsFold(ch.Bio, q) || containsFold(ch.AliasesJSON, q) {
			items = append(items, searchHit{
				Kind: "character", ID: ch.ID, Label: ch.Name,
				Snippet: clipHit(ch.Role+" "+ch.Bio, 80),
			})
		}
	}

	var locs []model.Location
	a.DB.Where("work_id = ?", work.ID).Find(&locs)
	for _, loc := range locs {
		if containsFold(loc.Name, q) {
			items = append(items, searchHit{Kind: "location", ID: loc.ID, Label: loc.Name, Snippet: "地点"})
		}
	}

	var events []model.Event
	a.DB.Where("work_id = ?", work.ID).Find(&events)
	for _, ev := range events {
		if containsFold(ev.Title, q) || containsFold(ev.Summary, q) {
			items = append(items, searchHit{
				Kind: "event", ID: ev.ID, Label: ev.Title, ChapterID: ev.ChapterID, Idx: ev.Idx,
				Snippet: clipHit(ev.Summary, 80),
			})
		}
	}

	var chapters []model.Chapter
	a.DB.Where("work_id = ?", work.ID).Order("idx asc").Find(&chapters)
	for _, ch := range chapters {
		if containsFold(ch.Title, q) {
			items = append(items, searchHit{
				Kind: "chapter", ID: ch.ID, Label: ch.Title, ChapterID: ch.ID, Idx: ch.Idx,
				Snippet: clipHit(ch.Summary, 80),
			})
		}
		if off := strings.Index(strings.ToLower(ch.Body), qLower); off >= 0 || (!isASCII(q) && strings.Contains(ch.Body, q)) {
			pos := strings.Index(ch.Body, q)
			if pos < 0 {
				pos = indexFold(ch.Body, q)
			}
			if pos >= 0 {
				runeOff := utf8.RuneCountInString(ch.Body[:pos])
				needle := q
				if pos+len(q) <= len(ch.Body) && strings.EqualFold(ch.Body[pos:pos+len(q)], q) {
					needle = ch.Body[pos : pos+len(q)]
				} else if i := strings.Index(ch.Body, q); i >= 0 {
					needle = q
					pos = i
					runeOff = utf8.RuneCountInString(ch.Body[:pos])
				}
				items = append(items, searchHit{
					Kind: "passage", ID: ch.ID + ":" + itoa(pos), Label: ch.Title,
					ChapterID: ch.ID, Idx: ch.Idx, Offset: runeOff,
					Snippet: snippetAround(ch.Body, needle, 36),
				})
			}
		}
		if len(items) > 60 {
			break
		}
	}
	if len(items) > 40 {
		items = items[:40]
	}
	return items
}

func containsFold(hay, needle string) bool {
	if needle == "" {
		return false
	}
	if strings.Contains(hay, needle) {
		return true
	}
	return strings.Contains(strings.ToLower(hay), strings.ToLower(needle))
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 127 {
			return false
		}
	}
	return true
}

func indexFold(hay, needle string) int {
	return strings.Index(strings.ToLower(hay), strings.ToLower(needle))
}

func clipHit(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
