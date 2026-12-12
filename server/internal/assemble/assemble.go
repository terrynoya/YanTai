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
	Instruction   string
	MaxChars      int
	Ledger        []Fact
	Threads       []Thread
}

type Fact struct {
	Name string
	Text string
	From int
}

type Thread struct {
	Title string
	Due   int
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

func Messages(in Input) []llm.Message {
	maxChars := in.MaxChars
	if maxChars <= 0 {
		maxChars = 2500
	}
	var b strings.Builder
	b.WriteString("你是长篇网文的写作助手，只根据给定设定与本章任务写正文。\n")
	b.WriteString("禁止发明未给出的人物姓名、未给出的关系反转、以及未授权的死亡。\n")
	b.WriteString("不要把设定条目原样贴进正文。不要写未来章剧情。\n")
	b.WriteString("冻结项必须遵守，不得改名、改死、改核心设定。未校对角色不得当成已钉死事实。\n")
	b.WriteString("上一章窗口若给出，只来自确认稿；不得使用未提供的后续章节。\n")
	b.WriteString(fmt.Sprintf("本次最多约 %d 字。\n", maxChars))
	sys := b.String()

	var u strings.Builder
	u.WriteString("作品：《" + in.Work.Title + "》")
	if in.Work.Genre != "" {
		u.WriteString("　类型：" + in.Work.Genre)
	}
	u.WriteString("\n")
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
	if len(in.Threads) > 0 {
		u.WriteString("\n【未回收线索 · 写到本章须交代或推进】\n")
		for _, th := range in.Threads {
			u.WriteString(fmt.Sprintf("- %s", th.Title))
			if th.Due > 0 {
				u.WriteString(fmt.Sprintf("（建议第 %d 章到期）", th.Due))
			}
			u.WriteString("\n")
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
	if n := len(in.Threads); n > 0 {
		t.WriteString(fmt.Sprintf("未回收线索 %d 条须在本章推进。", n))
	}
	if len(b.Citations) == 0 {
		t.WriteString("引用篮为空，未注入角色快照。")
	} else {
		t.WriteString("引用快照：")
		for i, c := range b.Citations {
			if i > 0 {
				t.WriteString("、")
			}
			t.WriteString(c.Name)
			if c.Pending {
				t.WriteString("〔未校对〕")
			}
			if len(c.Frozen) > 0 {
				t.WriteString("〔冻结〕")
			}
		}
		t.WriteString("。")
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

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
