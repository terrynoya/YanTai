package handler

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/model"
	"noveleditor/server/internal/names"
)

type railNode struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Title         string   `json:"title"`
	Summary       string   `json:"summary,omitempty"`
	Offset        int      `json:"offset"`
	Ratio         float64  `json:"ratio"`
	Actors        []string `json:"actors,omitempty"`
	Place         string   `json:"place,omitempty"`
	Source        string   `json:"source,omitempty"`
	OffsetQuality string   `json:"offsetQuality,omitempty"`
}

type railView struct {
	ChapterID string     `json:"chapterId"`
	Idx       int        `json:"idx"`
	Length    int        `json:"length"`
	Nodes     []railNode `json:"nodes"`
}

func kindPriority(kind string) int {
	switch kind {
	case "event":
		return 5
	case "outline":
		return 4
	case "thread":
		return 3
	case "appearance":
		return 2
	case "section":
		return 1
	default:
		return 0
	}
}

// 长文目标节点数：约每 700 字一个，夹在 8–36
func railTargetCount(length int) int {
	n := length / 700
	if n < 8 {
		n = 8
	}
	if length < 2000 {
		n = 5
	}
	if length < 800 {
		n = 3
	}
	if n > 36 {
		n = 36
	}
	return n
}

func (a *API) GetChapterRail(ctx context.Context, c *app.RequestContext) {
	var ch model.Chapter
	if a.DB.First(&ch, "id = ?", c.Param("id")).Error != nil {
		httperr.NotFound(c, "章节不存在")
		return
	}
	c.JSON(consts.StatusOK, a.chapterRail(ch))
}
func (a *API) chapterRail(ch model.Chapter) railView {
	length := utf8.RuneCountInString(ch.Body)
	out := railView{ChapterID: ch.ID, Idx: ch.Idx, Length: length, Nodes: []railNode{}}
	if length == 0 {
		return out
	}

	var raw []railNode

	// 章纲
	if o := a.outlineForChapter(ch.WorkID, ch.ID, ch.Idx); o != nil {
		head := strings.TrimSpace(o.Beat)
		if head == "" {
			head = strings.TrimSpace(o.Theme)
		}
		if head == "" {
			head = strings.TrimSpace(o.Synopsis)
		}
		if head != "" {
			title := strings.TrimSpace(o.Title)
			if title == "" {
				title = "章纲"
			}
			castIDs := decodeStringSlice(o.CastJSON)
			actors := a.characterNames(ch.WorkID, castIDs)
			places := decodeStringSlice(o.PlacesJSON)
			place := ""
			if len(places) > 0 {
				place = places[0]
			}
			sum := strings.TrimSpace(o.Beat)
			if sum == "" {
				sum = head
			}
			raw = append(raw, railNode{
				ID: "outline:" + o.ID, Kind: "outline", Title: clipRail(sum, 16),
				Summary: clipRail(head, 40), Offset: 0, Actors: actors, Place: place, Source: "outline",
			})
		}
	}

	// 事件
	var events []model.Event
	a.DB.Where("work_id = ? AND chapter_id = ?", ch.WorkID, ch.ID).Order("created_at asc").Find(&events)
	for i, ev := range events {
		off, quality := eventOffset(ch.Body, ev, i, len(events), length)
		if evidence := ev.Story.Evidence; evidence != nil {
			if evidenceState(evidence, ch.Body) != "bound" {
				continue
			}
			off, quality = evidence.Start, "exact"
		}
		actors := a.eventActorNames(ev.ID)
		place := ""
		if ev.LocationID != "" {
			var loc model.Location
			if a.DB.First(&loc, "id = ?", ev.LocationID).Error == nil {
				place = loc.Name
			}
		}
		if ev.Story.Place != "" {
			place = ev.Story.Place
		}
		title := strings.TrimSpace(ev.Title)
		if title == "" {
			title = "事件"
		}
		raw = append(raw, railNode{
			ID: "ev:" + ev.ID, Kind: "event", Title: clipRail(title, 16),
			Summary: clipRail(ev.Summary, 40), Offset: off, Actors: actors, Place: place,
			Source: ev.Source, OffsetQuality: quality,
		})
	}

	// 出场（钉死/已校对优先；pending 也带，但合并时优先级低）
	var apps []model.Appearance
	a.DB.Where("work_id = ? AND chapter_id = ?", ch.WorkID, ch.ID).Find(&apps)
	charIDs := make([]string, 0, len(apps))
	for _, ap := range apps {
		charIDs = append(charIDs, ap.CharacterID)
	}
	nameOf := map[string]model.Character{}
	if len(charIDs) > 0 {
		var chars []model.Character
		a.DB.Where("work_id = ? AND id IN ?", ch.WorkID, charIDs).Find(&chars)
		for _, chx := range chars {
			normalizeChar(&chx)
			nameOf[chx.ID] = chx
		}
	}
	for _, ap := range apps {
		chx, ok := nameOf[ap.CharacterID]
		if !ok || chx.Status == "ignored" || !names.LooksLikeName(chx.Name) {
			continue
		}
		off := ap.Offset
		if off < 0 {
			off = 0
		}
		if off >= length {
			off = length - 1
		}
		raw = append(raw, railNode{
			ID: "ap:" + ap.CharacterID, Kind: "appearance",
			Title: clipRail(chx.Name+"出场", 16), Offset: off, Actors: []string{chx.Name},
			Source: chx.Source,
		})
	}

	// 线索：到期章 = 本章
	var threads []model.NarrativeThread
	a.DB.Where("work_id = ? AND status = ? AND (due_id = ? OR (coalesce(due_id,'')='' AND due_chapter = ?))", ch.WorkID, "open", ch.ID, ch.Idx).Find(&threads)
	for _, th := range threads {
		off := length / 2
		raw = append(raw, railNode{
			ID: "th:" + th.ID, Kind: "thread", Title: clipRail("线索·"+th.Title, 16),
			Summary: "本章到期", Offset: off, Source: "thread", OffsetQuality: "approx",
		})
	}

	// 语义节点先合并；长文再用段落/均匀锚点补密度
	minDist := 80
	if length > 8000 {
		minDist = 120
	}
	nodes := mergeRailNodes(raw, minDist)
	nodes = densifyRail(ch.Body, nodes, length)
	if len(nodes) > 40 {
		nodes = nodes[:40]
	}
	if len(nodes) == 0 {
		nodes = placeholderRail(length)
	}
	for i := range nodes {
		if length > 0 {
			nodes[i].Ratio = float64(nodes[i].Offset) / float64(length)
		}
	}
	out.Nodes = nodes
	return out
}

