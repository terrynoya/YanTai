package handler

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"noveleditor/server/internal/config"
	"noveleditor/server/internal/id"
	"noveleditor/server/internal/llm"
	"noveleditor/server/internal/model"
)

var requestedWordsRE = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(万)?\s*字`)

func (rc *agentRunCtx) draftLimits() config.Draft {
	if rc == nil || rc.API == nil {
		return config.Draft{}.WithDefaults(0)
	}
	return rc.API.Cfg.LLM.DraftLimits()
}

// requestedDraftWords 读取作者指示中的目标字数，例如「扩写到10000字」「写到1万字」。
func requestedDraftWords(instruction string) int {
	return requestedDraftWordsMin(instruction, config.Draft{}.WithDefaults(0).MinChars)
}

func requestedDraftWordsMin(instruction string, minChars int) int {
	if minChars <= 0 {
		minChars = 400
	}
	matches := requestedWordsRE.FindAllStringSubmatch(instruction, -1)
	locs := requestedWordsRE.FindAllStringIndex(instruction, -1)
	best := 0
	for i, m := range matches {
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil || n <= 0 {
			continue
		}
		if m[2] == "万" {
			n *= 10000
		}
		if int(n) < minChars {
			continue
		}
		prefix := ""
		if i < len(locs) {
			prefix = instruction[:locs[i][0]]
		}
		trimmed := strings.TrimSpace(prefix)
		if strings.HasSuffix(trimmed, "全书") || strings.HasSuffix(trimmed, "总字数") || strings.HasSuffix(trimmed, "总") {
			continue
		}
		if int(n) > best {
			best = int(n)
		}
	}
	return best
}

func draftTargetChars(instruction string, toolMax int, work model.Work) int {
	return draftTargetCharsWith(instruction, toolMax, work, config.Draft{}.WithDefaults(0))
}

func draftTargetCharsWith(instruction string, toolMax int, work model.Work, d config.Draft) int {
	d = d.WithDefaults(0)
	if n := requestedDraftWordsMin(instruction, d.MinChars); n > 0 {
		return n
	}
	if n := WordsPerChapter(work); n >= d.MinChars {
		return n
	}
	if toolMax >= d.MinChars {
		return toolMax
	}
	return defaultDraftMaxChars(work, d)
}

func draftAsksForExcerpt(instruction string) bool {
	for _, word := range []string{"片段", "一小段", "开头一段", "只写开头", "摘要"} {
		if strings.Contains(instruction, word) {
			return true
		}
	}
	return false
}

func draftStartsOver(instruction string) bool {
	for _, word := range []string{"重写", "覆盖", "从头写", "不要续写"} {
		if strings.Contains(instruction, word) {
			return true
		}
	}
	return false
}

func draftBatchHint(target int, d config.Draft) string {
	d = d.WithDefaults(0)
	if target <= 0 {
		return ""
	}
	if target <= d.BatchChars {
		return fmt.Sprintf("本章目标约 %d 字，未超过单次上限 %d 字，可一次起草。", target, d.BatchChars)
	}
	n := (target + d.BatchChars - 1) / d.BatchChars
	return fmt.Sprintf("本章目标约 %d 字，超过单次上限 %d 字（约 %d 批）。必须分批：优先按场景链 draft_scene_body，或多次 draft_chapter_body 从已有草稿末尾续写。根据已写字数、剩余字数和各场配额决定下一批写哪一段，每批不要超过上限。", target, d.BatchChars, n)
}

func draftBatchRule(d config.Draft) string {
	d = d.WithDefaults(0)
	return fmt.Sprintf("\n单次正文生成上限约 %d 字（配置 llm.draft.batch_chars）。目标超过上限时必须分批，根据工具返回的已写字数、剩余字数和场景配额决定下一批；不要在一次工具调用中要求写完超限篇幅。", d.BatchChars)
}

// scaleSceneWords 按现有配额比例把未锁定场调整到章目标。
func scaleSceneWords(rows []model.SceneUnit, target int) []int {
	sum := 0
	free := 0
	locked := 0
	for _, s := range rows {
		if s.Status == "locked" && s.TargetWords > 0 {
			locked += s.TargetWords
			continue
		}
		free++
		if s.TargetWords > 0 {
			sum += s.TargetWords
		}
	}
	if free == 0 || sum <= 0 {
		return allocateSceneWords(rows, target, "tension")
	}
	out := make([]int, len(rows))
	remain := target - locked
	if remain < 0 {
		remain = 0
	}
	last := -1
	assigned := 0
	for i, s := range rows {
		if s.Status == "locked" && s.TargetWords > 0 {
			out[i] = s.TargetWords
			continue
		}
		last = i
		out[i] = remain * s.TargetWords / sum
		assigned += out[i]
	}
	if last >= 0 {
		out[last] += remain - assigned
		if out[last] < 0 {
			out[last] = 0
		}
	}
	return out
}

func sceneQuotaSum(rows []model.SceneUnit) int {
	sum := 0
	for _, s := range rows {
		sum += s.TargetWords
	}
	return sum
}

// alignSceneQuota 让各场目标字数合计对齐本章目标。已锁定且已有字数的场保留原值。
func (rc *agentRunCtx) alignSceneQuota(rows []model.SceneUnit, target int) []model.SceneUnit {
	if len(rows) == 0 || target <= 0 {
		return rows
	}
	sum := sceneQuotaSum(rows)
	missing := false
	for _, s := range rows {
		if s.TargetWords <= 0 {
			missing = true
			break
		}
	}
	if !missing && sum == target {
		return rows
	}
	// 合计与目标相差不到 5% 时视为已对齐，避免反复改写配额。
	if !missing && sum > 0 {
		diff := sum - target
		if diff < 0 {
			diff = -diff
		}
		if diff*20 <= target {
			return rows
		}
	}
	words := scaleSceneWords(rows, target)
	if missing {
		words = allocateSceneWords(rows, target, "tension")
	}
	now := time.Now()
	for i := range rows {
		if rows[i].TargetWords == words[i] {
			continue
		}
		rows[i].TargetWords = words[i]
		_ = rc.API.DB.Model(&model.SceneUnit{}).Where("id = ?", rows[i].ID).
			Updates(map[string]any{"target_words": words[i], "updated_at": now}).Error
	}
	return rows
}

func preferLongerDraft(old, neu string) string {
	if countDraftChars(neu) >= countDraftChars(old) {
		return neu
	}
	if old != "" && (strings.HasPrefix(old, neu) || strings.HasPrefix(old, strings.TrimSpace(neu))) {
		return old
	}
	return neu
}

func (rc *agentRunCtx) persistChapterDraft(ch model.Chapter, existing *model.GenerationDraft, sceneID, text string) (model.GenerationDraft, error) {
	if strings.TrimSpace(text) == "" {
		return model.GenerationDraft{}, fmt.Errorf("empty draft")
	}
	if existing != nil {
		existing.Content = preferLongerDraft(existing.Content, text)
		if sceneID != "" {
			existing.SceneID = sceneID
		}
		if err := rc.API.DB.Save(existing).Error; err != nil {
			return *existing, err
		}
		return *existing, nil
	}
	draft := model.GenerationDraft{
		ID: id.New(), ThreadID: rc.ThreadID, WorkID: rc.Work.ID, ChapterID: ch.ID,
		SceneID: sceneID, Content: text, Status: "preview", CreatedAt: time.Now(),
	}
	if err := rc.API.DB.Create(&draft).Error; err != nil {
		return draft, err
	}
	return draft, nil
}

func countDraftChars(text string) int {
	n := 0
	for _, ch := range text {
		if !unicode.IsSpace(ch) {
			n++
		}
	}
	return n
}

func lastRunes(s string, n int) string {
	rs := []rune(s)
	if n <= 0 || len(rs) <= n {
		return s
	}
	return "……\n" + string(rs[len(rs)-n:])
}

func (rc *agentRunCtx) latestChapterPreview(chapterID string) *model.GenerationDraft {
	if rc == nil || rc.API == nil || chapterID == "" {
		return nil
	}
	var d model.GenerationDraft
	err := rc.API.DB.Where("thread_id = ? AND chapter_id = ? AND status = ?", rc.ThreadID, chapterID, "preview").
		Where("scene_id = '' OR scene_id IS NULL").
		Order("created_at DESC").First(&d).Error
	if err != nil {
		return nil
	}
	return &d
}

const draftContinuePasses = 2

// continueDraft 在一次输出短于本批目标时续写；本批目标由调用方按 batch_chars 截断。
func (rc *agentRunCtx) continueDraft(base []llm.Message, text string, target int, onDelta func(string) error) (string, error) {
	if target <= 0 || rc.API.LLM == nil || !rc.API.LLM.Enabled() || draftAsksForExcerpt(rc.Assemble.Instruction) {
		return text, nil
	}
	d := rc.draftLimits()
	for pass := 0; pass < draftContinuePasses && countDraftChars(text) < target; pass++ {
		before := countDraftChars(text)
		remain := target - before
		if remain > d.BatchChars {
			remain = d.BatchChars
		}
		msgs := append([]llm.Message{}, base...)
		msgs = append(msgs,
			llm.Message{Role: "assistant", Content: lastRunes(text, d.BatchChars)},
			llm.Message{Role: "user", Content: "正文还没有写到本批篇幅。请从上文末尾接着写，不要重复已写内容，不要写总结或说明。本批还需要约 " + strconv.Itoa(remain) + " 字。只输出正文。"},
		)
		separator := ""
		if !strings.HasSuffix(text, "\n") {
			separator = "\n\n"
			if err := onDelta(separator); err != nil {
				return text, err
			}
		}
		more, err := rc.API.LLM.StreamLimit(rc.Ctx, msgs, draftOutputTokens(remain, d), onDelta)
		if err != nil {
			return text, err
		}
		more = strings.TrimSpace(more)
		if more == "" {
			break
		}
		text += separator + more
		if countDraftChars(text) <= before+20 {
			break
		}
	}
	return text, nil
}

func draftOutputTokens(chars int, d config.Draft) int {
	d = d.WithDefaults(0)
	n := chars*2 + 512
	if n < 4096 {
		n = 4096
	}
	if d.MaxTokens > 0 && n > d.MaxTokens {
		n = d.MaxTokens
	}
	return n
}

func draftPassChars(have, target int, d config.Draft) int {
	d = d.WithDefaults(0)
	remain := target - have
	if remain <= 0 {
		return 0
	}
	if remain > d.BatchChars {
		return d.BatchChars
	}
	return remain
}
