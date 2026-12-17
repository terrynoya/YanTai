package handler

import (
	"testing"

	"noveleditor/server/internal/model"
)

func TestMergeLockedScenesInsertsByOrd(t *testing.T) {
	newRows := []model.SceneUnit{
		{ID: "a", Ord: 0},
		{ID: "b", Ord: 1},
	}
	locked := []model.SceneUnit{{ID: "L", Ord: 1, Status: "locked"}}
	got := mergeLockedScenes(newRows, locked)
	if len(got) != 3 || got[1].ID != "L" || got[0].ID != "a" || got[2].ID != "b" {
		t.Fatalf("got %+v", got)
	}
}

func TestParseSceneFork(t *testing.T) {
	raw := `{"chapterId":"c1","chapter":2,"label":"方案A","scenes":[{"title":"摊牌","summary":"码头对质"}]}`
	p, ok := parseSceneFork(raw)
	if !ok || p.Label != "方案A" || len(p.Scenes) != 1 || p.Scenes[0].Title != "摊牌" {
		t.Fatalf("parse: ok=%v %+v", ok, p)
	}
	if txt := formatProposalText(model.PendingProposal{Kind: "scene_fork", PayloadJSON: raw}, nil); txt != "场景方案「方案A」· 1 场" {
		t.Fatalf("text %q", txt)
	}
}
