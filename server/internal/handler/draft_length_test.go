package handler

import (
	"strings"
	"testing"

	"noveleditor/server/internal/config"
	"noveleditor/server/internal/model"
)

func TestRequestedDraftWords(t *testing.T) {
	if n := requestedDraftWords("让agent扩写到10000字"); n != 10000 {
		t.Fatalf("got %d", n)
	}
	if n := requestedDraftWords("写到1万字"); n != 10000 {
		t.Fatalf("wan got %d", n)
	}
	if n := requestedDraftWords("改第2章"); n != 0 {
		t.Fatalf("chapter number got %d", n)
	}
	if n := requestedDraftWords("扩写到10000字，全书150000字"); n != 10000 {
		t.Fatalf("book total got %d", n)
	}
}

func TestScaleSceneWords(t *testing.T) {
	rows := []model.SceneUnit{
		{TargetWords: 666}, {TargetWords: 1000}, {TargetWords: 1000}, {TargetWords: 1000}, {TargetWords: 1334},
	}
	got := scaleSceneWords(rows, 10000)
	sum := 0
	for _, n := range got {
		sum += n
	}
	if sum != 10000 {
		t.Fatalf("sum %d: %v", sum, got)
	}
	if got[0]*2 != got[4] && got[4] < got[1] {
		t.Fatalf("proportions changed: %v", got)
	}
}

func TestDraftTargetPrefersInstruction(t *testing.T) {
	work := model.Work{WordsPerChapterLocked: true, WordsPerChapterOverride: 10000}
	if n := draftTargetChars("扩写到10000字", 5000, work); n != 10000 {
		t.Fatalf("instruction target got %d", n)
	}
	if n := draftTargetChars("继续写", 0, work); n != 10000 {
		t.Fatalf("locked target got %d", n)
	}
	custom := config.Draft{MinChars: 2000, DefaultChars: 2500, BatchChars: 3000, MaxTokens: 4096}
	if n := draftTargetCharsWith("写800字", 0, model.Work{}, custom); n != 2500 {
		t.Fatalf("below min should fall to default, got %d", n)
	}
}

func TestDraftPassAndBatchHint(t *testing.T) {
	d := config.Draft{BatchChars: 8000}.WithDefaults(0)
	if n := draftPassChars(0, 50000, d); n != 8000 {
		t.Fatalf("first pass got %d", n)
	}
	if n := draftPassChars(16000, 50000, d); n != 8000 {
		t.Fatalf("mid pass got %d", n)
	}
	if n := draftPassChars(48000, 50000, d); n != 2000 {
		t.Fatalf("last pass got %d", n)
	}
	hint := draftBatchHint(50000, d)
	if !strings.Contains(hint, "超过单次上限") || !strings.Contains(hint, "分批") {
		t.Fatalf("hint: %s", hint)
	}
	if hint := draftBatchHint(5000, d); !strings.Contains(hint, "可一次起草") {
		t.Fatalf("small target hint: %s", hint)
	}
}
