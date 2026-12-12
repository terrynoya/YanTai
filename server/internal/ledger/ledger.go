package ledger

import (
	"encoding/json"
	"sort"
)

type Appearance struct {
	CharacterID string
	Count       int
}

type CoAppear struct {
	LeftID  string
	RightID string
}

func CoAppears(apps []Appearance) []CoAppear {
	ids := make([]string, 0, len(apps))
	seen := map[string]bool{}
	for _, a := range apps {
		if a.CharacterID == "" || a.Count <= 0 || seen[a.CharacterID] {
			continue
		}
		seen[a.CharacterID] = true
		ids = append(ids, a.CharacterID)
	}
	sort.Strings(ids)
	var out []CoAppear
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			out = append(out, CoAppear{LeftID: ids[i], RightID: ids[j]})
		}
	}
	return out
}

type Payload struct {
	LeftID  string `json:"leftId"`
	RightID string `json:"rightId"`
	Kind    string `json:"kind"`
	Chapter int    `json:"chapter"`
	Title   string `json:"title,omitempty"`
	Due     int    `json:"due,omitempty"`
	Place   string `json:"place,omitempty"`
}

func EncodeCoAppear(left, right string, chapter int) string {
	raw, _ := json.Marshal(Payload{LeftID: left, RightID: right, Kind: "共同出场", Chapter: chapter})
	return string(raw)
}

func EncodeThread(title string, planted, due int) string {
	raw, _ := json.Marshal(Payload{Kind: "线索", Title: title, Chapter: planted, Due: due})
	return string(raw)
}

func DecodePayload(raw string) Payload {
	var p Payload
	_ = json.Unmarshal([]byte(raw), &p)
	return p
}
