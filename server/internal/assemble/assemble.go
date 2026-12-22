package assemble

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

type Input struct {
	Work          model.Work
	Chapter       *model.Chapter
	PrevChapter   *model.Chapter
	FutureSkipped int
	Characters    []model.Character
	Relations     []model.Relation
	Locations     []model.Location
	Events        []model.Event
	CitedChapters []model.Chapter
	Passages      []Passage
	Outline       *Outline
	Scenes        []Scene
	FocusSceneID  string // 非空=只写该场
	Instruction   string
	MaxChars      int
	Ledger        []Fact
	Threads       []Thread
	CheckOnly     bool
}

type Outline struct {
	Beat     string
	Beats    []string
	Theme    string
	Synopsis string
	Cast     []string
	Places   []string
	Forbid   string
}

// Scene 章内场景单元（注入起草；顺序 = 正文叙事序）。
type Scene struct {
	ID          string
	Ord         int
	Title       string
	Summary     string
	Beat        string
	Tension     int
	Tags        []string
	Cast        []string
	Places      []string
	TargetWords int
	Status      string
}

type Fact struct {
	Name string
	Text string
	From int
}

type Thread struct {
	Title   string
	Due     int
	Overdue bool
}

type Passage struct {
	ChapterIdx int
	Title      string
	Text       string
	From       int
	To         int
}

type Cite struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Role    string   `json:"role"`
	Status  string   `json:"status"`
	Pending bool     `json:"pending"`
	Frozen  []string `json:"frozen"`
}

type Bind struct {
	WritingChapter int    `json:"writingChapter"`
	ChapterTitle   string `json:"chapterTitle"`
	ChapterStatus  string `json:"chapterStatus"`
	PrevConfirmed  *struct {
		Idx   int    `json:"idx"`
		Title string `json:"title"`
	} `json:"prevConfirmed,omitempty"`
	FutureSkipped int    `json:"futureSkipped"`
	Citations     []Cite `json:"citations"`
	Text          string `json:"text"`
}

// MaterialBrief 给 Agent 执行器用：只列引用与章纲事实，不含「去写正文」口吻。
func MaterialBrief(in Input) string {
	var u strings.Builder
	u.WriteString("作品：《" + in.Work.Title + "》")
	if in.Work.Genre != "" {
		u.WriteString("　类型：" + in.Work.Genre)
	}
	u.WriteString("\n")
	if sg := strings.TrimSpace(in.Work.StyleGuide); sg != "" {
		u.WriteString("【叙事风格】" + clip(sg, 400) + "\n")
	}
	if in.Chapter != nil {
		u.WriteString(fmt.Sprintf("当前章：第 %d 章《%s》（%s）\n", in.Chapter.Idx, in.Chapter.Title, in.Chapter.Status))
	}
	if in.Outline != nil && outlineHasContent(in.Outline) {
		u.WriteString("【章纲】")
		if len(in.Outline.Beats) > 0 {
			u.WriteString(" 钩子：" + strings.Join(in.Outline.Beats, " → "))
		} else if strings.TrimSpace(in.Outline.Beat) != "" {
			u.WriteString(" 节拍：" + in.Outline.Beat)
		}
		if strings.TrimSpace(in.Outline.Theme) != "" {
			u.WriteString(" 主题：" + in.Outline.Theme)
		}
		if strings.TrimSpace(in.Outline.Synopsis) != "" {
			u.WriteString(" 提纲：" + clip(in.Outline.Synopsis, 400))
		}
		if len(in.Outline.Cast) > 0 {
			u.WriteString(" 计划出场：" + strings.Join(in.Outline.Cast, "、"))
		}
		if len(in.Outline.Places) > 0 {
			u.WriteString(" 地点：" + strings.Join(in.Outline.Places, "、"))
		}
		if strings.TrimSpace(in.Outline.Forbid) != "" {
			u.WriteString(" 禁写：" + in.Outline.Forbid)
		}
		u.WriteString("\n")
	}
	if len(in.Scenes) > 0 {
		u.WriteString(fmt.Sprintf("【场景链】%d 场（按序）", len(in.Scenes)))
		for _, sc := range in.Scenes {
			u.WriteString(fmt.Sprintf(" · %d.%s", sc.Ord+1, sc.Title))
		}
		u.WriteString("\n")
	}
	if len(in.Characters) > 0 {
		u.WriteString("【引用角色】")
		for i, ch := range in.Characters {
			if i > 0 {
				u.WriteString("、")
			}
			u.WriteString(ch.Name)
			if ch.Role != "" {
				u.WriteString("(" + ch.Role + ")")
			}
		}
		u.WriteString("\n")
	}
	if len(in.Locations) > 0 {
		u.WriteString("【引用地点】")
		for i, loc := range in.Locations {
			if i > 0 {
				u.WriteString("、")
			}
			u.WriteString(loc.Name)
		}
		u.WriteString("\n")
	}
	if len(in.Events) > 0 {
		u.WriteString("【引用事件】")
		for i, ev := range in.Events {
			if i > 0 {
				u.WriteString("、")
			}
			if ev.Source == "planned" || ev.Source == "plan" {
				u.WriteString("〔计划〕")
			}
			u.WriteString(fmt.Sprintf("第%d章·%s", ev.Idx, ev.Title))
		}
		u.WriteString("\n")
	}
	if len(in.Passages) > 0 {
		u.WriteString(fmt.Sprintf("【引用正文选区】%d 段\n", len(in.Passages)))
	}
	if len(in.CitedChapters) > 0 {
		u.WriteString(fmt.Sprintf("【引用章节】%d 章\n", len(in.CitedChapters)))
	}
	if u.Len() < 20 {
		u.WriteString("（本轮无引用材料）\n")
	}
	return u.String()
}

