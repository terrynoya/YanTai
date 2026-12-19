package handler

import (
	"context"
	"sort"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"noveleditor/server/internal/httperr"
	"noveleditor/server/internal/model"
)

type overviewHint struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

func (a *API) GetOverview(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	c.JSON(consts.StatusOK, a.workOverview(work))
}
func (a *API) workOverview(work model.Work) map[string]any {
	var chapters []model.Chapter
	a.DB.Where("work_id = ?", work.ID).Order("idx asc").Find(&chapters)
	confirmed, draft, words := 0, 0, 0
	for _, ch := range chapters {
		words += len([]rune(ch.Body))
		if ch.Status == "confirmed" {
			confirmed++
		} else {
			draft++
		}
	}
	var chars []model.Character
	a.DB.Where("work_id = ?", work.ID).Find(&chars)
	pinned, pending, ignored, active := 0, 0, 0, 0
	for i := range chars {
		normalizeChar(&chars[i])
		switch chars[i].Status {
		case "ignored":
			ignored++
		case "pending":
			pending++
			active++
		default:
			active++
			if chars[i].FrozenJSON != "" && chars[i].FrozenJSON != "[]" {
				pinned++
			}
		}
	}
	var relCount, proposalCount, locCount, eventCount int64
	a.DB.Model(&model.Relation{}).Where("work_id = ?", work.ID).Count(&relCount)
	a.DB.Model(&model.PendingProposal{}).Where("work_id = ? AND status = ?", work.ID, "pending").Count(&proposalCount)
	a.DB.Model(&model.Location{}).Where("work_id = ?", work.ID).Count(&locCount)
	a.DB.Model(&model.Event{}).Where("work_id = ?", work.ID).Count(&eventCount)

	allThreads, _ := timelineThreads(a.DB, work.ID, chapters)
	var threads []model.NarrativeThread
	for _, t := range allThreads {
		if t.Status == "open" {
			threads = append(threads, t)
		}
	}
	openThreads, dueNow, overdue := len(threads), 0, 0
	writingIdx := 0
	for _, ch := range chapters {
		if ch.Status != "confirmed" {
			writingIdx = ch.Idx
			break
		}
		writingIdx = ch.Idx + 1
	}
	if writingIdx == 0 && len(chapters) > 0 {
		writingIdx = chapters[len(chapters)-1].Idx
	}
	for _, th := range threads {
		if th.DueChapter > 0 && th.DueChapter < writingIdx {
			overdue++
		} else if th.DueChapter > 0 && th.DueChapter == writingIdx {
			dueNow++
		}
	}

	// 首次出场排序（按最小章号）
	var apps []model.Appearance
	a.DB.Where("work_id = ?", work.ID).Find(&apps)
	chIdx := map[string]int{}
	for _, ch := range chapters {
		chIdx[ch.ID] = ch.Idx
	}
	first := map[string]int{}
	for _, ap := range apps {
		idx := chIdx[ap.ChapterID]
		if idx <= 0 {
			continue
		}
		if cur, ok := first[ap.CharacterID]; !ok || idx < cur {
			first[ap.CharacterID] = idx
		}
	}
	type debut struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Idx  int    `json:"idx"`
	}
	var debuts []debut
	var never []debut
	for _, ch := range chars {
		if ch.Status == "ignored" {
			continue
		}
		if idx, ok := first[ch.ID]; ok {
			debuts = append(debuts, debut{ID: ch.ID, Name: ch.Name, Idx: idx})
		} else if ch.FrozenJSON != "" && ch.FrozenJSON != "[]" {
			never = append(never, debut{ID: ch.ID, Name: ch.Name})
		}
	}
	sort.Slice(debuts, func(i, j int) bool {
		if debuts[i].Idx == debuts[j].Idx {
			return debuts[i].Name < debuts[j].Name
		}
		return debuts[i].Idx < debuts[j].Idx
	})
	if len(debuts) > 12 {
		debuts = debuts[:12]
	}

	hints := []overviewHint{}
	if confirmed == 0 {
		hints = append(hints, overviewHint{Kind: "empty", Text: "还没有确认稿，全书感将随「本章确认」增加。Agent 不会自动知道你心里的后续。"})
	} else {
		hints = append(hints, overviewHint{Kind: "ok", Text: "当前全书感仅来自已确认章与你的设定；写下一章前请框选出场人物或先写章纲。"})
	}
	if proposalCount > 0 {
		hints = append(hints, overviewHint{Kind: "action", Text: "校对台有 " + itoa(int(proposalCount)) + " 条待采用建议。"})
	}
	if dueNow+overdue > 0 {
		hints = append(hints, overviewHint{Kind: "action", Text: "线索：本章到期 " + itoa(dueNow) + " · 已逾期 " + itoa(overdue) + "。"})
	}
	if len(never) > 0 {
		names := make([]string, 0, len(never))
		for _, n := range never {
			names = append(names, n.Name)
		}
		hints = append(hints, overviewHint{Kind: "warn", Text: "已钉死但尚未出场：" + strings.Join(names, "、")})
	}

	return map[string]any{
		"confirmedChapters": confirmed,
		"draftChapters":     draft,
		"wordCount":         words,
		"charactersActive":  active,
		"charactersPinned":  pinned,
		"charactersPending": pending,
		"charactersIgnored": ignored,
		"relations":         relCount,
		"proposals":         proposalCount,
		"locations":         locCount,
		"events":            eventCount,
		"threadsOpen":       openThreads,
		"threadsDue":        dueNow,
		"threadsOverdue":    overdue,
		"suggestWritingIdx": writingIdx,
		"debutOrder":        debuts,
		"neverAppeared":     never,
		"hints":             hints,
	}
}

