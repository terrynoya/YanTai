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
		Description: "写入或更新某章完整章纲。beats=钩子条目数组（推荐，按故事顺序）；也可传 beat 文本（按行拆条）。theme=本章主题；synopsis=完整提纲（分场/写作思路，主槽）；castIds/placeNames/forbid 可选。删已出场角色若冲突会失败。",
		Parameters: map[string]any{
			"chapterId": str, "idx": num, "beats": arrStr, "beat": str, "theme": str, "synopsis": str,
			"castIds": arrStr, "placeNames": arrStr, "forbid": str,
		},
		IntentTags: []string{"draft", "scenes"},
		Run:        func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolUpsertOutline(args)) },
	})
	r.Register(agenttool.Def{
		Name: "list_scenes", Domain: "scenes", Risk: agenttool.RiskRead,
		Description: "列出某章场景链（有序）。起草前可用来确认是否已有中间层。",
		Parameters:  map[string]any{"chapterId": str, "idx": num},
		IntentTags:  []string{"scenes", "draft", "analyze"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolListScenes(args)) },
	})
	r.Register(agenttool.Def{
		Name: "upsert_scene", Domain: "scenes", Risk: agenttool.RiskMutate,
		Description: "新建或更新单场场景。title 短名；summary 80–200 字具体事件（主控文槽）；beat/tension(1-5)/tags/castIds/placeNames/targetWords/status 可选。locked 场不可改除非先改 status。",
		Parameters: map[string]any{
			"chapterId": str, "idx": num, "sceneId": str, "id": str, "ord": num,
			"title": str, "summary": str, "beat": str, "tension": num,
			"tags": arrStr, "castIds": arrStr, "placeNames": arrStr, "targetWords": num, "status": str,
		},
		IntentTags: []string{"scenes", "draft"},
		Run:        func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolUpsertScene(args)) },
	})
	r.Register(agenttool.Def{
		Name: "reorder_scenes", Domain: "scenes", Risk: agenttool.RiskMutate,
		Description: "按 ids 数组重排某章场景顺序（主轴=正文序）。",
		Parameters:  map[string]any{"chapterId": str, "idx": num, "ids": arrStr, "sceneIds": arrStr},
		Required:    []string{"ids"},
		IntentTags:  []string{"scenes"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolReorderScenes(args)) },
	})
	r.Register(agenttool.Def{
		Name: "plan_scenes", Domain: "scenes", Risk: agenttool.RiskMutate,
		Description: "根据章纲为某章整表规划场景链（替换未锁定场）。scenes=[{title,summary,beat?,tension?,tags?,castIds?,placeNames?,targetWords?},…]，建议 3–8 场，summary 要具体。有 locked 场会失败。",
		Parameters: map[string]any{
			"chapterId": str, "idx": num,
			"scenes": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		},
		Required:   []string{"scenes"},
		IntentTags: []string{"scenes", "draft"},
		Run:        func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolPlanScenes(args)) },
	})
	r.Register(agenttool.Def{
		Name: "fork_scenes", Domain: "scenes", Risk: agenttool.RiskMutate,
		Description: "平行推演：提交 1–4 套场景链候选到建议队列，不改当前场景表。variants=[{label,note?,scenes:[{title,summary,beat?,tension?,tags?,castIds?,placeNames?,targetWords?}]}]。作者在故事板采用后才写库。多方案/备选必须用本工具，禁止 plan_scenes。",
		Parameters: map[string]any{
			"chapterId": str, "idx": num, "label": str, "note": str,
			"variants": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
			"scenes":   map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		},
		IntentTags: []string{"scenes", "draft"},
		Run:        func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolForkScenes(args)) },
	})
	r.Register(agenttool.Def{
		Name: "allocate_scene_words", Domain: "scenes", Risk: agenttool.RiskMutate,
		Description: "按章目标字数给各场分配 targetWords。mode=equal|tension（默认 tension）。可传 chapterWords 覆盖定调派生值。",
		Parameters:  map[string]any{"chapterId": str, "idx": num, "mode": str, "chapterWords": num},
		IntentTags:  []string{"scenes", "draft"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolAllocateSceneWords(args)) },
	})
	r.Register(agenttool.Def{
		Name: "enrich_scene", Domain: "scenes", Risk: agenttool.RiskMutate,
		Description: "AI 丰富单场 summary/beat/tags/tension（不写正文）。locked 场不可用。",
		Parameters:  map[string]any{"chapterId": str, "idx": num, "sceneId": str, "id": str, "instruction": str},
		Required:    []string{"sceneId"},
		IntentTags:  []string{"scenes"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolEnrichScene(args)) },
	})
	r.Register(agenttool.Def{
		Name: "bridge_scenes", Domain: "scenes", Risk: agenttool.RiskMutate,
		Description: "在两场之间插入过渡场景（搭桥填缝）。传 afterSceneId（插在其后）或 beforeSceneId（插在其前）。",
		Parameters:  map[string]any{"chapterId": str, "idx": num, "afterSceneId": str, "beforeSceneId": str, "instruction": str},
		IntentTags:  []string{"scenes"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolBridgeScenes(args)) },
	})
	r.Register(agenttool.Def{
		Name: "draft_scene_body", Domain: "body", Risk: agenttool.RiskDraft,
		Description: "只起草某一场的正文片段（待采纳；采纳时写入该场 bodyRange）。需 sceneId。",
		Parameters:  map[string]any{"chapterId": str, "idx": num, "sceneId": str, "id": str, "instruction": str, "maxChars": num},
		Required:    []string{"sceneId"},
		IntentTags:  []string{"draft", "scenes"},
		Run:         func(args map[string]any) agenttool.Result { return outcomeToResult(rc.toolDraftSceneBody(args)) },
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
