package review

import (
	"unicode/utf8"
)

type Pair struct {
	LeftID  string `json:"leftId"`
	RightID string `json:"rightId"`
	Left    string `json:"left"`
	Right   string `json:"right"`
	Reason  string `json:"reason"`
	Score   int    `json:"score"`
}

type Name struct {
	ID     string
	Name   string
	Status string
}

func Suggest(names []Name, limit int) []Pair {
	if limit <= 0 {
		limit = 20
	}
	var out []Pair
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			a, b := names[i], names[j]
			if a.Status == "ignored" || b.Status == "ignored" {
				continue
			}
			if a.Status != "pending" && b.Status != "pending" {
				continue
			}
			reason, score := scoreNames(a.Name, b.Name)
			if score <= 0 {
				continue
			}
			out = append(out, Pair{
				LeftID: a.ID, RightID: b.ID, Left: a.Name, Right: b.Name,
				Reason: reason, Score: score,
			})
		}
	}
	// simple insert sort by score
	for i := 1; i < len(out); i++ {
		j := i
		for j > 0 && out[j].Score > out[j-1].Score {
			out[j], out[j-1] = out[j-1], out[j]
			j--
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func scoreNames(a, b string) (string, int) {
	if a == b {
		return "同名", 100
	}
	if containsRunes(a, b) {
		return "名称包含", 80
	}
	if containsRunes(b, a) {
		return "名称包含", 80
	}
	share := sharedRunes(a, b)
	if share >= 2 {
		return "共用汉字", 50 + share
	}
	if utf8.RuneCountInString(a) == utf8.RuneCountInString(b) && levenshtein(a, b) == 1 {
		return "一字之差", 60
	}
	return "", 0
}

func containsRunes(a, b string) bool {
	return utf8.RuneCountInString(b) >= 2 && len(a) > len(b) && containsStr(a, b)
}

func containsStr(a, b string) bool {
	return len(b) > 0 && (a == b || len(a) >= len(b) && indexOf(a, b) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func sharedRunes(a, b string) int {
	seen := map[rune]int{}
	for _, r := range a {
		seen[r]++
	}
	n := 0
	for _, r := range b {
		if seen[r] > 0 {
			n++
			seen[r]--
		}
	}
	return n
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	m, n := len(ar), len(br)
	dp := make([]int, n+1)
	for j := 0; j <= n; j++ {
		dp[j] = j
	}
	for i := 1; i <= m; i++ {
		prev := dp[0]
		dp[0] = i
		for j := 1; j <= n; j++ {
			cur := dp[j]
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			ins, del, sub := dp[j]+1, dp[j-1]+1, prev+cost
			if del < ins {
				ins = del
			}
			if sub < ins {
				ins = sub
			}
			dp[j] = ins
			prev = cur
		}
	}
	return dp[n]
}
