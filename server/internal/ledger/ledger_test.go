package ledger

import "testing"

func TestCoAppearsPairs(t *testing.T) {
	got := CoAppears([]Appearance{
		{CharacterID: "b", Count: 2},
		{CharacterID: "a", Count: 1},
		{CharacterID: "a", Count: 3},
		{CharacterID: "c", Count: 0},
	})
	if len(got) != 1 || got[0].LeftID != "a" || got[0].RightID != "b" {
		t.Fatalf("%v", got)
	}
}
