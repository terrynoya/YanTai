package handler

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"noveleditor/server/internal/model"
	"strings"
)

type storyPosition struct {
	Clock string `json:"clock"`
	Start *int64 `json:"start"`
	End   *int64 `json:"end"`
	Rank  int    `json:"rank"`
}

func isPlan(e model.Event) bool { return e.Source == "plan" || e.Source == "planned" }

func digest(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func timelineDigest(events []model.Event, chapters []model.Chapter, links []model.EventCharacter) string {
	// Include legacy edits outside the timeline, including the chapter body used for evidence.
	return digest([]any{events, chapters, links})
}

func evidenceState(e *model.StoryEvidence, body string) string {
	if e == nil {
		return ""
	}
	if e.Hash != digest(body) {
		return "stale"
	}
	return "bound"
}

// Resolve time dependencies separately from narrative order. Unanchored before/after
// constraints only order the pending group; they never invent a date.
func resolveTimes(events []model.Event) (map[string]storyPosition, error) {
	byID := map[string]model.Event{}
	for _, e := range events {
		byID[e.ID] = e
	}
	out := map[string]storyPosition{}
	active := map[string]bool{}
	var visit func(string) (storyPosition, error)
	visit = func(key string) (storyPosition, error) {
		if p, ok := out[key]; ok {
			return p, nil
		}
		var p storyPosition
		e, ok := byID[key]
		if !ok {
			return p, fmt.Errorf("基准事件不存在或属于其他作品")
		}
		if active[key] {
			return p, fmt.Errorf("时间依赖成环，请检查「%s」的基准", e.Title)
		}
		active[key] = true
		t := e.Story.Time
		const limit = 1000000000000
		switch t.Mode {
		case "", "unknown", "fuzzy":
		case "day", "date", "custom", "range":
			if t.Start == nil || t.End == nil || *t.Start < -limit || *t.End > limit || *t.Start >= *t.End || strings.TrimSpace(t.Clock) == "" {
				return p, fmt.Errorf("请填写有效的时钟和时间区间，结束须晚于开始")
			}
			p.Clock, p.Start, p.End = t.Clock, t.Start, t.End
		case "relative", "same", "before", "after":
			b, err := visit(t.Anchor)
			if err != nil {
				return p, err
			}
			if t.Delta < -limit || t.Delta > limit {
				return p, fmt.Errorf("时间偏移超出范围")
			}
			if t.Mode == "before" {
				p.Rank = b.Rank - 1
			} else if t.Mode == "after" {
				p.Rank = b.Rank + 1
			} else {
				p.Rank = b.Rank
				if b.Start != nil {
					delta := t.Delta
					if t.Mode == "same" {
						delta = 0
					}
					start, end := *b.Start+delta, *b.End+delta
					if start < -limit || end > limit {
						return p, fmt.Errorf("相对时间超出范围")
					}
					p.Clock, p.Start, p.End = b.Clock, &start, &end
				}
			}
		default:
			return p, fmt.Errorf("未知时间类型")
		}
		delete(active, key)
		out[key] = p
		return p, nil
	}
	for _, e := range events {
		if _, err := visit(e.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}
