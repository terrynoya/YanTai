package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hertz-contrib/sse"

	"noveleditor/server/internal/assemble"
	"noveleditor/server/internal/frozen"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

func agentToolSpecs() []llm.Tool {
	obj := func(props map[string]any, required []string) map[string]any {
		m := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			m["required"] = required
		}
		return m
	}
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	arrStr := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	return []llm.Tool{
		{Type: "function", Function: llm.ToolSpec{
			Name:        "list_characters",
			Description: "列出本作品角色库（姓名/身份/状态），用于避免重名或查找 id。",
			Parameters:  obj(map[string]any{}, nil),
		}},
		{Type: "function", Function: llm.ToolSpec{
			Name:        "create_character",
			Description: "在角色库新建角色。用户说「增加角色」时用此工具，可多次调用。",
			Parameters: obj(map[string]any{
				"name": str, "role": str, "bio": str,
			}, []string{"name"}),
		}},
		{Type: "function", Function: llm.ToolSpec{
			Name:        "update_character",
			Description: "更新已有角色的姓名/身份/简介（尊重钉死字段）。",
			Parameters: obj(map[string]any{
				"characterId": str, "name": str, "role": str, "bio": str,
			}, []string{"characterId"}),
		}},
		{Type: "function", Function: llm.ToolSpec{
			Name:        "list_chapters",
			Description: "列出章节号、标题与状态。",
			Parameters:  obj(map[string]any{}, nil),
		}},
		{Type: "function", Function: llm.ToolSpec{
			Name:        "create_chapter",
			Description: "新建空章节。",
			Parameters: obj(map[string]any{"title": str}, nil),
		}},
		{Type: "function", Function: llm.ToolSpec{
			Name:        "upsert_outline",
			Description: "写入或更新某章章纲（节拍、计划出场角色 id、地点、禁写）。删已出场角色若冲突会失败。",
			Parameters: obj(map[string]any{
				"chapterId": str, "idx": num, "beat": str, "castIds": arrStr, "placeNames": arrStr, "forbid": str,
			}, nil),
		}},
		{Type: "function", Function: llm.ToolSpec{
			Name:        "draft_chapter_body",
			Description: "按当前引用与指示起草正文草稿（不自动写入章节；作者需确认采纳）。",
			Parameters: obj(map[string]any{
				"chapterId": str, "instruction": str, "maxChars": num,
			}, nil),
		}},
		{Type: "function", Function: llm.ToolSpec{
			Name:        "analyze",
			Description: "只读分析：对照引用/章纲/线索找矛盾或给出建议，不写库。",
			Parameters: obj(map[string]any{"focus": str}, nil),
		}},
	}
}

type toolOutcome struct {
	OK       bool
	Summary  string
	Content  string
	Data     map[string]any
	Mutated  bool
	DraftID  string
	DraftTxt string
}

type agentRunCtx struct {
	API       *API
	Work      model.Work
	Chapter   *model.Chapter
	ThreadID  string
	LeaseID   string
	Parsed    citationParts
	FP        string
	Citations []string
	Assemble  assemble.Input
	Stream    *sse.Stream
	Ctx       context.Context
}

func (rc *agentRunCtx) execTool(name string, argsJSON string) toolOutcome {
	var args map[string]any
	_ = json.Unmarshal([]byte(argsJSON), &args)
	if args == nil {
		args = map[string]any{}
	}
	switch name {
	case "list_characters":
		return rc.toolListCharacters()
	case "create_character":
		return rc.toolCreateCharacter(strArg(args, "name"), strArg(args, "role"), strArg(args, "bio"))
	case "update_character":
		return rc.toolUpdateCharacter(strArg(args, "characterId"), args)
	case "list_chapters":
		return rc.toolListChapters()
	case "create_chapter":
		return rc.toolCreateChapter(strArg(args, "title"))
	case "upsert_outline":
		return rc.toolUpsertOutline(args)
	case "draft_chapter_body":
		return rc.toolDraftBody(args)
	case "analyze":
		return rc.toolAnalyze(strArg(args, "focus"))
	default:
		return toolOutcome{OK: false, Summary: "未知工具 " + name, Content: "unknown tool"}
	}
}

func strArg(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return strings.TrimSpace(v)
}

