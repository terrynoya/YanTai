package names

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

type Hit struct {
	Name  string
	Count int
}

var speech = regexp.MustCompile(`([\p{Han}]{2,3}?)(?:冷哼道|说道|问道|笑道|怒道|喝道|喊道|答道|叫道|喃道|开口|问|说|道)[：:「“"]`)

var cues = []*regexp.Regexp{
	regexp.MustCompile(`从([\p{Han}]{2})嘴里`),
	regexp.MustCompile(`是([\p{Han}]{2})(?:发来|的|说|问)`),
	regexp.MustCompile(`([\p{Han}]{2})没(?:提|说|问|说话)`),
	regexp.MustCompile(`([\p{Han}]{2})的(?:字|消息|手|脸|声|事)`),
	regexp.MustCompile(`([\p{Han}]{2})(?:发来|做事|皱了|回了|掏出|捏着|低头)`),
}

var stop = map[string]bool{
	"自己": true, "什么": true, "这个": true, "那个": true, "一个": true, "我们": true, "他们": true, "她们": true,
	"你们": true, "可以": true, "已经": true, "因为": true, "所以": true, "但是": true, "然后": true, "还是": true,
	"不是": true, "只是": true, "就是": true, "如果": true, "虽然": true, "而且": true, "或者": true, "没有": true,
	"现在": true, "知道": true, "觉得": true, "突然": true, "于是": true, "这里": true, "那里": true, "时候": true,
	"东西": true, "地方": true, "声音": true, "目光": true, "心中": true, "身上": true, "手里": true, "面前": true,
	"背后": true, "左右": true, "一下": true, "一点": true, "一些": true, "这样": true, "那样": true, "如何": true,
	"怎么": true, "为何": true, "难道": true, "原来": true, "果然": true, "居然": true, "竟然": true, "只见": true,
	"但见": true, "却是": true, "便是": true, "乃是": true, "正是": true, "这是": true, "那是": true, "可是": true,
	"不过": true, "不能": true, "不会": true, "不要": true, "不必": true, "不敢": true, "不想": true, "不知": true,
	"今日": true, "明日": true, "昨夜": true, "此时": true, "此刻": true, "众人": true, "两人": true, "三人": true,
	"少年": true, "少女": true, "男子": true, "女子": true, "老人": true, "师父": true, "弟子": true, "陛下": true,
	"大人": true, "小姐": true, "公子": true, "将军": true, "先生": true, "夫人": true, "有人": true, "有一": true,
	"一人": true, "有个": true, "有人在": true, "见面": true, "明天": true, "上午": true, "下午": true, "文件": true,
	"单子": true, "那边": true, "这边": true, "隔着": true, "开门": true, "反而": true, "随手": true, "反正": true,
}

var junkRune = map[rune]bool{
	'不': true, '了': true, '的': true, '着': true, '过': true, '她': true, '他': true, '它': true, '们': true,
	'这': true, '那': true, '看': true, '跟': true, '把': true, '被': true, '就': true, '都': true, '也': true,
	'还': true, '又': true, '很': true, '吗': true, '呢': true, '吧': true, '啊': true, '呀': true,
}

var startJunk = map[rune]bool{
	'有': true, '一': true, '这': true, '那': true, '几': true, '每': true, '某': true, '何': true, '让': true,
	'是': true, '从': true, '把': true, '被': true, '向': true, '对': true,
}

var endJunk = map[rune]bool{
	'再': true, '在': true, '里': true, '没': true, '说': true, '问': true, '道': true, '的': true, '了': true,
	'来': true, '去': true, '写': true, '出': true,
}

func Extract(text string, existing []string, limit int) []Hit {
	return ExtractMin(text, existing, limit, 2)
}

func ExtractMin(text string, existing []string, limit, minCount int) []Hit {
	if limit <= 0 {
		limit = 40
	}
	if minCount < 1 {
		minCount = 1
	}
	counts := map[string]int{}
	addMatches(counts, speech, text)
	for _, re := range cues {
		addMatches(counts, re, text)
	}
	exist := map[string]bool{}
	for _, n := range existing {
		exist[n] = true
	}
	var hits []Hit
	for name, n := range counts {
		if exist[name] {
			continue
		}
		if n < minCount {
			continue
		}
		hits = append(hits, Hit{Name: name, Count: n})
	}
	hits = dropContained(hits)
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Count == hits[j].Count {
			return hits[i].Name < hits[j].Name
		}
		return hits[i].Count > hits[j].Count
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func dropContained(hits []Hit) []Hit {
	have := map[string]bool{}
	for _, h := range hits {
		have[h.Name] = true
	}
	var out []Hit
	for _, h := range hits {
		skip := false
		for other := range have {
			if other != h.Name && strings.Contains(h.Name, other) {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, h)
		}
	}
	return out
}

func addMatches(counts map[string]int, re *regexp.Regexp, text string) {
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		if len(m) < 2 {
			continue
		}
		name := m[1]
		if !LooksLikeName(name) {
			continue
		}
		counts[name]++
	}
}

func CountName(text, name string) int {
	if name == "" {
		return 0
	}
	return strings.Count(text, name)
}

func CountAny(text string, labels []string) int {
	n := 0
	seen := map[string]bool{}
	for _, name := range labels {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		n += CountName(text, name)
	}
	return n
}

func FirstRuneOffset(text string, labels []string) int {
	best := -1
	for _, name := range labels {
		if name == "" {
			continue
		}
		i := strings.Index(text, name)
		if i < 0 {
			continue
		}
		off := utf8.RuneCountInString(text[:i])
		if best < 0 || off < best {
			best = off
		}
	}
	return best
}

func Labels(primary, aliasesJSON string) []string {
	out := []string{}
	if strings.TrimSpace(primary) != "" {
		out = append(out, primary)
	}
	raw := strings.TrimSpace(aliasesJSON)
	if raw == "" || raw == "[]" {
		return out
	}
	var extra []string
	if err := json.Unmarshal([]byte(raw), &extra); err != nil {
		return out
	}
	for _, a := range extra {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		dup := false
		for _, x := range out {
			if x == a {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, a)
		}
	}
	return out
}

func LooksLikeName(name string) bool {
	n := utf8.RuneCountInString(name)
	if n < 2 || n > 3 {
		return false
	}
	if stop[name] {
		return false
	}
	rs := []rune(name)
	if startJunk[rs[0]] || endJunk[rs[len(rs)-1]] {
		return false
	}
	for _, r := range rs {
		if junkRune[r] {
			return false
		}
	}
	return true
}

func ok(name string) bool {
	return LooksLikeName(name)
}
