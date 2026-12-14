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

	"noveleditor/server/internal/agenttool"
	"noveleditor/server/internal/assemble"
	"noveleditor/server/internal/frozen"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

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
	Tools     *agenttool.Registry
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
	if theme, ok := args["theme"]; ok {
		row.Theme = strings.TrimSpace(fmt.Sprint(theme))
	}
	if syn, ok := args["synopsis"]; ok {
		row.Synopsis = strings.TrimSpace(fmt.Sprint(syn))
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
	view := map[string]any{
		"ok": true, "idx": row.Idx, "beat": row.Beat, "theme": row.Theme,
		"synopsisLen": len([]rune(row.Synopsis)), "forbid": row.Forbid,
	}
	return toolOutcome{
		OK: true, Mutated: true,
		Summary: fmt.Sprintf("已更新第%d章章纲（提纲 %d 字）", row.Idx, len([]rune(row.Synopsis))),
		Content: agenttool.MustJSON(view), Data: view,
	}
}

func (rc *agentRunCtx) toolGetWorkSetup() toolOutcome {
	var w model.Work
	if rc.API.DB.First(&w, "id = ?", rc.Work.ID).Error != nil {
		return toolOutcome{OK: false, Summary: "作品不存在", Content: "not found"}
	}
	rc.Work = w
	view := workSetupView(w)
	return toolOutcome{OK: true, Summary: "已读取定调", Content: agenttool.MustJSON(view), Data: view}
}

func (rc *agentRunCtx) toolUpsertWorkSetup(args map[string]any) toolOutcome {
	var w model.Work
	if rc.API.DB.First(&w, "id = ?", rc.Work.ID).Error != nil {
		return toolOutcome{OK: false, Summary: "作品不存在", Content: "not found"}
	}
	patch := workSetupPatch{}
	if _, ok := args["title"]; ok {
		s := strArg(args, "title")
		patch.Title = &s
	}
	if _, ok := args["genre"]; ok {
		s := strArg(args, "genre")
		patch.Genre = &s
	}
	if _, ok := args["audience"]; ok {
		s := strArg(args, "audience")
		patch.Audience = &s
	}
	if _, ok := args["language"]; ok {
		s := strArg(args, "language")
		patch.Language = &s
	}
	if _, ok := args["pov"]; ok {
		s := strArg(args, "pov")
		patch.POV = &s
	}
	if _, ok := args["styleGuide"]; ok {
		s := strArg(args, "styleGuide")
		patch.StyleGuide = &s
	}
	if _, ok := args["themeOneLiner"]; ok {
		s := strArg(args, "themeOneLiner")
		patch.ThemeOneLiner = &s
	}
	if _, ok := args["chapterCount"]; ok {
		n := intArg(args, "chapterCount", 0)
		patch.ChapterCount = &n
	}
	if _, ok := args["targetWords"]; ok {
		n := intArg(args, "targetWords", 0)
		patch.TargetWords = &n
	}
	if _, ok := args["wordsPerChapterOverride"]; ok {
		n := intArg(args, "wordsPerChapterOverride", 0)
		patch.WordsPerChapterOverride = &n
	}
	if v, ok := args["wordsPerChapterLocked"]; ok {
		b, _ := v.(bool)
		patch.WordsPerChapterLocked = &b
	}
	if err := applyWorkSetup(&w, patch); err != nil {
		return toolOutcome{OK: false, Summary: err.Error(), Content: err.Error()}
	}
	if err := rc.API.DB.Save(&w).Error; err != nil {
		return toolOutcome{OK: false, Summary: "保存定调失败", Content: err.Error()}
	}
	rc.Work = w
	rc.Assemble.Work = w
	rc.Assemble.MaxChars = DefaultDraftMaxChars(w)
	view := workSetupView(w)
	wpc := WordsPerChapter(w)
	sum := "已更新定调"
	if w.Genre != "" {
		sum += " · " + w.Genre
	}
	if wpc > 0 {
		sum += fmt.Sprintf(" · 约每章 %d 字", wpc)
	}
	return toolOutcome{OK: true, Mutated: true, Summary: sum, Content: agenttool.MustJSON(view), Data: view}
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
3. 指示是定调/类型/章数/总字数/文风/人称 → 用 get_work_setup / upsert_work_setup，禁止 draft_chapter_body。
4. 指示是补全/改章纲 → 必须调用 upsert_outline：beat（一句话钩子）、theme（主题）、synopsis（完整提纲：分场流程与写作思路，主槽）、castIds/placeNames/forbid；禁止只把提纲写在回复里而不落库。
5. 指示才是写/扩写/续写/改写正文 → 才用 draft_chapter_body。
6. 只读分析用 analyze。
7. 不要编造未在引用或工具结果中出现的设定。
8. 完成后用简短中文汇报。`
	switch intent {
	case "create_character":
		return base + "\n本轮任务判定：维护角色库。禁止调用 draft_chapter_body / analyze。"
	case "setup":
		return base + "\n本轮任务判定：作品定调。先 get_work_setup（若需），再 upsert_work_setup；禁止 draft_chapter_body。"
	case "draft":
		return base + "\n本轮任务判定：起草正文。完成后用 draft_chapter_body。"
	case "analyze":
		return base + "\n本轮任务判定：只读分析。禁止 draft_chapter_body 与写库工具（create/update 除外若指示明确要求）。"
	default:
		return base
	}
}

func detectInstructionIntent(instr string) string {
	s := strings.TrimSpace(instr)
	if s == "" {
		return "general"
	}
	// 「补全章纲 + 按纲加角色」等复合任务必须走通用目录，不能收成只建角色。
	if llmLooksCompoundTask(s) {
		return "general"
	}
	if llmLooksCreateChars(s) {
		return "create_character"
	}
	if llmLooksSetup(s) {
		return "setup"
	}
	if strings.Contains(s, "检查") || strings.Contains(s, "矛盾") || strings.Contains(s, "分析") {
		return "analyze"
	}
	if llmLooksDraft(s) {
		return "draft"
	}
	return "general"
}

func llmLooksCompoundTask(s string) bool {
	hasOutline := strings.Contains(s, "章纲") || strings.Contains(s, "纲章") || strings.Contains(s, "节拍") || strings.Contains(s, "计划出场")
	hasSetup := strings.Contains(s, "定调")
	hasCast := strings.Contains(s, "角色") || strings.Contains(s, "人物") || strings.Contains(s, "角色库")
	parts := 0
	if hasOutline {
		parts++
	}
	if hasSetup && (strings.Contains(s, "补全") || strings.Contains(s, "根据") || hasOutline) {
		parts++
	}
	if hasCast && (strings.Contains(s, "增加") || strings.Contains(s, "添加") || strings.Contains(s, "新建") || strings.Contains(s, "规划")) {
		parts++
	}
	if hasOutline && (hasCast || hasSetup) {
		return true
	}
	return parts >= 2
}

func llmLooksSetup(s string) bool {
	keys := []string{
		"定调", "作品设定", "目标字数", "每章字数", "叙事风格", "文风",
		"计划章数", "总字数", "wordsPerChapter", "styleGuide",
	}
	for _, k := range keys {
		if strings.Contains(s, k) {
			return true
		}
	}
	if strings.Contains(s, "人称") && (strings.Contains(s, "改") || strings.Contains(s, "设") || strings.Contains(s, "用")) {
		return true
	}
	if (strings.Contains(s, "类型") || strings.Contains(s, "题材")) &&
		(strings.Contains(s, "改") || strings.Contains(s, "设成") || strings.Contains(s, "改成") || strings.Contains(s, "定为")) {
		return true
	}
	return false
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
