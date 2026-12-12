package places

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var rooms = regexp.MustCompile(`储藏室|客厅|书房|厨房|卧室|阳台|走廊|办公室|卫生间|地下室|天台|玄关|车库|病房|教室|咖啡店|便利店`)

var at = regexp.MustCompile(`在([\p{Han}]{1,4}(?:室|厅|房|店|馆|园|楼|街|巷|院|屋|台|廊|场|站|吧|厨|卫|库))(?:里|中|上|门口)`)

var suffix = regexp.MustCompile(`[室厅房店馆园楼街巷院屋台廊场站吧厨卫库]$`)

var stop = map[string]bool{
	"这里": true, "那里": true, "心里": true, "其中": true, "身上": true, "手中": true, "眼前": true, "面前": true,
	"中间": true, "里面": true, "外面": true, "旁边": true, "路上": true, "天上": true, "地上": true, "水中": true,
	"眼中": true, "口中": true, "此时": true, "这时": true, "那时": true, "暗中": true,
}

func Extract(text string) []string {
	counts := map[string]int{}
	for _, m := range rooms.FindAllString(text, -1) {
		counts[m]++
	}
	for _, m := range at.FindAllStringSubmatch(text, -1) {
		name := m[1]
		if !ok(name) {
			continue
		}
		counts[name]++
	}
	type hit struct {
		name  string
		count int
	}
	var hits []hit
	for n, c := range counts {
		if c < 1 || !ok(n) {
			continue
		}
		hits = append(hits, hit{n, c})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].count == hits[j].count {
			return hits[i].name < hits[j].name
		}
		return hits[i].count > hits[j].count
	})
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.name)
	}
	return out
}

func Keep(name string) bool {
	return ok(name)
}

func ok(name string) bool {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n < 2 || n > 6 || stop[name] {
		return false
	}
	if rooms.FindString(name) == name {
		return true
	}
	return suffix.MatchString(name)
}