func (a *API) characterNames(workID string, ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	var chars []model.Character
	a.DB.Where("work_id = ? AND id IN ?", workID, ids).Find(&chars)
	out := make([]string, 0, len(chars))
	for _, ch := range chars {
		normalizeChar(&ch)
		if ch.Status == "ignored" || ch.Name == "" {
			continue
		}
		out = append(out, ch.Name)
	}
	return out
}

func (a *API) eventActorNames(eventID string) []string {
	var links []model.EventCharacter
	a.DB.Where("event_id = ?", eventID).Find(&links)
	if len(links) == 0 {
		return nil
	}
	ids := make([]string, 0, len(links))
	for _, l := range links {
		ids = append(ids, l.CharacterID)
	}
	var chars []model.Character
	a.DB.Where("id IN ?", ids).Find(&chars)
	out := make([]string, 0, len(chars))
	for _, ch := range chars {
		if ch.Name != "" {
			out = append(out, ch.Name)
		}
	}
	return out
}

func eventOffset(body string, ev model.Event, i, n, length int) (int, string) {
	for _, needle := range []string{strings.TrimSpace(ev.Title), strings.TrimSpace(ev.Summary)} {
		if needle == "" {
			continue
		}
		runes := []rune(needle)
		if len(runes) > 24 {
			needle = string(runes[:24])
		}
		if idx := strings.Index(body, needle); idx >= 0 {
			return utf8.RuneCountInString(body[:idx]), "exact"
		}
	}
	if n <= 1 {
		return length / 3, "approx"
	}
	return (i + 1) * length / (n + 1), "approx"
}

func mergeRailNodes(raw []railNode, minDist int) []railNode {
	sort.SliceStable(raw, func(i, j int) bool {
		if raw[i].Offset == raw[j].Offset {
			return kindPriority(raw[i].Kind) > kindPriority(raw[j].Kind)
		}
		return raw[i].Offset < raw[j].Offset
	})
	var out []railNode
	for _, n := range raw {
		if len(out) == 0 {
			out = append(out, n)
			continue
		}
		last := &out[len(out)-1]
		if n.Offset-last.Offset < minDist {
			if kindPriority(n.Kind) > kindPriority(last.Kind) {
				*last = n
			} else if kindPriority(n.Kind) == kindPriority(last.Kind) && n.Summary != "" && last.Summary == "" {
				last.Summary = n.Summary
			}
			continue
		}
		out = append(out, n)
	}
	return out
}

func placeholderRail(length int) []railNode {
	return []railNode{
		{ID: "ph:start", Kind: "manual", Title: "章首", Offset: 0, Ratio: 0, OffsetQuality: "approx"},
		{ID: "ph:mid", Kind: "manual", Title: "章中", Offset: length / 2, Ratio: 0.5, OffsetQuality: "approx"},
		{ID: "ph:end", Kind: "manual", Title: "章末", Offset: maxInt(0, length-1), Ratio: 1, OffsetQuality: "approx"},
	}
}

