package handler

import (
	"regexp"
	"strings"

	"noveleditor/server/internal/agenttool"
	"noveleditor/server/internal/model"
	"noveleditor/server/internal/textdiff"
)

var denyEdit = regexp.MustCompile(`不要|别改|禁止修改|暂不|不修改|先不改|别动|不保存|不写入|不更新|不创建|不添加|无需修改`)
var workspaceEdit = regexp.MustCompile(`改|调整|编辑|新增|新建|添加|增加|加一|创建|补|完善|更新|规划|生成|拆|安排|维护|设置|设为|记录|提取|整理|同步|保存|写入|移动|移到|推迟|提前|延后|延期|归档|撤销|埋下|埋设|重新打开|重开|标记|绑定|分配|丰富|过渡|搭桥|填缝|推演|扩写|重写|续写|起草|修正|移至|插入|锁定|解锁|改为|设成|定调[：:]|加个|加到|移入|推后|调到|梳理|提炼|抽取|标出|补齐`)
var singleScene = regexp.MustCompile(`(写|起草|生成|重写)(第.{1,5}场|这一场|一场)(正文)?($|[，。；、 ])|draft_scene_body`)
var explicitProse = regexp.MustCompile(`(写|生成|起草|修改|润色|重写|创作)(第.{1,6}[章节场]|本章|一段|这一场)?正文|draft_(scene|chapter)_body|起草第.{1,5}场`)

func withoutBodyExclusions(s string) string {
	return strings.NewReplacer("不要修改正文", "", "不要改正文", "", "不改正文", "", "不修改正文", "", "不要写入正文", "", "不要写正文", "", "不动正文", "", "不写正文", "", "别改正文", "").Replace(s)
}

func routeWorkspace(s string, focused bool) string {
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	// Excluding edits to prose does not exclude requested edits to metadata.
	noBody := has("不写正文", "不改正文", "不动正文", "不要", "禁止", "别写", "别改", "无需", "不修改正文", "不续写", "不生成")
	editText := withoutBodyExclusions(s)
	edit := workspaceEdit.MatchString(editText)
	query := has("只读", "只看", "只查", "仅查", "仅分析", "只分析", "先分析", "先别改", "不做修改", "只给", "建议", "如何", "怎么", "有没有", "能否", "能不能", "可不可以", "请问", "为何", "为什么", "演示", "有什么", "是否", "请解释", "讲解", "告诉我", "哪些", "什么", "吗", "？", "?") ||
		(!edit && has("过期", "逾期", "未回收", "已回收")) ||
		(has("看下", "看看", "查询", "列出", "查看", "检查", "分析", "对比", "搜索", "查找", "检索") && !has("然后", "并修改", "并更新", "并补全", "再修改", "再更新")) ||
		denyEdit.MatchString(editText)
	if !query && !noBody && singleScene.MatchString(s) {
		return "scene_draft"
	}
	if !query && !noBody && explicitProse.MatchString(s) && !has("正文中", "正文的", "正文里", "正文提取", "正文整理") {
		return "draft"
	}
	if !query && has("fork_scenes", "平行推演", "备选场景", "多套场景", "多方案", "平行场景") {
		return "scene_options"
	}
	if !query && has("plan_scenes", "规划场景链", "拆成场景", "重排场景", "拆场景") {
		return "scenes"
	}
	if has("时间线", "时间轴", "故事时间", "剧情事件", "事件", "伏笔", "埋点", "叙事顺序", "计划卡", "剧情线", "线索板", "回收线索", "埋线", "线索", "独立计划", "剧情计划", "章内顺序") || focused && !has("关系", "章纲", "角色库", "定调", "场景", "正文") {
		if query || !edit && !has("回收", "提及", "兑现", "埋个", "挪到", "延迟", "顺延") {
			return "timeline_read"
		}
		return "timeline"
	}
	if target := relationIntent(s, false); target != "" {
		if query {
			return "relations_read"
		}
		return target
	}
	if query {
		return "analyze"
	}
	if has("快照", "历史版本", "恢复版本", "台账", "审核", "审阅", "画布", "合并", "删除", "导入", "导出", "清空", "待审", "地点库", "出场统计") {
		return "analyze"
	}
	if !noBody && llmLooksDraft(s) && !has("这条", "选中", "这项", "这两人", "该条", "这一项", "计划", "关系") && !has("章纲", "定调", "角色", "人物", "简介", "场景", "节拍", "故事板", "设定", "大纲", "文风", "地点", "建议", "版本", "快照", "状态", "台账") {
		return "draft"
	}
	if has("拆成", "拆为") && has("场") {
		return "scenes"
	}
	if !edit && !llmLooksCreateChars(s) && !llmLooksScenes(s) && !has("定为", "用第一人称", "用第三人称") {
		return "general"
	}
	if has("章纲", "纲章", "大纲") && has("增加角色", "添加角色", "新建角色", "创建角色", "新增角色") {
		return "compound"
	}
	if llmLooksScenes(s) || has("分配场", "平行推演", "故事板", "场景", "分场") {
		return "scenes"
	}
	if has("章纲", "纲章", "节拍", "大纲", "提纲") {
		return "outline"
	}
	if llmLooksCreateChars(s) || has("角色", "人物", "简介", "人设") {
		return "create_character"
	}
	if llmLooksSetup(s) || has("定调", "文风") {
		return "setup"
	}
	if has("章") && has("新增", "创建", "新建", "添加", "增加") {
		return "chapter"
	}
	return "general"
}