type manifestLine struct {
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	Detail    string `json:"detail,omitempty"`
	Source    string `json:"source,omitempty"`
	Removable bool   `json:"removable"`
	CiteID    string `json:"citeId,omitempty"`
}

func (a *API) PreviewManifest(ctx context.Context, c *app.RequestContext) {
	work, err := a.loadWork(c.Param("id"))
	if err != nil {
		httperr.NotFound(c, "作品不存在")
		return
	}
	var req struct {
		ChapterID      string   `json:"chapterId"`
		CitationIDs    []string `json:"citationIds"`
		IncludeThreads *bool    `json:"includeThreads"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		httperr.BadRequest(c, "请求体无效")
		return
	}
	includeThreads := true
	if req.IncludeThreads != nil {
		includeThreads = *req.IncludeThreads
	}
	var chapter *model.Chapter
	var ch model.Chapter
	if req.ChapterID != "" {
		if a.DB.First(&ch, "id = ? AND work_id = ?", req.ChapterID, work.ID).Error == nil {
			chapter = &ch
		}
	}
	parsed := splitCitations(req.CitationIDs)
	var lines []manifestLine
	warnings := []string{}

	if chapter != nil {
		st := "草稿"
		if chapter.Status == "confirmed" {
			st = "已确认，预览不会写入"
		}
		lines = append(lines, manifestLine{
			Kind: "chapter", Label: "写作章：第" + itoa(chapter.Idx) + "章《" + chapter.Title + "》",
			Detail: st, Removable: false,
		})
		var prev model.Chapter
		if a.DB.Where("work_id = ? AND idx < ? AND status = ?", work.ID, chapter.Idx, "confirmed").Order("idx desc").First(&prev).Error == nil {
			lines = append(lines, manifestLine{
				Kind: "window", Label: "前文窗口：第" + itoa(prev.Idx) + "章《" + prev.Title + "》确认稿",
				Source: "第" + itoa(prev.Idx) + "章确认稿", Removable: false,
			})
		} else {
			lines = append(lines, manifestLine{Kind: "window", Label: "前文窗口：无确认稿", Removable: false})
		}
		var future int64
		a.DB.Model(&model.Chapter{}).Where("work_id = ? AND idx > ?", work.ID, chapter.Idx).Count(&future)
		lines = append(lines, manifestLine{
			Kind: "policy", Label: "未来章未注入（跳过 " + itoa(int(future)) + " 章）", Removable: false,
		})
	} else {
		warnings = append(warnings, "未指定写作章。")
	}

	if len(req.CitationIDs) == 0 {
		warnings = append(warnings, "引用篮为空：模型看不到任何角色/地点/选区设定，极易胡写。")
	}
	var outline *model.ChapterOutline
	if chapter != nil {
		outline = a.outlineForChapter(work.ID, chapter.ID, chapter.Idx)
		if outline != nil && (strings.TrimSpace(outline.Beat) != "" || strings.TrimSpace(outline.Synopsis) != "" || strings.TrimSpace(outline.Theme) != "") {
			label := strings.TrimSpace(outline.Beat)
			if label == "" {
				label = strings.TrimSpace(outline.Theme)
			}
			if label == "" {
				rs := []rune(strings.TrimSpace(outline.Synopsis))
				if len(rs) > 40 {
					label = string(rs[:40]) + "…"
				} else {
					label = string(rs)
				}
			}
			lines = append(lines, manifestLine{
				Kind: "outline", Label: "章纲：" + label, Source: "作者意图", Removable: false,
			})
			if names := decodeStringSlice(outline.CastJSON); len(names) > 0 {
				var castNames []string
				var chars []model.Character
				a.DB.Where("work_id = ? AND id IN ?", work.ID, names).Find(&chars)
				nm := map[string]string{}
				for _, ch := range chars {
					nm[ch.ID] = ch.Name
				}
				for _, id := range names {
					if nm[id] != "" {
						castNames = append(castNames, nm[id])
					}
				}
				if len(castNames) > 0 {
					lines = append(lines, manifestLine{
						Kind: "outlineCast", Label: "章纲计划出场：" + strings.Join(castNames, "、"), Removable: false,
					})
				}
			}
			if strings.TrimSpace(outline.Forbid) != "" {
				lines = append(lines, manifestLine{Kind: "outlineForbid", Label: "章纲禁写：" + outline.Forbid, Removable: false})
			}
		} else {
			warnings = append(warnings, "本章尚无章纲提纲；可在「章纲」页写钩子、主题与完整流程。")
		}
	}

	var chars []model.Character
	if len(parsed.Chars) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Chars).Find(&chars)
		chars = dropIgnored(chars)
	}
	for _, ch := range chars {
		detail := ch.Role
		src := "作者设定"
		if ch.Status == "pending" || ch.NeedsReview {
			detail += "〔未校对〕"
		}
		if ch.FrozenJSON != "" && ch.FrozenJSON != "[]" {
			detail += "〔冻结〕"
		}
		lines = append(lines, manifestLine{
			Kind: "character", Label: "角色：" + ch.Name, Detail: strings.TrimSpace(detail),
			Source: src, Removable: true, CiteID: "char:" + ch.ID,
		})
	}
	var rels []model.Relation
	if len(parsed.Rels) > 0 {
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Rels).Find(&rels)
		rels = relationsBefore(a.DB, work.ID, rels, chapter)
	}
	nameOf := map[string]string{}
	for _, ch := range chars {
		nameOf[ch.ID] = ch.Name
	}
	// fill names for relation ends
	if len(rels) > 0 {
		var extra []string
		for _, r := range rels {
			extra = append(extra, r.FromID, r.ToID)
		}
		var more []model.Character
		a.DB.Where("work_id = ? AND id IN ?", work.ID, extra).Find(&more)
		for _, ch := range more {
			nameOf[ch.ID] = ch.Name
		}
	}
	for _, r := range rels {
		lines = append(lines, manifestLine{
			Kind: "relation", Label: "关系：" + nameOf[r.FromID] + "→" + nameOf[r.ToID] + " · " + r.Kind,
			Source: "作者确认边", Removable: true, CiteID: "rel:" + r.ID,
		})
	}
	if len(parsed.Locs) > 0 {
		var locs []model.Location
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Locs).Find(&locs)
		for _, loc := range locs {
			lines = append(lines, manifestLine{
				Kind: "location", Label: "地点：" + loc.Name, Source: "地点库", Removable: true, CiteID: "loc:" + loc.ID,
			})
		}
	}
	if len(parsed.Events) > 0 {
		var events []model.Event
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Events).Find(&events)
		for _, ev := range events {
			lines = append(lines, manifestLine{
				Kind: "event", Label: "事件：第" + itoa(ev.Idx) + "章《" + ev.Title + "》",
				Source: "确认派生", Removable: true, CiteID: "event:" + ev.ID,
			})
		}
	}
	if len(parsed.Chapters) > 0 {
		var cited []model.Chapter
		a.DB.Where("work_id = ? AND id IN ?", work.ID, parsed.Chapters).Find(&cited)
		for _, ch := range cited {
			lines = append(lines, manifestLine{
				Kind: "citeChapter", Label: "引用章节：第" + itoa(ch.Idx) + "章《" + ch.Title + "》",
				Source: "章节窗口", Removable: true, CiteID: "chapter:" + ch.ID,
			})
		}
	}
	for _, p := range parsed.Passages {
		var pch model.Chapter
		if a.DB.First(&pch, "id = ? AND work_id = ?", p.ChapterID, work.ID).Error != nil {
			continue
		}
		lines = append(lines, manifestLine{
			Kind: "passage", Label: "正文选区：第" + itoa(pch.Idx) + "章 [" + itoa(p.From) + ":" + itoa(p.To) + "]",
			Source: "服务端按偏移重读", Removable: true,
			CiteID: "passage:" + p.ChapterID + ":" + itoa(p.From) + ":" + itoa(p.To),
		})
	}

	citedIDs := make([]string, 0, len(chars))
	for _, ch := range chars {
		citedIDs = append(citedIDs, ch.ID)
	}
	ledgerN := 0
	if chapter != nil {
		ledgerN = len(a.ledgerForPrompt(work.ID, chapter.Idx, citedIDs))
		if ledgerN > 0 {
			lines = append(lines, manifestLine{
				Kind: "ledger", Label: "账本切片：早于第" + itoa(chapter.Idx) + "章的入账事实 " + itoa(ledgerN) + " 条",
				Source: "确认稿派生", Removable: false,
			})
		}
	}
	threadLines := []manifestLine{}
	if includeThreads && chapter != nil {
		for _, th := range a.threadsForPrompt(work.ID, chapter.Idx) {
			detail := ""
			src := "线索"
			if th.DueChapter > 0 && th.DueChapter < chapter.Idx {
				detail = "已逾期，原定第" + itoa(th.DueChapter) + "章"
			} else if th.DueChapter > 0 {
				detail = "建议第" + itoa(th.DueChapter) + "章到期"
			}
			threadLines = append(threadLines, manifestLine{
				Kind: "thread", Label: "线索：" + th.Title, Detail: detail, Source: src, Removable: false,
			})
		}
		lines = append(lines, threadLines...)
	}

	// 未注入摘要
	var allChars int64
	a.DB.Model(&model.Character{}).Where("work_id = ? AND status <> ?", work.ID, "ignored").Count(&allChars)
	notCited := int(allChars) - len(chars)
	if notCited < 0 {
		notCited = 0
	}
	skipped := []string{}
	if notCited > 0 {
		skipped = append(skipped, "未引用角色 "+itoa(notCited)+" 名")
	}
	var pend int64
	a.DB.Model(&model.PendingProposal{}).Where("work_id = ? AND status = ?", work.ID, "pending").Count(&pend)
	if pend > 0 {
		skipped = append(skipped, "未采用建议 "+itoa(int(pend))+" 条")
	}
	if outline == nil || (strings.TrimSpace(outline.Beat) == "" && strings.TrimSpace(outline.Synopsis) == "" && strings.TrimSpace(outline.Theme) == "") {
		skipped = append(skipped, "无章纲提纲")
	}

	c.JSON(consts.StatusOK, map[string]any{
		"lines":          lines,
		"warnings":       warnings,
		"notInjected":    skipped,
		"includeThreads": includeThreads,
		"emptyCitations": len(req.CitationIDs) == 0,
		"ledgerCount":    ledgerN,
		"threadCount":    len(threadLines),
	})
}

func (a *API) CharacterLedger(ctx context.Context, c *app.RequestContext) {
	var ch model.Character
	if err := a.DB.First(&ch, "id = ?", c.Param("id")).Error; err != nil {
		httperr.NotFound(c, "角色不存在")
		return
	}
	until := 0
	if v := strings.TrimSpace(string(c.Query("until"))); v != "" {
		until = atoiSafe(v)
	}
	var rows []model.StateLedger
	q := a.DB.Where("work_id = ? AND status = ? AND character_id = ?", ch.WorkID, "active", ch.ID)
	if until > 0 {
		q = q.Where("from_chapter < ?", until)
	}
	q.Order("from_chapter asc").Find(&rows)
	// 也带上与该角色相关的关系账本
	var rels []model.Relation
	a.DB.Where("work_id = ? AND (from_id = ? OR to_id = ?)", ch.WorkID, ch.ID, ch.ID).Find(&rels)

	relLabel := map[string]string{}
	var others []model.Character
	a.DB.Where("work_id = ?", ch.WorkID).Find(&others)
	nameOf := map[string]string{}
	for _, o := range others {
		nameOf[o.ID] = o.Name
	}
	for _, r := range rels {
		relLabel[r.ID] = nameOf[r.FromID] + "→" + nameOf[r.ToID]
	}
	var relFacts []model.StateLedger
	if err := attachStages(a.DB, ch.WorkID, rels); err != nil {
		httperr.Internal(c, "读取关系失败")
		return
	}
	for _, rel := range rels {
		for _, stage := range rel.Stages {
			if until == 0 || stage.FromChapter < until {
				relFacts = append(relFacts, stage)
			}
		}
	}
	type rowView struct {
		ID          string `json:"id"`
		Field       string `json:"field"`
		Value       string `json:"value"`
		FromChapter int    `json:"fromChapter"`
		Source      string `json:"source"`
		ChapterID   string `json:"chapterId"`
		Label       string `json:"label"`
	}
	var items []rowView
	for _, r := range rows {
		label := "角色"
		if r.Field == "present" {
			label = "出场"
		}
		items = append(items, rowView{
			ID: r.ID, Field: r.Field, Value: r.Value, FromChapter: r.FromChapter,
			Source: sourceLabel(r.Source), ChapterID: r.ChapterID, Label: label,
		})
	}
	for _, r := range relFacts {
		items = append(items, rowView{
			ID: r.ID, Field: r.Field, Value: r.Value, FromChapter: r.FromChapter,
			Source: sourceLabel(r.Source), ChapterID: r.ChapterID, Label: relLabel[r.RelationID],
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].FromChapter == items[j].FromChapter {
			return items[i].Label < items[j].Label
		}
		return items[i].FromChapter < items[j].FromChapter
	})
	c.JSON(consts.StatusOK, map[string]any{
		"characterId": ch.ID, "name": ch.Name, "until": until, "items": items,
	})
}

func sourceLabel(s string) string {
	switch s {
	case "canon", "confirm":
		return "确认稿派生"
	case "author":
		return "作者手改"
	case "accept", "proposal":
		return "已采纳建议"
	default:
		if s == "" {
			return "未知来源"
		}
		return s
	}
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + int(c-'0')
	}
	return n
}
