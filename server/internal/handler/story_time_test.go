package handler

import (
	"errors"
	"gorm.io/gorm"
	"noveleditor/server/internal/db"
	"noveleditor/server/internal/model"
	"path/filepath"
	"testing"
)

func minute(n int64) *int64 { return &n }
func TestStoryOrder(t *testing.T) {
	events := []model.Event{{ID: "A"}, {ID: "B"}, {ID: "C"}, {ID: "D"}}
	events[0].Story.Time = model.StoryTime{Mode: "day", Clock: "day", Start: minute(4800), End: minute(4801)}
	events[1].Story.Time = model.StoryTime{Mode: "day", Clock: "day", Start: minute(5520), End: minute(5521)}
	events[2].Story.Time = model.StoryTime{Mode: "relative", Anchor: "A", Delta: -4320}
	events[3].Story.Time = model.StoryTime{Mode: "range", Clock: "day", Start: minute(5760), End: minute(7200)}
	pos, err := resolveTimes(events)
	if err != nil || *pos["C"].Start != 480 || *pos["A"].Start >= *pos["B"].Start || *pos["B"].Start >= *pos["D"].Start {
		t.Fatalf("positions: %+v %v", pos, err)
	}
	events[0].Story.Time = model.StoryTime{}
	pos, err = resolveTimes(events)
	if err != nil || pos["C"].Start != nil || pos["A"].Start != nil {
		t.Fatal("invented date")
	}
	events[0].Story.Time = model.StoryTime{Mode: "same", Anchor: "C"}
	if _, err = resolveTimes(events); err == nil {
		t.Fatal("cycle accepted")
	}
	events[0].Story.Time = model.StoryTime{Mode: "range", Start: minute(1), End: minute(0), Clock: "day"}
	if _, err = resolveTimes(events); err == nil {
		t.Fatal("invalid range accepted")
	}
}

func TestTimelineChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.db")
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := database.DB()
	defer sqlDB.Close()
	chapter := model.Chapter{ID: "c", WorkID: "w", Idx: 1, Body: "📜林川取信。"}
	if err := database.Create(&chapter).Error; err != nil {
		t.Fatal(err)
	}
	revision := func() string {
		state, err := currentHistory(database, "w")
		if err != nil {
			t.Fatal(err)
		}
		return state.revision()
	}
	run := func(in timelineInput, preview bool) (out timelineResult, err error) {
		err = database.Transaction(func(tx *gorm.DB) error { return applyTimeline(tx, "w", in, preview, &out) })
		return
	}
	save := func(in timelineInput) string {
		in.BaseRevision = revision()
		pre, err := run(in, true)
		if err != nil || revision() != in.BaseRevision {
			t.Fatalf("preview changed work: %v", err)
		}
		in.PreviewHash = pre.PreviewHash
		saved, err := run(in, false)
		if err != nil {
			t.Fatal(err)
		}
		again, err := run(in, false)
		if err != nil || again.ID != saved.ID {
			t.Fatal("repeated request created another event")
		}
		return saved.ID
	}
	first := timelineInput{Op: "create", RequestID: "1", ChapterID: "c", Title: "取信", Story: model.StoryDetail{Line: "主线", Evidence: &model.StoryEvidence{Start: 1, Quote: "林川取信"}, Time: model.StoryTime{Mode: "day", Clock: "day", Start: minute(4800), End: minute(4801)}}}
	before := revision()
	a := save(first)
	if _, err := run(timelineInput{Op: "create", RequestID: "stale", BaseRevision: before}, true); !errors.Is(err, timelineConflict) {
		t.Fatal("stale revision accepted")
	}
	second := timelineInput{Op: "create", RequestID: "2", ChapterID: "c", Title: "换信", Planned: true, Story: model.StoryDetail{Line: "调查线", Cross: []string{"主线"}, Time: model.StoryTime{Mode: "relative", Anchor: a, Delta: -4320}}}
	b := save(second)
	if _, err := run(timelineInput{Op: "archive", RequestID: "3", EventID: a, BaseRevision: revision()}, true); err == nil {
		t.Fatal("orphaned dependency")
	}
	first.Op, first.EventID, first.RequestID = "edit", a, "4"
	first.Story.Time = model.StoryTime{}
	first.BaseRevision = revision()
	p, err := run(first, true)
	if err != nil || len(p.Affected) != 1 || p.Affected[0] != "换信" {
		t.Fatalf("preview %+v %v", p, err)
	}
	save(first)
	var stored model.Event
	if err := database.First(&stored, "id=?", a).Error; err != nil {
		t.Fatal(err)
	}
	if evidenceState(stored.Story.Evidence, chapter.Body) != "bound" || evidenceState(stored.Story.Evidence, "改稿") != "stale" {
		t.Fatal("evidence mismatch")
	}
	save(timelineInput{Op: "archive", RequestID: "5", EventID: b})
	first.RequestID = "6"
	first.Actors = []string{"other-work"}
	first.BaseRevision = revision()
	if _, err := run(first, true); err == nil {
		t.Fatal("foreign actor accepted")
	}
	var ch model.Chapter
	if err := database.First(&ch, "id=?", chapter.ID).Error; err != nil || ch.Body != chapter.Body || ch.Idx != 1 {
		t.Fatal("chapter changed")
	}
}

func TestLegacyTimelineMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	for i := 0; i < 3; i++ {
		database, err := db.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, _ := database.DB()
		if i == 0 {
			for _, key := range []string{"p1", "p2"} {
				if err := database.Create(&model.Event{ID: key, ChapterID: "c", WorkID: "w", Source: "plan"}).Error; err != nil {
					t.Fatal(err)
				}
			}
		} else {
			var events []model.Event
			if err := database.Order("id").Find(&events).Error; err != nil || len(events) != 2 || events[0].OriginKey != "plan/c" || events[1].OriginKey != "" {
				t.Fatalf("migration lost or rebound events: %+v %v", events, err)
			}
		}
		sqlDB.Close()
	}
}