func Messages(in Input) []llm.Message {
	maxChars := in.MaxChars
	if maxChars <= 0 {
		maxChars = 2500
	}
	var b strings.Builder
	if in.CheckOnly {
		b.WriteString("你是长篇一致性检查助手。只分析、不写正文、不改设定。\n")
		b.WriteString("对照钉死设定、章纲、线索任务与已入账事实，列出可能矛盾；每条用短句说明，并标注依据（设定/第几章/线索）。\n")
		b.WriteString("若无明显问题，明确写「未发现硬性矛盾」。不要扩写情节。\n")
	} else if focus := focusScene(in); focus != nil {
		b.WriteString("你是长篇网文的写作助手。本次只写【一个场景】的正文片段，不要写其他场。\n")
		b.WriteString("禁止发明未给出的人物姓名、未给出的关系反转、以及未授权的死亡。\n")
		b.WriteString("不要把设定条目原样贴进正文。不要写未来章剧情或下一场预告长段。\n")
		b.WriteString("冻结项必须遵守。情节须服务本场摘要与章纲禁写项。\n")
		b.WriteString(fmt.Sprintf("本场目标约 %d 字。\n", maxChars))
	} else {
		b.WriteString("你是长篇网文的写作助手，只根据给定设定与本章任务写正文。\n")
		b.WriteString("禁止发明未给出的人物姓名、未给出的关系反转、以及未授权的死亡。\n")
		b.WriteString("不要把设定条目原样贴进正文。不要写未来章剧情。\n")
		b.WriteString("冻结项必须遵守，不得改名、改死、改核心设定。未校对角色不得当成已钉死事实。\n")
		b.WriteString("上一章窗口若给出，只来自确认稿；不得使用未提供的后续章节。\n")
		b.WriteString("若给出本章章纲，情节须服务章纲节拍与禁写项；不得无视计划出场名单擅自换主角。\n")
		b.WriteString("若给出【本章场景链】，须按场序推进情节；每场篇幅大致符合该场目标字数；不得合并打乱场序或跳过关键场。\n")
		b.WriteString("无场景链时仍可写，但控文较弱——优先服务章纲提纲。\n")
		b.WriteString(fmt.Sprintf("本章正文目标约 %d 字，请写到接近这个篇幅。场景链各场字数合计应与该目标一致；若旧配额合计明显不同，以本章目标为准。\n", maxChars))
	}
	sys := b.String()

	var u strings.Builder
	u.WriteString("作品：《" + in.Work.Title + "》")
	if in.Work.Genre != "" {
		u.WriteString("　类型：" + in.Work.Genre)
	}
	if in.Work.POV != "" {
		u.WriteString("　人称：" + in.Work.POV)
	}
	u.WriteString("\n")
	if sg := strings.TrimSpace(in.Work.StyleGuide); sg != "" {
		u.WriteString("【叙事风格】" + clip(sg, 600) + "\n")
	}
	if in.Chapter != nil {
		u.WriteString(fmt.Sprintf("写作章：第 %d 章《%s》\n", in.Chapter.Idx, in.Chapter.Title))
		if strings.TrimSpace(in.Chapter.Body) != "" {
			u.WriteString("本章已有正文（续写时尊重已写内容）：\n")
			u.WriteString(clip(in.Chapter.Body, 4000))
			u.WriteString("\n")
		}
	}
	if in.PrevChapter != nil && strings.TrimSpace(in.PrevChapter.Body) != "" {
		u.WriteString(fmt.Sprintf("上一确认章第 %d 章《%s》窗口：\n%s\n", in.PrevChapter.Idx, in.PrevChapter.Title, clip(in.PrevChapter.Body, 2500)))
	} else if in.Chapter != nil && in.Chapter.Idx > 1 {
		u.WriteString("此前没有确认稿可注入（未确认章不作为前文窗口）。\n")
	}
	if in.FutureSkipped > 0 {
		u.WriteString(fmt.Sprintf("已跳过之后 %d 章，不注入未来剧情。\n", in.FutureSkipped))
	}
	if in.Outline != nil && outlineHasContent(in.Outline) {
		u.WriteString("\n【本章章纲 · 作者意图】\n")
		if len(in.Outline.Beats) > 0 {
			u.WriteString("钩子条目：\n")
			for i, b := range in.Outline.Beats {
				u.WriteString(fmt.Sprintf("%d. %s\n", i+1, b))
			}
		} else if strings.TrimSpace(in.Outline.Beat) != "" {
			u.WriteString("节拍：" + in.Outline.Beat + "\n")
		}
		if strings.TrimSpace(in.Outline.Theme) != "" {
			u.WriteString("主题：" + in.Outline.Theme + "\n")
		}
		if strings.TrimSpace(in.Outline.Synopsis) != "" {
			u.WriteString("完整提纲：\n" + clip(in.Outline.Synopsis, 2500) + "\n")
		}
		if len(in.Outline.Cast) > 0 {
			u.WriteString("计划出场：" + strings.Join(in.Outline.Cast, "、") + "\n")
		}
		if len(in.Outline.Places) > 0 {
			u.WriteString("计划地点：" + strings.Join(in.Outline.Places, "、") + "\n")
		}
		if strings.TrimSpace(in.Outline.Forbid) != "" {
			u.WriteString("禁写：" + in.Outline.Forbid + "\n")
		}
	}
	if focus := focusScene(in); focus != nil {
		u.WriteString("\n【本场任务 · 只写这一场】\n")
		u.WriteString(fmt.Sprintf("场序 %d · 《%s》", focus.Ord+1, focus.Title))
		if focus.TargetWords > 0 {
			u.WriteString(fmt.Sprintf("（约 %d 字）", focus.TargetWords))
		}
		if focus.Tension > 0 {
			u.WriteString(fmt.Sprintf(" 张力%d", focus.Tension))
		}
		u.WriteString("\n")
		if focus.Beat != "" {
			u.WriteString("节拍：" + focus.Beat + "\n")
		}
		if strings.TrimSpace(focus.Summary) != "" {
			u.WriteString("摘要：\n" + clip(focus.Summary, 800) + "\n")
		}
		if len(focus.Cast) > 0 {
			u.WriteString("出场：" + strings.Join(focus.Cast, "、") + "\n")
		}
		if len(focus.Places) > 0 {
			u.WriteString("地点：" + strings.Join(focus.Places, "、") + "\n")
		}
		if len(focus.Tags) > 0 {
			u.WriteString("标签：" + strings.Join(focus.Tags, "、") + "\n")
		}
		u.WriteString("\n【同章其他场（勿展开成文，仅作衔接参考）】\n")
		for _, sc := range in.Scenes {
			mark := ""
			if sc.ID != "" && sc.ID == focus.ID {
				mark = " ← 当前"
			} else if sc.Ord == focus.Ord && focus.ID == "" {
				mark = " ← 当前"
			}
			u.WriteString(fmt.Sprintf("%d. 《%s》%s：%s\n", sc.Ord+1, sc.Title, mark, clip(sc.Summary, 80)))
		}
	} else if len(in.Scenes) > 0 {
		u.WriteString("\n【本章场景链 · 正文须按此顺序展开】\n")
		for _, sc := range in.Scenes {
			u.WriteString(fmt.Sprintf("%d. 《%s》", sc.Ord+1, sc.Title))
			if sc.TargetWords > 0 {
				u.WriteString(fmt.Sprintf("（约 %d 字）", sc.TargetWords))
			}
			if sc.Tension > 0 {
				u.WriteString(fmt.Sprintf(" 张力%d", sc.Tension))
			}
			if sc.Beat != "" {
				u.WriteString(" · " + sc.Beat)
			}
			u.WriteString("\n")
			if strings.TrimSpace(sc.Summary) != "" {
				u.WriteString(clip(sc.Summary, 400) + "\n")
			}
			if len(sc.Cast) > 0 {
				u.WriteString("  出场：" + strings.Join(sc.Cast, "、") + "\n")
			}
			if len(sc.Places) > 0 {
				u.WriteString("  地点：" + strings.Join(sc.Places, "、") + "\n")
			}
			if len(sc.Tags) > 0 {
				u.WriteString("  标签：" + strings.Join(sc.Tags, "、") + "\n")
			}
		}
	} else if in.Outline != nil && outlineHasContent(in.Outline) && !in.CheckOnly {
		u.WriteString("\n【提示】本章尚无场景链，控文偏弱；若作者要求可先拆场景再写。\n")
	}
	if len(in.Passages) > 0 {
		u.WriteString("\n【引用正文选区 · 服务端按偏移重读】\n")
		for _, p := range in.Passages {
			u.WriteString(fmt.Sprintf("- 第 %d 章《%s》[%d:%d]\n%s\n", p.ChapterIdx, p.Title, p.From, p.To, clip(p.Text, 1200)))
		}
	}
	if len(in.Characters) > 0 {
		u.WriteString("\n【引用角色 · 服务端快照】\n")
		for _, ch := range in.Characters {
			u.WriteString("- " + ch.Name)
			if ch.Role != "" {
				u.WriteString("（" + ch.Role + "）")
			}
			if ch.Status == "pending" || ch.NeedsReview {
				u.WriteString("〔未校对，不得当作者事实〕")
			}
			if strings.TrimSpace(ch.AliasesJSON) != "" && ch.AliasesJSON != "[]" {
				u.WriteString(" 别名：" + ch.AliasesJSON)
			}
			u.WriteString("\n")
			if strings.TrimSpace(ch.Bio) != "" {
				u.WriteString(clip(ch.Bio, 800) + "\n")
			}
			if strings.TrimSpace(ch.FrozenJSON) != "" && ch.FrozenJSON != "[]" {
				u.WriteString("冻结项：" + ch.FrozenJSON + "\n")
			}
		}
	}
	if len(in.Locations) > 0 {
		u.WriteString("\n【引用地点 · 服务端快照】\n")
		for _, loc := range in.Locations {
			u.WriteString("- " + loc.Name + "\n")
		}
	}
	if len(in.Events) > 0 {
		u.WriteString("\n【引用事件 · 服务端快照】\n")
		for _, ev := range in.Events {
			if ev.Source == "planned" || ev.Source == "plan" {
				u.WriteString("- 〔计划，仅供构思，不能作为人物已知事实〕")
			} else {
				u.WriteString("- ")
			}
			u.WriteString(fmt.Sprintf("第 %d 章《%s》", ev.Idx, ev.Title))
			if strings.TrimSpace(ev.Summary) != "" {
				u.WriteString("：" + clip(ev.Summary, 400))
			}
			u.WriteString("\n")
		}
	}
	if len(in.Threads) > 0 {
		u.WriteString("\n【未回收线索 · 写到本章须交代或推进】\n")
		for _, th := range in.Threads {
			u.WriteString(fmt.Sprintf("- %s", th.Title))
			if th.Overdue {
				u.WriteString(fmt.Sprintf("〔已逾期，原定第 %d 章〕", th.Due))
			} else if th.Due > 0 {
				u.WriteString(fmt.Sprintf("（建议第 %d 章到期）", th.Due))
			}
			u.WriteString("\n")
		}
	}
	if len(in.CitedChapters) > 0 {
		u.WriteString("\n【引用章节 · 服务端窗口】\n")
		for _, ch := range in.CitedChapters {
			u.WriteString(fmt.Sprintf("- 第 %d 章《%s》\n%s\n", ch.Idx, ch.Title, clip(ch.Body, 1800)))
		}
	}
	if len(in.Ledger) > 0 {
		u.WriteString("\n【已入账事实 · 仅早于本章的确认稿】\n")
		for _, f := range in.Ledger {
			u.WriteString(fmt.Sprintf("- 第 %d 章起 %s：%s\n", f.From, f.Name, f.Text))
		}
	}
	if len(in.Relations) > 0 {
		u.WriteString("\n【引用关系 · 服务端快照】\n")
		nameOf := map[string]string{}
		for _, ch := range in.Characters {
			nameOf[ch.ID] = ch.Name
		}
		for _, r := range in.Relations {
			from, to := nameOf[r.FromID], nameOf[r.ToID]
			if from == "" {
				from = r.FromID
			}
			if to == "" {
				to = r.ToID
			}
			u.WriteString(fmt.Sprintf("- %s → %s：%s", from, to, r.Kind))
			if r.Note != "" {
				u.WriteString("（" + clip(r.Note, 200) + "）")
			}
			u.WriteString("\n")
		}
	}
	u.WriteString("\n作者指令：\n")
	u.WriteString(strings.TrimSpace(in.Instruction))
	if strings.TrimSpace(in.Instruction) == "" {
		u.WriteString("（无额外指令，按引用设定续写本章。）")
	}
	return []llm.Message{
		{Role: "system", Content: sys},
		{Role: "user", Content: u.String()},
	}
}

