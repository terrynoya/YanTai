package handler

import (
	"noveleditor/server/internal/agenttool"
)

func outcomeToResult(o toolOutcome) agenttool.Result {
	return agenttool.Result{
		OK: o.OK, Summary: o.Summary, Content: o.Content, Data: o.Data,
		Mutated: o.Mutated, DraftID: o.DraftID, DraftTxt: o.DraftTxt,
	}
}

func resultToOutcome(r agenttool.Result) toolOutcome {
	return toolOutcome{
		OK: r.OK, Summary: r.Summary, Content: r.Content, Data: r.Data,
		Mutated: r.Mutated, DraftID: r.DraftID, DraftTxt: r.DraftTxt,
	}
}

// buildRegistry 将编辑器能力登记到总线；新功能在此 Register 即可被 Agent 调用。
func (rc *agentRunCtx) buildRegistry() *agenttool.Registry {
	r := agenttool.New()
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	arrStr := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	boolT := map[string]any{"type": "boolean"}

	r.Register(agenttool.Def{
		Name: "list_characters", Domain: "cast", Risk: agenttool.RiskRead,
		Description: "列出本作品角色库（姓名/身份/状态），用于避免重名或查找 id。",
		IntentTags:  []string{"create_character", "draft", "analyze"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolListCharacters()) },
	})
	r.Register(agenttool.Def{
		Name: "create_character", Domain: "cast", Risk: agenttool.RiskMutate,
		Description: "在角色库新建角色。用户说「增加角色」时用此工具，可多次调用。",
		Parameters:  map[string]any{"name": str, "role": str, "bio": str},
		Required:    []string{"name"},
		IntentTags:  []string{"create_character"},
		Run: func(args map[string]any) agenttool.Result {
			return outcomeToResult(rc.toolCreateCharacter(strArg(args, "name"), strArg(args, "role"), strArg(args, "bio")))
		},
	})
	r.Register(agenttool.Def{
		Name: "update_character", Domain: "cast", Risk: agenttool.RiskMutate,
		Description: "更新已有角色的姓名/身份/简介（尊重钉死字段）。",
		Parameters:  map[string]any{"characterId": str, "name": str, "role": str, "bio": str},
		Required:    []string{"characterId"},
		IntentTags:  []string{"create_character"},
		Run: func(args map[string]any) agenttool.Result {
			return outcomeToResult(rc.toolUpdateCharacter(strArg(args, "characterId"), args))
		},
	})
	r.Register(agenttool.Def{
		Name: "list_chapters", Domain: "chapter", Risk: agenttool.RiskRead,
		Description: "列出章节号、标题与状态。",
		IntentTags:  []string{"draft", "analyze", "setup"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolListChapters()) },
	})
	r.Register(agenttool.Def{
		Name: "create_chapter", Domain: "chapter", Risk: agenttool.RiskMutate,
		Description: "新建空章节。",
		Parameters:  map[string]any{"title": str},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolCreateChapter(strArg(args, "title"))) },
	})
	r.Register(agenttool.Def{
		Name: "upsert_outline", Domain: "outline", Risk: agenttool.RiskMutate,
		Description: "写入或更新某章完整章纲。beat=一句话钩子；theme=本章主题；synopsis=完整提纲（分场流程、写作思路，必填主槽，勿只写在回复里）；castIds/placeNames/forbid 可选。删已出场角色若冲突会失败。",
		Parameters: map[string]any{
			"chapterId": str, "idx": num, "beat": str, "theme": str, "synopsis": str,
			"castIds": arrStr, "placeNames": arrStr, "forbid": str,
		},
		IntentTags: []string{"draft"},
		Run:        func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolUpsertOutline(args)) },
	})
	r.Register(agenttool.Def{
		Name: "get_work_setup", Domain: "setup", Risk: agenttool.RiskRead,
		Description: "读取作品定调：类型、章数、总字数、派生每章字数、人称、文风等。改定调前可先调用。",
		IntentTags:  []string{"setup", "analyze"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolGetWorkSetup()) },
	})
	r.Register(agenttool.Def{
		Name: "upsert_work_setup", Domain: "setup", Risk: agenttool.RiskMutate,
		Description: "部分更新作品定调（类型/章数/总字数/人称/文风/锁定每章字数等）。只传要改的字段。",
		Parameters: map[string]any{
			"title": str, "genre": str, "audience": str, "language": str, "pov": str,
			"chapterCount": num, "targetWords": num, "wordsPerChapterOverride": num,
			"wordsPerChapterLocked": boolT, "styleGuide": str, "themeOneLiner": str,
		},
		IntentTags: []string{"setup"},
		Run:        func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolUpsertWorkSetup(args)) },
	})
	r.Register(agenttool.Def{
		Name: "draft_chapter_body", Domain: "body", Risk: agenttool.RiskDraft,
		Description: "按当前引用与指示起草正文草稿（不自动写入章节；作者需确认采纳）。",
		Parameters:  map[string]any{"chapterId": str, "instruction": str, "maxChars": num},
		IntentTags:  []string{"draft"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolDraftBody(args)) },
	})
	r.Register(agenttool.Def{
		Name: "analyze", Domain: "body", Risk: agenttool.RiskRead,
		Description: "只读分析：对照引用/章纲/线索找矛盾或给出建议，不写库。",
		Parameters:  map[string]any{"focus": str},
		IntentTags:  []string{"analyze", "draft"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolAnalyze(strArg(args, "focus"))) },
	})
	return r
}

func (rc *agentRunCtx) execTool(name string, argsJSON string) toolOutcome {
	if rc.Tools == nil {
		rc.Tools = rc.buildRegistry()
	}
	return resultToOutcome(rc.Tools.Exec(name, argsJSON))
}
