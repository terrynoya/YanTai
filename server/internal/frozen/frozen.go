package frozen

import (
	"encoding/json"
	"strings"
)

const (
	Name = "name"
	Role = "role"
	Bio  = "bio"
)

type Set struct {
	Fields map[string]bool
	Facts  []string
}

func Parse(raw string) Set {
	s := Set{Fields: map[string]bool{}}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return s
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return s
	}
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it == "" {
			continue
		}
		switch it {
		case Name, Role, Bio:
			s.Fields[it] = true
		default:
			s.Facts = append(s.Facts, it)
		}
	}
	return s
}

func Encode(fields map[string]bool, facts []string) string {
	var items []string
	for _, k := range []string{Name, Role, Bio} {
		if fields[k] {
			items = append(items, k)
		}
	}
	for _, f := range facts {
		f = strings.TrimSpace(f)
		if f == "" || f == Name || f == Role || f == Bio {
			continue
		}
		items = append(items, f)
	}
	if len(items) == 0 {
		return "[]"
	}
	raw, _ := json.Marshal(items)
	return string(raw)
}

func (s Set) Locked(field string) bool {
	return s.Fields[field]
}

func (s Set) All() []string {
	var out []string
	for _, k := range []string{Name, Role, Bio} {
		if s.Fields[k] {
			out = append(out, k)
		}
	}
	out = append(out, s.Facts...)
	return out
}
