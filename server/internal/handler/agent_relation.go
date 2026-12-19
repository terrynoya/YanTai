package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"noveleditor/server/internal/agenttool"
	"noveleditor/server/internal/model"
)

type relationView struct {
	RelationID  string `json:"relationId"`
	CharacterID string `json:"characterId"`
	ChapterID   string `json:"chapterId"`
}

// A reference to a relationship in a prose request is context, not an edit.
func relationIntent(s string, focused bool) string {
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(s, word) {
				return true
			}
		}
		return false
	}
	subject := has("关系", "反目", "决裂", "和解", "好友变", "变为好友", "改为好友", "改成好友", "结为", "成为好友", "敌对", "盟友", "恋人")
	if !subject && (!focused || !has("这两人", "他们", "她们", "他俩", "这条", "阶段", "改为", "改成", "更改为", "转折", "这对", "两人", "当前选中", "这段", "补上", "改一下", "修改一下")) {
		return ""
	}
	explicit := has("关系演变", "关系阶段", "关系变化", "角色关系", "人物关系", "关系线", "关系库", "关系图", "关系网", "关系设定", "修改关系", "调整关系", "更新关系", "添加关系", "建立关系", "补充关系", "记录关系")
	prose := has("续写", "扩写", "写一章", "写一段", "写本章", "写正文", "改写正文", "修改正文", "生成正文", "起草正文", "写进正文", "写入正文", "改正文", "写一场", "重写正文")
	if has("改写第", "重写第", "修改第") && has("章正文") {
		prose = true
	}
	if prose && !has("续写关系演变", "扩写关系演变", "扩写角色关系", "续写角色关系", "不要写", "不要改", "不改正文", "别改", "不写正文", "禁止", "不要生成", "不动正文", "不修改", "只改关系", "仅修改关系", "不要续写", "无需") {
		return ""
	}
	if !explicit && !has("关系") && has("章纲", "场景链", "故事板", "创建角色", "新建角色", "添加角色", "角色简介", "角色名字", "角色姓名", "角色身份", "定调") {
		return ""
	}
	if has("不要改关系", "别改关系", "不改关系", "不改人物关系", "不改角色关系", "别修改关系", "无需修改", "不要保存", "先别改", "仅查看") {
		return "relations_read"
	}
	if has("只查看", "不修改关系", "只看", "只读", "不要修改", "不要更新", "不要写入", "仅分析", "只分析", "不要改动", "不做修改", "先分析") && !has("不要修改正文", "不要改动正文", "不要写入正文") {
		return "relations_read"
	}
	edit := has("改", "调整", "变成", "变为", "设为", "设置", "更新", "补充", "补全", "完善", "写入", "录入", "新建", "建立", "新增", "添加", "增加", "创建", "记录", "维护", "修正", "填充", "补齐", "加到", "添加到", "登记", "写成", "设成", "调成", "生成", "保存", "绑定", "整理", "同步", "填入", "补上", "加上", "加一")
	if has("查看", "看下", "看看", "分析", "检查", "建议", "如何", "怎么", "是否", "为什么", "有哪些", "查询", "梳理一下") && !has("并更新", "并修改", "并记录", "并写入", "并添加", "并保存", "帮我改") {
		return "relations_read"
	}
	if edit || (explicit && has("补", "加", "写", "做", "填", "让", "先是", "变成", "变为", "转为")) {
		return "relations"
	}
	if subject || focused {
		return "relations_read"
	}
	return ""
}