func intArg(m map[string]any, k string, def int) int {
	switch v := m[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	default:
		return def
	}
}

func strSliceArg(m map[string]any, k string) []string {
	raw, ok := m[k].([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, x := range raw {
		if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func (rc *agentRunCtx) toolListCharacters() toolOutcome {
	var chars []model.Character
	rc.API.DB.Where("work_id = ?", rc.Work.ID).Order("created_at asc").Find(&chars)
	type row struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Role   string `json:"role"`
		Status string `json:"status"`
	}
	var rows []row
	for _, ch := range chars {
		normalizeChar(&ch)
		if ch.Status == "ignored" {
			continue
		}
		rows = append(rows, row{ID: ch.ID, Name: ch.Name, Role: ch.Role, Status: ch.Status})
	}
	raw, _ := json.Marshal(rows)
	return toolOutcome{OK: true, Summary: fmt.Sprintf("角色 %d 人", len(rows)), Content: string(raw)}
}

func (rc *agentRunCtx) toolCreateCharacter(name, role, bio string) toolOutcome {
	name = strings.TrimSpace(name)
	if name == "" {
		return toolOutcome{OK: false, Summary: "缺少姓名", Content: "name required"}
	}
	now := time.Now()
	ch := model.Character{
		ID: id.New(), WorkID: rc.Work.ID, Name: name, Role: strings.TrimSpace(role),
		Bio: bio, FrozenJSON: "[]", Source: "agent", Status: "pinned", AliasesJSON: "[]",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := rc.API.DB.Create(&ch).Error; err != nil {
		return toolOutcome{OK: false, Summary: "创建失败", Content: err.Error()}
	}
	return toolOutcome{
		OK: true, Mutated: true, Summary: "已创建「" + name + "」",
		Content: fmt.Sprintf(`{"id":%q,"name":%q,"role":%q}`, ch.ID, ch.Name, ch.Role),
		Data:    map[string]any{"id": ch.ID, "name": ch.Name, "role": ch.Role},
	}
}

func (rc *agentRunCtx) toolUpdateCharacter(cid string, args map[string]any) toolOutcome {
	var ch model.Character
	if rc.API.DB.First(&ch, "id = ? AND work_id = ?", cid, rc.Work.ID).Error != nil {
		return toolOutcome{OK: false, Summary: "角色不存在", Content: "not found"}
	}
	lock := frozen.Parse(ch.FrozenJSON)
	if name := strArg(args, "name"); name != "" {
		if lock.Locked(frozen.Name) {
			return toolOutcome{OK: false, Summary: "姓名已钉死", Content: "frozen name"}
		}
		ch.Name = name
	}
	if role, ok := args["role"]; ok {
		if lock.Locked(frozen.Role) {
			return toolOutcome{OK: false, Summary: "身份已钉死", Content: "frozen role"}
		}
		ch.Role = strings.TrimSpace(fmt.Sprint(role))
	}
	if bio, ok := args["bio"]; ok {
		if lock.Locked(frozen.Bio) {
			return toolOutcome{OK: false, Summary: "简介已钉死", Content: "frozen bio"}
		}
		ch.Bio = fmt.Sprint(bio)
	}
	ch.UpdatedAt = time.Now()
	if err := rc.API.DB.Save(&ch).Error; err != nil {
		return toolOutcome{OK: false, Summary: "保存失败", Content: err.Error()}
	}
	return toolOutcome{OK: true, Mutated: true, Summary: "已更新「" + ch.Name + "」", Content: `{"ok":true,"id":"` + ch.ID + `"}`}
}

func (rc *agentRunCtx) toolListChapters() toolOutcome {
	var chs []model.Chapter
	rc.API.DB.Where("work_id = ?", rc.Work.ID).Order("idx asc").Find(&chs)
	type row struct {
		ID     string `json:"id"`
		Idx    int    `json:"idx"`
		Title  string `json:"title"`
		Status string `json:"status"`
	}
	rows := make([]row, 0, len(chs))
	for _, ch := range chs {
		rows = append(rows, row{ID: ch.ID, Idx: ch.Idx, Title: ch.Title, Status: ch.Status})
	}
	raw, _ := json.Marshal(rows)
	return toolOutcome{OK: true, Summary: fmt.Sprintf("章节 %d", len(rows)), Content: string(raw)}
}

func (rc *agentRunCtx) toolCreateChapter(title string) toolOutcome {
	var maxIdx int
	rc.API.DB.Model(&model.Chapter{}).Where("work_id = ?", rc.Work.ID).Select("coalesce(max(idx),0)").Scan(&maxIdx)
	now := time.Now()
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("第%d章", maxIdx+1)
	}
	ch := model.Chapter{
		ID: id.New(), WorkID: rc.Work.ID, Idx: maxIdx + 1, Title: title,
		Status: "draft", Body: "", Source: "agent", CreatedAt: now, UpdatedAt: now,
	}
	if err := rc.API.DB.Create(&ch).Error; err != nil {
		return toolOutcome{OK: false, Summary: "建章失败", Content: err.Error()}
	}
	_ = rc.API.DB.Create(&model.ChapterOutline{
		ID: id.New(), WorkID: rc.Work.ID, ChapterID: ch.ID, Idx: ch.Idx, Title: ch.Title,
		CastJSON: "[]", PlacesJSON: "[]", ThreadIDsJSON: "[]", CreatedAt: now, UpdatedAt: now,
	}).Error
	return toolOutcome{
		OK: true, Mutated: true, Summary: fmt.Sprintf("已建第%d章", ch.Idx),
		Content: fmt.Sprintf(`{"id":%q,"idx":%d,"title":%q}`, ch.ID, ch.Idx, ch.Title),
		Data:    map[string]any{"id": ch.ID, "idx": ch.Idx, "title": ch.Title},
	}
}

func (rc *agentRunCtx) toolUpsertOutline(args map[string]any) toolOutcome {
	chapterID := strArg(args, "chapterId")
	idx := intArg(args, "idx", 0)
	var row model.ChapterOutline
	if chapterID != "" {
		_ = rc.API.DB.Where("work_id = ? AND chapter_id = ?", rc.Work.ID, chapterID).First(&row).Error
	} else if idx > 0 {
		_ = rc.API.DB.Where("work_id = ? AND idx = ?", rc.Work.ID, idx).First(&row).Error
		if row.ChapterID != "" {
			chapterID = row.ChapterID
		}
	} else if rc.Chapter != nil {
		chapterID = rc.Chapter.ID
		_ = rc.API.DB.Where("work_id = ? AND chapter_id = ?", rc.Work.ID, chapterID).First(&row).Error
	}
	if chapterID == "" && row.ID == "" {
		return toolOutcome{OK: false, Summary: "未指定章节", Content: "need chapterId or idx"}
	}
	now := time.Now()
	if row.ID == "" {
		row.ID = id.New()
		row.WorkID = rc.Work.ID
		row.ChapterID = chapterID
		row.CreatedAt = now
		var ch model.Chapter
		if rc.API.DB.First(&ch, "id = ? AND work_id = ?", chapterID, rc.Work.ID).Error == nil {
			row.Idx = ch.Idx
			row.Title = ch.Title
		}
	}
	if beat, ok := args["beat"]; ok {
		row.Beat = strings.TrimSpace(fmt.Sprint(beat))
	}
	if forbid, ok := args["forbid"]; ok {
		row.Forbid = strings.TrimSpace(fmt.Sprint(forbid))
	}
	if _, ok := args["castIds"]; ok {
		newCast := strSliceArg(args, "castIds")
		oldCast := map[string]bool{}
		for _, id := range decodeStringSlice(row.CastJSON) {
			oldCast[id] = true
		}
		newSet := map[string]bool{}
		for _, id := range newCast {
			newSet[id] = true
		}
		if row.ChapterID != "" {
			body := rc.API.bodyCastForChapter(rc.Work.ID, row.ChapterID)
			bodySet := map[string]castHit{}
			for _, h := range body {
				bodySet[h.CharacterID] = h
			}
			var removed []string
			for id := range oldCast {
				if !newSet[id] {
					if h, ok := bodySet[id]; ok {
						removed = append(removed, h.Name)
					}
				}
			}
			if len(removed) > 0 {
				return toolOutcome{
					OK: false, Summary: "出场冲突：正文仍有 " + strings.Join(removed, "、"),
					Content: "OUTLINE_CAST_BODY_CONFLICT: 请让作者在章纲页确认「仍只改章纲」或改正文；Agent 默认不强制改纲。",
				}
			}
		}
		row.CastJSON = encodeStringSlice(newCast)
	}
	if _, ok := args["placeNames"]; ok {
		row.PlacesJSON = encodeStringSlice(strSliceArg(args, "placeNames"))
	}
	row.UpdatedAt = now
	if err := rc.API.DB.Save(&row).Error; err != nil {
		return toolOutcome{OK: false, Summary: "保存章纲失败", Content: err.Error()}
	}
	rc.API.syncPlanEvent(row)
	return toolOutcome{OK: true, Mutated: true, Summary: fmt.Sprintf("已更新第%d章章纲", row.Idx), Content: `{"ok":true}`}
}

func (rc *agentRunCtx) toolDraftBody(args map[string]any) toolOutcome {
	chapterID := strArg(args, "chapterId")
	var ch model.Chapter
	if chapterID != "" {
		if rc.API.DB.First(&ch, "id = ? AND work_id = ?", chapterID, rc.Work.ID).Error != nil {
			return toolOutcome{OK: false, Summary: "章节不存在", Content: "chapter not found"}
		}
	} else if rc.Chapter != nil {
		ch = *rc.Chapter
	} else {
		return toolOutcome{OK: false, Summary: "未绑定章节", Content: "no chapter"}
	}
	instr := strArg(args, "instruction")
	if instr == "" {
		instr = rc.Assemble.Instruction
	}
	maxChars := intArg(args, "maxChars", rc.Assemble.MaxChars)
	if maxChars < 400 {
		maxChars = 800
	}
	if maxChars > 8000 {
		maxChars = 8000
	}
	in := rc.Assemble
	in.Chapter = &ch
	in.Instruction = instr
	in.MaxChars = maxChars
	in.CheckOnly = false
	msgs := assemble.Messages(in)
	_ = writeSSE(rc.Stream, "step", map[string]any{"kind": "draft", "text": "正在起草正文草稿…"})
	leaseID := rc.LeaseID
	n := 0
	text, err := rc.API.LLM.Stream(rc.Ctx, msgs, func(delta string) error {
		n++
		if n%12 == 0 {
			if !rc.API.leaseValid(rc.Work.ID, leaseID) {
				return errLeaseStolen
			}
			if rc.API.bindChanged(&ch, rc.Parsed, rc.FP) {
				return errBindChanged
			}
		}
		return writeSSE(rc.Stream, "delta", map[string]any{"text": delta})
	})
	if err != nil {
		return toolOutcome{OK: false, Summary: "起草中止", Content: err.Error()}
	}
	draft := model.GenerationDraft{
		ID: id.New(), ThreadID: rc.ThreadID, WorkID: rc.Work.ID, ChapterID: ch.ID,
		Content: text, Status: "preview", CreatedAt: time.Now(),
	}
	if err := rc.API.DB.Create(&draft).Error; err != nil {
		return toolOutcome{OK: false, Summary: "保存草稿失败", Content: err.Error()}
	}
	_ = writeSSE(rc.Stream, "draft", map[string]any{
		"draftId": draft.ID, "content": draft.Content, "chapterId": draft.ChapterID,
	})
	return toolOutcome{
		OK: true, Summary: "正文草稿已生成，待作者写入/覆盖", Content: truncateRunes(text, 400),
		DraftID: draft.ID, DraftTxt: text,
		Data: map[string]any{"draftId": draft.ID, "chapterId": ch.ID},
	}
}

func (rc *agentRunCtx) toolAnalyze(focus string) toolOutcome {
	in := rc.Assemble
	in.CheckOnly = true
	if focus != "" {
		in.Instruction = focus
	}
	msgs := assemble.Messages(in)
	_ = writeSSE(rc.Stream, "step", map[string]any{"kind": "analyze", "text": "正在只读分析…"})
	text, err := rc.API.LLM.Stream(rc.Ctx, msgs, func(delta string) error {
		return writeSSE(rc.Stream, "delta", map[string]any{"text": delta})
	})
	if err != nil {
		return toolOutcome{OK: false, Summary: "分析失败", Content: err.Error()}
	}
	return toolOutcome{OK: true, Summary: "分析完成（未写库）", Content: text}
}

func truncateRunes(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "…"
}

func agentSystemPrompt(intent string) string {
	base := `你是 NovelEditor 的执行助手。作者通过「引用芯片 + 自然语言指示」让你操作编辑器。
最高优先级：【作者指示】说什么就做什么。引用材料只是上下文，不是任务本身。
规则：
1. 用 tools 完成任务；不要只口头说「已添加」却不调用。
2. 指示是增加/添加/新建角色 → 只用 create_character（可多次），禁止 draft_chapter_body。
3. 指示才是写/扩写/续写/改写正文 → 才用 draft_chapter_body。
4. 只读分析用 analyze。
5. 不要编造未在引用或工具结果中出现的设定。
6. 完成后用简短中文汇报。`
	switch intent {
	case "create_character":
		return base + "\n本轮任务判定：维护角色库。禁止调用 draft_chapter_body / analyze。"
	case "draft":
		return base + "\n本轮任务判定：起草正文。完成后用 draft_chapter_body。"
	case "analyze":
		return base + "\n本轮任务判定：只读分析。禁止 draft_chapter_body 与写库工具（create/update 除外若指示明确要求）。"
	default:
		return base
	}
}

func filterToolsForIntent(all []llm.Tool, intent string) []llm.Tool {
	allow := map[string]bool{}
	switch intent {
	case "create_character":
		allow = map[string]bool{"list_characters": true, "create_character": true, "update_character": true}
	case "draft":
		allow = map[string]bool{
			"list_characters": true, "list_chapters": true, "draft_chapter_body": true,
			"upsert_outline": true, "analyze": true,
		}
	case "analyze":
		allow = map[string]bool{"list_characters": true, "list_chapters": true, "analyze": true}
	default:
		return all
	}
	var out []llm.Tool
	for _, t := range all {
		if allow[t.Function.Name] {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return all
	}
	return out
}

func detectInstructionIntent(instr string) string {
	s := strings.TrimSpace(instr)
	if s == "" {
		return "general"
	}
	if llmLooksCreateChars(s) {
		return "create_character"
	}
	if strings.Contains(s, "检查") || strings.Contains(s, "矛盾") || strings.Contains(s, "分析") {
		return "analyze"
	}
	if llmLooksDraft(s) {
		return "draft"
	}
	return "general"
}

func llmLooksCreateChars(s string) bool {
	hasChar := strings.Contains(s, "角色") || strings.Contains(s, "人物") || strings.Contains(s, "角色库")
	hasAdd := strings.Contains(s, "增加") || strings.Contains(s, "添加") || strings.Contains(s, "新建") ||
		strings.Contains(s, "创建") || strings.Contains(s, "加一个") || strings.Contains(s, "加1个") ||
		strings.Contains(s, "加一名") || strings.Contains(s, "加一位")
	return hasChar && hasAdd
}

func llmLooksDraft(s string) bool {
	keys := []string{"扩写", "续写", "改写", "写一章", "写本章", "起草", "生成正文", "写正文", "写一段", "补写"}
	for _, k := range keys {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func fallbackCreateCharacterCalls(instr string) []llm.ToolCall {
	n := 1
	re := regexp.MustCompile(`([0-9一二两三四五六七八九十]+)\s*个\s*角色`)
	if m := re.FindStringSubmatch(instr); len(m) == 2 {
		n = parseSimpleCount(m[1])
	}
	var calls []llm.ToolCall
	for i := 0; i < n && i < 4; i++ {
		name := fmt.Sprintf("新角色%d", i+1)
		args, _ := json.Marshal(map[string]string{"name": name, "role": "", "bio": ""})
		calls = append(calls, llm.ToolCall{
			ID:   fmt.Sprintf("fallback_create_%d", i+1),
			Type: "function",
			Function: llm.ToolCallFn{Name: "create_character", Arguments: string(args)},
		})
	}
	return calls
}

func parseSimpleCount(s string) int {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		if n > 4 {
			return 4
		}
		return n
	}
	m := map[string]int{"一": 1, "二": 2, "两": 2, "三": 3, "四": 4}
	if n, ok := m[s]; ok {
		return n
	}
	return 1
}