func (rc *agentRunCtx) registerWorkspaceTools(r *agenttool.Registry) {
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	read := func(name, desc string, params map[string]any, run agenttool.RunFunc) {
		r.Register(agenttool.Def{Name: name, Domain: "workspace", Risk: agenttool.RiskRead, Description: desc, Parameters: params, Run: run})
	}
	read("get_overview", "作品总览、字数、进度、首秀、待回收和逾期统计", nil, func(_ map[string]any) agenttool.Result {
		return agenttool.Okf("作品总览", agenttool.MustJSON(rc.API.workOverview(rc.Work)))
	})
	read("get_review", "角色审核，待审、未出场、疑似重复", nil, func(_ map[string]any) agenttool.Result {
		return agenttool.Okf("角色审核", agenttool.MustJSON(rc.API.workReview(rc.Work)))
	})
	read("search_work", "按 q 搜索本书角色、地点、事件和原文片段", map[string]any{"q": str}, func(args map[string]any) agenttool.Result {
		q := strArg(args, "q")
		if q == "" {
			return agenttool.Errf("请输入搜索词", "")
		}
		return agenttool.Okf("搜索作品", agenttool.MustJSON(rc.API.searchWork(rc.Work, q)))
	})
	read("chapter_rail", "查询章内时间线、原文位置和节点来源", map[string]any{"chapterId": str, "idx": num}, func(args map[string]any) agenttool.Result {
		_, ch, msg := rc.resolveChapterID(args)
		if msg != "" {
			return agenttool.Errf(msg, msg)
		}
		return agenttool.Okf("章内时间线", agenttool.MustJSON(rc.API.chapterRail(*ch)))
	})
	read("diff_version", "历史版本与已保存章节的增删段落，每页 20 条", map[string]any{"chapterId": str, "idx": num, "versionId": str, "offset": num}, func(args map[string]any) agenttool.Result {
		_, ch, msg := rc.resolveChapterID(args)
		if msg != "" {
			return agenttool.Errf(msg, msg)
		}
		var v model.ChapterVersion
		if rc.API.DB.Where("work_id=? AND chapter_id=? AND id=?", rc.Work.ID, ch.ID, strArg(args, "versionId")).First(&v).Error != nil {
			return agenttool.Errf("版本不存在", "")
		}
		var changes []textdiff.Span
		for _, span := range textdiff.Paragraphs(v.Body, ch.Body) {
			if span.Kind != "equal" {
				changes = append(changes, span)
			}
		}
		first := min(len(changes), max(0, intArg(args, "offset", 0)))
		return agenttool.Okf("对比历史版本", agenttool.MustJSON(map[string]any{"total": len(changes), "changes": changes[first:min(first+20, len(changes))]}))
	})
	read("read_chapter", "分页核对已保存正文，chapterId 或 idx 指定章节，start 从零计字符。", map[string]any{"chapterId": str, "idx": num, "start": num}, func(args map[string]any) agenttool.Result {
		key, _, msg := rc.resolveChapterID(args)
		if msg != "" {
			return agenttool.Errf(msg, msg)
		}
		args["chapterId"] = key
		return r.Exec("read_relation_chapter", agenttool.MustJSON(args))
	})
	for _, item := range []struct {
		name, desc, order string
		rows              func() any
	}{
		{"list_outlines", "按章查看章纲、节拍和计划角色", "idx", func() any { return &[]model.ChapterOutline{} }},
		{"list_appearances", "按章查询角色出场次数", "chapter_id", func() any { return &[]model.Appearance{} }},
		{"list_canvas", "画布页面与节点布局", "sort", func() any { return &[]model.Page{} }},
		{"list_locations", "地点资料", "id", func() any { return &[]model.Location{} }},
		{"list_ledger", "角色和关系的状态记录", "from_chapter desc", func() any { return &[]model.StateLedger{} }},
		{"list_proposals", "待审建议队列", "created_at desc", func() any { return &[]model.PendingProposal{} }},
		{"list_versions", "章节历史版本目录，不含正文", "created_at desc", func() any { return &[]model.ChapterVersion{} }},
		{"list_snapshots", "作品快照目录", "created_at desc", func() any { return &[]model.WorkSnapshot{} }},
	} {
		read(item.name, item.desc+"，每页 30 条，offset 从 0 起", map[string]any{"offset": num, "chapterId": str}, func(args map[string]any) agenttool.Result {
			db := rc.API.DB.Where("work_id=?", rc.Work.ID)
			if key := strArg(args, "chapterId"); key != "" && item.name != "list_snapshots" && item.name != "list_locations" && item.name != "list_canvas" {
				db = db.Where("chapter_id=?", key)
			}
			switch item.name {
			case "list_versions":
				db = db.Omit("Body")
			case "list_ledger":
				db = db.Where("status <> ?", "ignored")
			case "list_proposals":
				db = db.Where("status=?", "pending")
			}
			rows := item.rows()
			if err := db.Order(item.order).Order("id").Offset(max(0, intArg(args, "offset", 0))).Limit(30).Find(rows).Error; err != nil {
				return agenttool.Errf("读取失败", err.Error())
			}
			return agenttool.Okf(item.desc, agenttool.MustJSON(rows))
		})
	}
	read("list_timeline", "查询事件、计划、故事时间、证据状态和伏笔，可按章或事件过滤，每页 40 项。", map[string]any{"chapterId": str, "eventId": str, "characterId": str, "offset": num}, rc.listTimeline)
	rc.registerTimelinePreview(r)
}