func (rc *agentRunCtx) registerRelationTools(r *agenttool.Registry) {
	str := map[string]any{"type": "string"}
	r.Register(agenttool.Def{
		Name: "list_relations", Domain: "relations", Risk: agenttool.RiskRead,
		Description: "查询本作品人物关系及各章阶段。kind 是全书初始值，stages 按章节递增，value 是转折后的关系，id 用于修正。",
		Run: func(_ map[string]any) agenttool.Result {
			var links []model.Relation
			if rc.API.DB.Where("work_id = ?", rc.Work.ID).Order("created_at").Find(&links).Error != nil || attachStages(rc.API.DB, rc.Work.ID, links) != nil {
				return agenttool.Errf("读取关系失败", "")
			}
			chars := rc.toolListCharacters()
			data := map[string]any{"relations": links, "selection": rc.RelationView, "citedRelations": rc.Parsed.Rels, "citedCharacters": rc.Parsed.Chars, "characters": json.RawMessage(chars.Content)}
			if rc.Chapter != nil {
				data["writingChapterId"] = rc.Chapter.ID
			}
			return agenttool.Okf(fmt.Sprintf("查到 %d 条关系", len(links)), agenttool.MustJSON(data))
		},
	})
	r.Register(agenttool.Def{
		Name: "read_relation_chapter", Domain: "relations", Risk: agenttool.RiskRead,
		Description: "只读指定章的已保存原文以核对关系变化，每次最多 6000 字，start 为从零开始的字符偏移。",
		Parameters:  map[string]any{"chapterId": str, "start": map[string]any{"type": "integer"}}, Required: []string{"chapterId"},
		Run: func(args map[string]any) agenttool.Result {
			var ch model.Chapter
			if rc.API.DB.Where("work_id=? AND id=?", rc.Work.ID, strArg(args, "chapterId")).First(&ch).Error != nil {
				return agenttool.Errf("章节不存在", "")
			}
			body := []rune(ch.Body)
			start := intArg(args, "start", 0)
			if start < 0 || start > len(body) {
				return agenttool.Errf("原文起点超出范围", "")
			}
			end := start + min(6000, len(body)-start)
			return agenttool.Okf(fmt.Sprintf("核对第%d章原文", ch.Idx), agenttool.MustJSON(map[string]any{"text": string(body[start:end]), "end": end, "length": len(body)}))
		},
	})
	r.Register(agenttool.Def{
		Name: "save_relation", Domain: "relations", Risk: agenttool.RiskMutate,
		Description: "保存关系及演变。已有关系用 relationId 和 chapterId，同章修正再传 replaceId。新关系用 fromId、toId 和起始 chapterId，全书初始关系用 initial=true 代替 chapterId。kind 是新状态，note 是原因。",
		Parameters:  map[string]any{"relationId": str, "fromId": str, "toId": str, "chapterId": str, "replaceId": str, "kind": str, "note": str, "initial": map[string]any{"type": "boolean"}},
		Required:    []string{"kind"}, Run: rc.saveAgentRelation,
	})
}

func (rc *agentRunCtx) saveAgentRelation(args map[string]any) agenttool.Result {
	if rc.Intent != "relations" {
		return agenttool.Errf("当前任务未授权修改关系", "")
	}
	rid := strArg(args, "relationId")
	in := relationInput{FromID: strArg(args, "fromId"), ToID: strArg(args, "toId"), ChapterID: strArg(args, "chapterId"), Kind: strArg(args, "kind"), Note: strArg(args, "note"), ReplaceID: strArg(args, "replaceId")}
	initial, _ := args["initial"].(bool)
	if (in.ChapterID == "") != initial || (initial && rid != "") {
		return agenttool.Errf("请指定生效章节，只有新建全书初始关系可传 initial=true", "")
	}
	if rid == "" {
		var n int64
		if err := rc.API.DB.Model(&model.Relation{}).Where("work_id=? AND from_id=? AND to_id=?", rc.Work.ID, in.FromID, in.ToID).Count(&n).Error; err != nil {
			return agenttool.Errf("查询关系失败", "")
		}
		if n > 0 {
			return agenttool.Errf("该方向已有关系，请用 list_relations 查出 relationId 后添加变化，不要重复建边", "")
		}
	}
	out, err := rc.API.writeRelation(rc.Work.ID, rid, in)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return agenttool.Errf("请核对本作品中的关系和章节 ID", "")
		}
		if errors.Is(err, errStageConflict) || errors.Is(err, errEndpoints) || errors.Is(err, errRelationInput) {
			return agenttool.Errf(err.Error(), "")
		}
		return agenttool.Errf("保存关系失败", "")
	}
	label := "初始关系"
	for _, stage := range out.Stages {
		if stage.ChapterID == in.ChapterID {
			label = fmt.Sprintf("第%d章关系", stage.FromChapter)
		}
	}
	return agenttool.Result{OK: true, Mutated: true, Summary: label + "已保存 · " + in.Kind, Content: agenttool.MustJSON(out), Data: map[string]any{"relation": out}}
}
