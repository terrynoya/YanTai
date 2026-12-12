package textdiff

import "strings"

type Span struct {
	Kind string `json:"kind"` // equal | add | del
	Text string `json:"text"`
}

func Paragraphs(a, b string) []Span {
	left := splitPara(a)
	right := splitPara(b)
	lcs := lcsMatrix(left, right)
	var out []Span
	i, j := len(left), len(right)
	var rev []Span
	for i > 0 && j > 0 {
		if left[i-1] == right[j-1] {
			rev = append(rev, Span{Kind: "equal", Text: left[i-1]})
			i--
			j--
			continue
		}
		if lcs[i][j-1] >= lcs[i-1][j] {
			rev = append(rev, Span{Kind: "add", Text: right[j-1]})
			j--
			continue
		}
		rev = append(rev, Span{Kind: "del", Text: left[i-1]})
		i--
	}
	for i > 0 {
		rev = append(rev, Span{Kind: "del", Text: left[i-1]})
		i--
	}
	for j > 0 {
		rev = append(rev, Span{Kind: "add", Text: right[j-1]})
		j--
	}
	for k := len(rev) - 1; k >= 0; k-- {
		out = append(out, rev[k])
	}
	return out
}

func splitPara(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	parts := strings.Split(s, "\n")
	if len(parts) == 1 && parts[0] == "" {
		return nil
	}
	return parts
}

func lcsMatrix(a, b []string) [][]int {
	m, n := len(a), len(b)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := 1; i <= m; i++ {
		for j := 1; j <= n; j++ {
			if a[i-1] == b[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else if dp[i-1][j] >= dp[i][j-1] {
				dp[i][j] = dp[i-1][j]
			} else {
				dp[i][j] = dp[i][j-1]
			}
		}
	}
	return dp
}
