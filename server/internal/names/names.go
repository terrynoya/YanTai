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

// 对话引出：优先「X说道」；裸「X说/问」易把「应该说/直接说」当人名，靠 stop + LooksLikeName 拦
var speech = regexp.MustCompile(`([\p{Han}]{2,3}?)(?:冷哼道|说道|问道|笑道|怒道|喝道|喊道|答道|叫道|喃道|开口道|开口|说|问|道)[：:「“"]`)

var cues = []*regexp.Regexp{
	regexp.MustCompile(`从([\p{Han}]{2})嘴里`),
	// 不再用「是X的」：极易抽到「公司/咖啡」等普通名词
	regexp.MustCompile(`是([\p{Han}]{2})(?:发来|说的|问的|发来的)`),
	regexp.MustCompile(`([\p{Han}]{2})没(?:提|说|问|说话)`),
	// 去掉「的事」：太宽；保留字/消息/手/脸/声
	regexp.MustCompile(`([\p{Han}]{2})的(?:字|消息|手|脸|声)`),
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
	// 正文碎片误抽
	"会儿": true, "会儿才": true, "作上": true, "一时": true, "片刻": true, "半晌": true, "刚才": true,
	"随后": true, "随即": true, "接着": true, "最后": true, "首先": true, "其次": true, "总之": true,
	"其实": true, "大概": true, "或许": true, "似乎": true, "好像": true, "几乎": true,
	"马上": true, "赶紧": true, "连忙": true, "忽然": true, "渐渐": true, "慢慢": true, "轻轻": true,
	"上面": true, "下面": true, "里面": true, "外面": true, "旁边": true, "中间": true, "附近": true,
	// 常见名词 / 场景词（非人名）
	"公司": true, "咖啡": true, "手机": true, "电脑": true, "电梯": true, "门口": true, "窗外": true,
	"桌上": true, "杯里": true, "办公室": true, "会议室": true, "街道": true, "马路": true, "公园": true,
	"医院": true, "学校": true, "家里": true, "屋里": true, "房间": true, "客厅": true, "厨房": true,
	"探出头": true, "伸出头": true, "抬起头": true, "回过头": true, "转过头": true,
	"消息": true, "电话": true, "邮件": true, "微信": true, "短信": true, "资料": true,
	"牛奶": true, "水杯": true, "杯子": true, "桌子": true, "椅子": true, "窗户": true,
	// 副词 / 助动词（「应该说」「直接说」）
	"应该": true, "直接": true, "可能": true, "一定": true, "必须": true, "需要": true, "应当": true,
	"开始": true, "继续": true, "准备": true, "打算": true, "决定": true, "希望": true, "以为": true,
	"认为": true, "感到": true, "发现": true, "看见": true, "听见": true, "想起": true, "记得": true,
	"回来": true, "出去": true, "进来": true, "上去": true, "下来": true, "起来": true, "过来": true,
	"过去": true, "一起": true, "一直": true, "一般": true, "一样": true, "一种": true, "无法": true,
	"终于": true, "到底": true, "究竟": true, "简直": true, "根本": true, "完全": true, "非常": true,
	"特别": true, "尤其": true, "其实": true, "显然": true, "当然": true, "自然": true, "忽然": true,
	"立刻": true, "立即": true, "尽快": true, "顺便": true, "故意": true, "只好": true, "只得": true,
	"干脆": true, "索性": true, "赶紧": true, "连忙": true, "急忙": true, "忙着": true, "正要": true,
	"正想": true, "正在": true, "仍旧": true, "仍然": true, "依旧": true, "依然": true, "还是": true,
	"总是": true, "老是": true, "经常": true, "常常": true, "偶尔": true, "忽然": true, "猛然": true,
	"老实说": true, "说实话": true, "换句话说": true,
}

// 三字中间若是这些，多半是「探出头/抬起头」类动词短语
var midJunk3 = map[rune]bool{
	'出': true, '起': true, '过': true, '着': true, '了': true, '到': true, '向': true,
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
	'来': true, '去': true, '写': true, '出': true, '才': true, '上': true, '下': true, '中': true, '时': true,
	'候': true, '边': true, '面': true, '着': true, '头': true,
}

var junkBigram = []string{
	"会儿", "一下", "一时", "一点", "一些", "作上", "作下", "看了", "听了", "想了",
	"出头", "抬头", "回头", "探出", "伸出", "公司", "咖啡",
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
	for _, b := range junkBigram {
		if strings.Contains(name, b) {
			return false
		}
	}
	rs := []rune(name)
	if startJunk[rs[0]] || endJunk[rs[len(rs)-1]] {
		return false
	}
	if n == 3 && midJunk3[rs[1]] {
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
