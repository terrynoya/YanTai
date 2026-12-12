package places

import "testing"

func TestExtractRooms(t *testing.T) {
	text := "箱子推进储藏室。客厅里只剩下沙发。书房壁柜里没有文件。心里一紧。"
	got := Extract(text)
	has := map[string]bool{}
	for _, n := range got {
		has[n] = true
	}
	for _, want := range []string{"储藏室", "客厅", "书房"} {
		if !has[want] {
			t.Fatalf("missing %s in %v", want, got)
		}
	}
	if has["心里"] {
		t.Fatal("心里 leaked")
	}
}

func TestExtractSkipsFurniture(t *testing.T) {
	text := "手机在口袋里震了一下。她坐在沙发上，把杯子放在矮桌上。站在那片光里。"
	for _, n := range Extract(text) {
		if n == "口袋" || n == "沙发" || n == "矮桌" || n == "那片光" {
			t.Fatalf("junk place %s in %v", n, Extract(text))
		}
	}
}