func Explain(in Input) Bind {
	b := Bind{Citations: []Cite{}}
	if in.Chapter != nil {
		b.WritingChapter = in.Chapter.Idx
		b.ChapterTitle = in.Chapter.Title
		b.ChapterStatus = in.Chapter.Status
	}
	if in.PrevChapter != nil {
		b.PrevConfirmed = &struct {
			Idx   int    `json:"idx"`
			Title string `json:"title"`
		}{Idx: in.PrevChapter.Idx, Title: in.PrevChapter.Title}
	}
	b.FutureSkipped = in.FutureSkipped
	for _, ch := range in.Characters {
		pending := ch.Status == "pending" || ch.NeedsReview
		fr := parseFrozen(ch.FrozenJSON)
		b.Citations = append(b.Citations, Cite{
			ID: ch.ID, Name: ch.Name, Role: ch.Role, Status: ch.Status,
			Pending: pending, Frozen: fr,
		})
	}
	var t strings.Builder
	if in.Chapter != nil {
		t.WriteString(fmt.Sprintf("写作章：第 %d 章《%s》", in.Chapter.Idx, in.Chapter.Title))
		if in.Chapter.Status == "confirmed" {
			t.WriteString("（已确认，预览不会写入）")
		} else {
			t.WriteString("（草稿）")
		}
		t.WriteString("。")
	}
	if b.PrevConfirmed != nil {
		t.WriteString(fmt.Sprintf("前文窗口：第 %d 章《%s》确认稿。", b.PrevConfirmed.Idx, b.PrevConfirmed.Title))
	} else {
		t.WriteString("前文窗口：无确认稿。")
	}
	t.WriteString(fmt.Sprintf("未来章未注入（跳过 %d 章）。", b.FutureSkipped))
	if n := len(in.Ledger); n > 0 {
		t.WriteString(fmt.Sprintf("已注入 %d 条早于本章的入账事实。", n))
	}
	if in.Outline != nil && outlineHasContent(in.Outline) {
		t.WriteString("已注入本章章纲。")
	}
	if n := len(in.Scenes); n > 0 {
		t.WriteString(fmt.Sprintf("已注入场景链 %d 场。", n))
	}
	if n := len(in.Threads); n > 0 {
		t.WriteString(fmt.Sprintf("未回收线索 %d 条须在本章推进。", n))
	}
	if in.CheckOnly {
		t.WriteString("模式：只检查不写正文。")
	}
	if n := len(in.Passages); n > 0 {
		t.WriteString(fmt.Sprintf("正文选区 %d 段。", n))
	}
	if n := len(in.Locations); n > 0 {
		t.WriteString(fmt.Sprintf("地点 %d 处。", n))
	}
	if n := len(in.Events); n > 0 {
		t.WriteString(fmt.Sprintf("事件 %d 条。", n))
	}
	if n := len(in.CitedChapters); n > 0 {
		t.WriteString(fmt.Sprintf("引用章节 %d 章。", n))
	}
	parts := []string{}
	for _, c := range b.Citations {
		name := c.Name
		if c.Pending {
			name += "〔未校对〕"
		}
		if len(c.Frozen) > 0 {
			name += "〔冻结〕"
		}
		parts = append(parts, name)
	}
	for _, p := range in.Passages {
		parts = append(parts, fmt.Sprintf("选区·第%d章", p.ChapterIdx))
	}
	for _, loc := range in.Locations {
		parts = append(parts, "地点·"+loc.Name)
	}
	for _, ev := range in.Events {
		parts = append(parts, "事件·"+ev.Title)
	}
	for _, ch := range in.CitedChapters {
		parts = append(parts, fmt.Sprintf("第%d章", ch.Idx))
	}
	if len(parts) == 0 {
		t.WriteString("引用篮为空。")
	} else {
		t.WriteString("引用：" + strings.Join(parts, "、") + "。")
	}
	b.Text = t.String()
	return b
}

func parseFrozen(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	return items
}

func outlineHasContent(o *Outline) bool {
	if o == nil {
		return false
	}
	return strings.TrimSpace(o.Beat) != "" || len(o.Beats) > 0 || strings.TrimSpace(o.Theme) != "" ||
		strings.TrimSpace(o.Synopsis) != "" || len(o.Cast) > 0 || strings.TrimSpace(o.Forbid) != ""
}

func focusScene(in Input) *Scene {
	id := strings.TrimSpace(in.FocusSceneID)
	if id == "" || len(in.Scenes) == 0 {
		return nil
	}
	for i := range in.Scenes {
		if in.Scenes[i].ID == id {
			return &in.Scenes[i]
		}
	}
	return nil
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
