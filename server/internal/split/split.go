package split

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

type Part struct {
	Title     string
	Body      string
	Heuristic bool
}

var heading = regexp.MustCompile(`(?m)^[\t 　]*((?:第[零〇一二三四五六七八九十百千万两0-9]{1,12}[章节回卷部])[^\n]{0,48}|(?:楔子|序章|序言|前言|引子|尾声)|番外[^\n]{0,24}|Chapter\s+\d+[^\n]{0,40})[\t 　]*$`)

const (
	packMin = 2200
	packMax = 4200
)

func Split(raw string) []Part {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	idxs := heading.FindAllStringIndex(text, -1)
	if len(idxs) == 0 {
		return heuristic(text)
	}
	var parts []Part
	if idxs[0][0] > 0 {
		pre := strings.TrimSpace(text[:idxs[0][0]])
		if utf8.RuneCountInString(pre) > 40 {
			parts = append(parts, Part{Title: "序章", Body: pre})
		}
	}
	for i, loc := range idxs {
		title := strings.TrimSpace(text[loc[0]:loc[1]])
		start := loc[1]
		end := len(text)
		if i+1 < len(idxs) {
			end = idxs[i+1][0]
		}
		body := strings.TrimSpace(text[start:end])
		if title == "" {
			title = "未命名章"
		}
		if body == "" && len(parts) > 0 {
			continue
		}
		parts = append(parts, Part{Title: title, Body: body})
	}
	if len(parts) == 1 && utf8.RuneCountInString(parts[0].Body) > packMax*3 {
		return heuristic(text)
	}
	return parts
}

func heuristic(text string) []Part {
	paras := regexp.MustCompile(`\n\s*\n`).Split(text, -1)
	var packed []string
	var buf strings.Builder
	flush := func() {
		s := strings.TrimSpace(buf.String())
		if s != "" {
			packed = append(packed, s)
		}
		buf.Reset()
	}
	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		cur := utf8.RuneCountInString(buf.String())
		add := utf8.RuneCountInString(p)
		if cur > 0 && cur+add > packMax {
			flush()
		}
		if buf.Len() > 0 {
			buf.WriteString("\n\n")
		}
		buf.WriteString(p)
		if utf8.RuneCountInString(buf.String()) >= packMin {
			flush()
		}
	}
	flush()
	if len(packed) == 0 {
		return nil
	}
	out := make([]Part, 0, len(packed))
	for i, body := range packed {
		out = append(out, Part{Title: "第" + itoa(i+1) + "章（自动）", Body: body, Heuristic: true})
	}
	return out
}

func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
