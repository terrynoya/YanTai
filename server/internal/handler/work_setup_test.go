package handler

import (
	"testing"

	"noveleditor/server/internal/model"
)

func TestWordsPerChapter(t *testing.T) {
	if WordsPerChapter(model.Work{}) != 0 {
		t.Fatal("empty setup should be 0")
	}
	n := WordsPerChapter(model.Work{ChapterCount: 30, TargetWords: 150000})
	if n != 5000 {
		t.Fatalf("got %d want 5000", n)
	}
	n = WordsPerChapter(model.Work{ChapterCount: 100, TargetWords: 50000})
	if n != 800 {
		t.Fatalf("floor 800, got %d", n)
	}
	n = WordsPerChapter(model.Work{
		ChapterCount: 30, TargetWords: 150000,
		WordsPerChapterLocked: true, WordsPerChapterOverride: 3200,
	})
	if n != 3200 {
		t.Fatalf("locked override got %d", n)
	}
}

func TestDefaultDraftMaxChars(t *testing.T) {
	if DefaultDraftMaxChars(model.Work{}) != 1800 {
		t.Fatal("unset default 1800")
	}
	n := DefaultDraftMaxChars(model.Work{ChapterCount: 30, TargetWords: 150000})
	if n != 5000 {
		t.Fatalf("got %d", n)
	}
	n = DefaultDraftMaxChars(model.Work{WordsPerChapterLocked: true, WordsPerChapterOverride: 12000})
	if n != 12000 {
		t.Fatalf("locked 12000 got %d", n)
	}
}