// densifyRail 在语义点不足时，按段落起点补「节」节点，使竖轨覆盖整章进度。
func densifyRail(body string, nodes []railNode, length int) []railNode {
	target := railTargetCount(length)
	if len(nodes) >= target {
		return nodes
	}
	paras := paragraphRailCandidates(body, length)
	if len(paras) == 0 {
		paras = evenRailCandidates(body, length, target)
	}
	merged := append([]railNode{}, nodes...)
	merged = append(merged, paras...)
	// 段落点用更大间距合并，避免贴着事件；再按目标数裁切次要 section
	out := mergeRailNodes(merged, maxInt(100, length/(target*2)))
	if len(out) <= target {
		// 仍不够：均匀补点
		out = mergeRailNodes(append(out, evenRailCandidates(body, length, target)...), maxInt(80, length/(target*2)))
	}
	if len(out) > target+4 {
		out = trimRailToTarget(out, target+4)
	}
	return out
}

func paragraphRailCandidates(body string, length int) []railNode {
	norm := strings.ReplaceAll(body, "\r\n", "\n")
	rs := []rune(norm)
	var out []railNode
	i := 0
	for i < len(rs) {
		for i < len(rs) && (rs[i] == '\n' || rs[i] == ' ' || rs[i] == '\t' || rs[i] == '　') {
			i++
		}
		if i >= len(rs) {
			break
		}
		start := i
		// 段：直到空行（连续两个 \n）或文末
		for i < len(rs) {
			if rs[i] == '\n' && i+1 < len(rs) && rs[i+1] == '\n' {
				break
			}
			i++
		}
		para := strings.TrimSpace(string(rs[start:i]))
		for i < len(rs) && rs[i] == '\n' {
			i++
		}
		if utf8.RuneCountInString(para) < 12 {
			continue
		}
		first := para
		if j := strings.Index(para, "\n"); j >= 0 {
			first = strings.TrimSpace(para[:j])
		}
		if first == "" {
			continue
		}
		out = append(out, railNode{
			ID:            fmtSectionID(start),
			Kind:          "section",
			Title:         clipRail(first, 16),
			Summary:       clipRail(first, 40),
			Offset:        start,
			OffsetQuality: "exact",
			Source:        "section",
		})
	}
	maxPara := railTargetCount(length) * 2
	if len(out) > maxPara && maxPara > 1 {
		step := float64(len(out)-1) / float64(maxPara-1)
		picked := make([]railNode, 0, maxPara)
		for k := 0; k < maxPara; k++ {
			picked = append(picked, out[int(float64(k)*step+0.5)])
		}
		return picked
	}
	return out
}

func evenRailCandidates(body string, length, target int) []railNode {
	if target < 3 {
		target = 3
	}
	rs := []rune(body)
	var out []railNode
	for k := 0; k < target; k++ {
		off := 0
		if target > 1 {
			off = k * (length - 1) / (target - 1)
		}
		if off >= len(rs) {
			off = len(rs) - 1
		}
		if off < 0 {
			off = 0
		}
		end := off + 24
		if end > len(rs) {
			end = len(rs)
		}
		snippet := strings.TrimSpace(string(rs[off:end]))
		snippet = strings.ReplaceAll(snippet, "\n", " ")
		title := clipRail(snippet, 16)
		if title == "" {
			title = "进度"
		}
		out = append(out, railNode{
			ID:            fmtSectionID(off) + ":e",
			Kind:          "section",
			Title:         title,
			Summary:       clipRail(snippet, 40),
			Offset:        off,
			OffsetQuality: "approx",
			Source:        "section",
		})
	}
	return out
}

func trimRailToTarget(nodes []railNode, target int) []railNode {
	if len(nodes) <= target {
		return nodes
	}
	// 优先保留高优先级；section 从中间稀疏删
	var keep []railNode
	var sections []railNode
	for _, n := range nodes {
		if n.Kind == "section" || n.Kind == "manual" {
			sections = append(sections, n)
		} else {
			keep = append(keep, n)
		}
	}
	need := target - len(keep)
	if need < 0 {
		return mergeRailNodes(keep, 1)[:target]
	}
	if len(sections) <= need {
		return mergeRailNodes(append(keep, sections...), 1)
	}
	step := float64(len(sections)-1) / float64(need-1)
	if need == 1 {
		keep = append(keep, sections[len(sections)/2])
		return mergeRailNodes(keep, 1)
	}
	for k := 0; k < need; k++ {
		keep = append(keep, sections[int(float64(k)*step+0.5)])
	}
	return mergeRailNodes(keep, 1)
}

func fmtSectionID(off int) string {
	return "sec:" + itoa(off)
}

func clipRail(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "…"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
