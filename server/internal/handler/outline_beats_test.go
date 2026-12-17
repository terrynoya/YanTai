package handler

import (
	"strings"
	"testing"

	"noveleditor/server/internal/model"
)

func TestSplitBeatText(t *testing.T) {
	got := splitBeatText("码头摊牌 → 文件袋未拆 → 未知来电")
	if len(got) != 3 || got[1] != "文件袋未拆" {
		t.Fatalf("arrow split: %#v", got)
	}
	got = splitBeatText("1. 写字楼\n2. 旧城区\n3. 收束")
	if len(got) != 3 || got[0] != "写字楼" {
		t.Fatalf("numbered lines: %#v", got)
	}
}

func TestApplyOutlineBeats(t *testing.T) {
	var row model.ChapterOutline
	applyOutlineBeats(&row, []string{"  A ", "", "B"}, "")
	if row.Beat != "A → B" {
		t.Fatalf("beat summary %q", row.Beat)
	}
	if len(outlineBeatsOf(row)) != 2 {
		t.Fatalf("beats %#v", outlineBeatsOf(row))
	}
}

func TestCoalesceOutlineNarrativeFromLiteralNewlines(t *testing.T) {
	var row model.ChapterOutline
	applyOutlineBeats(&row, []string{"开场：写字楼加班。\\n2. 异常细节：编号对不上。\\n3. 旧城区：赵铁生漏话。"}, "")
	coalesceOutlineNarrative(&row)
	if strings.TrimSpace(row.Synopsis) == "" {
		t.Fatal("synopsis should be backfilled")
	}
	beats := outlineBeatsOf(row)
	if len(beats) < 3 {
		t.Fatalf("want >=3 hooks, got %#v", beats)
	}
}
