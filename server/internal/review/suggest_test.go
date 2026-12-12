package review

import "testing"

func TestSuggestContainment(t *testing.T) {
	pairs := Suggest([]Name{
		{ID: "1", Name: "沈衡", Status: "pending"},
		{ID: "2", Name: "小沈衡", Status: "pending"},
		{ID: "3", Name: "林浅", Status: "pinned"},
	}, 10)
	if len(pairs) == 0 || pairs[0].Reason != "名称包含" {
		t.Fatalf("%+v", pairs)
	}
}
