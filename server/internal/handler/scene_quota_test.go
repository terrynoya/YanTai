package handler

import (
	"testing"

	"noveleditor/server/internal/model"
)

func TestAllocateSceneWordsEqual(t *testing.T) {
	rows := []model.SceneUnit{{Ord: 0}, {Ord: 1}, {Ord: 2}, {Ord: 3}, {Ord: 4}}
	got := allocateSceneWords(rows, 10000, "equal")
	sum := 0
	for _, n := range got {
		sum += n
		if n < 200 {
			t.Fatalf("too small: %v", got)
		}
	}
	// equal may exceed slightly due to min 200 floor when remain tiny; for 10k should be exact-ish
	if sum < 10000 {
		t.Fatalf("sum %d < 10000: %v", sum, got)
	}
}

func TestAllocateSceneWordsTension(t *testing.T) {
	rows := []model.SceneUnit{
		{Tension: 2}, {Tension: 3}, {Tension: 5}, {Tension: 4}, {Tension: 3},
	}
	got := allocateSceneWords(rows, 10000, "tension")
	if got[2] <= got[0] {
		t.Fatalf("high tension should get more words: %v", got)
	}
}

func TestScenesFingerprintStable(t *testing.T) {
	rows := []model.SceneUnit{
		{ID: "a", Ord: 0, Title: "开场", Summary: "码头"},
		{ID: "b", Ord: 1, Title: "摊牌", Summary: "文件袋"},
	}
	a := scenesFingerprint(rows)
	b := scenesFingerprint(rows)
	if a == "" || a != b {
		t.Fatalf("unstable fp %q %q", a, b)
	}
	rows[0].Summary = "改了"
	if scenesFingerprint(rows) == a {
		t.Fatal("fingerprint should change when summary changes")
	}
}

func TestSpliceRunes(t *testing.T) {
	body, start, end := spliceRunes("甲乙丙丁", 1, 3, "XX")
	if body != "甲XX丁" || start != 1 || end != 3 {
		t.Fatalf("got %q %d %d", body, start, end)
	}
}
