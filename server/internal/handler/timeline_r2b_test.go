package handler

import (
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"
	"noveleditor/server/internal/db"
	"noveleditor/server/internal/model"
)

func timelineDB(t *testing.T) *gorm.DB {
	d, err := db.Open(filepath.Join(t.TempDir(), "r2b.db"))
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := d.DB()
	t.Cleanup(func() { sql.Close() })
	for _, ch := range []model.Chapter{
		{ID: "a", WorkID: "w", Idx: 1, Status: "confirmed", Body: "📜取信"},
		{ID: "b", WorkID: "w", Idx: 2, Status: "confirmed", Body: "拆信"},
		{ID: "c", WorkID: "w", Idx: 3, Status: "confirmed", Body: "三日前换信"},
	} {
		if err := d.Create(&ch).Error; err != nil {
			t.Fatal(err)
		}
	}
	return d
}
func TestPlanMoveAndUndo(t *testing.T) {
	d := timelineDB(t)
	initial := model.Event{ID: "p", WorkID: "w", ChapterID: "a", Idx: 1, Source: "planned", Title: "相遇", Story: model.StoryDetail{Time: model.StoryTime{Mode: "day", Clock: "day", Start: minute(0), End: minute(1)}}}
	if err := d.Create(&initial).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.Event{ID: "later", WorkID: "w", ChapterID: "c", Source: "manual", Title: "次日", Story: model.StoryDetail{Time: model.StoryTime{Mode: "relative", Anchor: "p", Delta: 1440}}}).Error; err != nil {
		t.Fatal(err)
	}
	state := func() historyState {
		x, err := currentHistory(d, "w")
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	run := func(in timelineInput, preview bool) (out timelineResult, err error) {
		err = d.Transaction(func(tx *gorm.DB) error { return applyTimeline(tx, "w", in, preview, &out) })
		return
	}
	read := func() model.Event {
		var e model.Event
		if err := d.First(&e, "id=?", "p").Error; err != nil {
			t.Fatal(err)
		}
		return e
	}
	prior := state()
	move := timelineInput{Op: "move_chapter", ChapterID: "b", Ord: 5, EventID: "p", RequestID: "move", BaseRevision: prior.revision()}
	preview, err := run(move, true)
	if err != nil || state() != prior {
		t.Fatalf("preview mutated data: %v", err)
	}
	move.PreviewHash = preview.PreviewHash
	if _, err := run(move, false); err != nil {
		t.Fatal(err)
	}
	if e := read(); e.ChapterID != "b" || e.NarrativeOrd != 5 || *e.Story.Time.Start != 0 {
		t.Fatalf("chapter move %+v", e)
	}
	stale := move
	stale.RequestID = "another"
	if _, err := run(stale, true); !errors.Is(err, timelineConflict) {
		t.Fatal("stale preview accepted")
	}
	next := timelineInput{Op: "move_story_time", EventID: "p", RequestID: "time", BaseRevision: state().revision(), Story: model.StoryDetail{Time: model.StoryTime{Mode: "day", Clock: "day", Start: minute(400), End: minute(401)}}}
	p, err := run(next, true)
	if err != nil || len(p.Affected) != 1 {
		t.Fatalf("missing preview %+v %v", p, err)
	}
	next.PreviewHash = p.PreviewHash
	if _, err = run(next, false); err != nil {
		t.Fatal(err)
	}
	if e := read(); e.ChapterID != "b" || e.NarrativeOrd != 5 || *e.Story.Time.Start != 400 {
		t.Fatal("cross-axis write")
	}
	if err := undoChange(d, "w", "move", "bad", state().revision()); !errors.Is(err, timelineConflict) {
		t.Fatal("out of order undo accepted")
	}
	for _, key := range []string{"time", "move"} {
		x := state()
		if x.undo == nil || x.undo.ID != key {
			t.Fatalf("missing undo %s %+v", key, x)
		}
		for i := 0; i < 2; i++ {
			if err := d.Transaction(func(tx *gorm.DB) error { return undoChange(tx, "w", key, "undo"+key, x.revision()) }); err != nil {
				t.Fatal(err)
			}
		}
	}
	if state().hash != prior.hash || state().revision() == prior.revision() {
		t.Fatalf("undo did not restore content %+v %+v", state(), prior)
	}
}

func TestThreadLifecycle(t *testing.T) {
	d := timelineDB(t)
	if err := d.Create(&model.NarrativeThread{ID: "t", WorkID: "w", Title: "红印", PlantedChapter: 1, DueChapter: 2, Status: "open"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := migrateThreads(d); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"mention", "defer", "resolve", "reopen"} {
		chapter := "b"
		if op == "resolve" {
			chapter = "c"
		}
		if _, err := changeThread(d, "t", op, pointInput{ChapterID: chapter}); err != nil {
			t.Fatal(err)
		}
	}
	var row model.NarrativeThread
	if err := d.First(&row, "id=?", "t").Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != "open" || row.PlantID != "a" || row.DueID != "c" || len(row.Points) != 3 || !row.Points[2].Inactive {
		t.Fatalf("history %+v", row)
	}
	projectThread(&row, map[string]int{"a": 2, "c": 5})
	if row.PlantedChapter != 2 || row.DueChapter != 5 {
		t.Fatal("chapter renumbering")
	}
	if row, err := changeThread(d, "t", "resolve", pointInput{}); err != nil || len(row.Points) != 3 {
		t.Fatal("old client invented recovery point")
	}
}
func TestKnowledgeCut(t *testing.T) {
	d := timelineDB(t)
	for i, c := range []string{"a", "b", "c"} {
		event := model.Event{WorkID: "w", ID: c, ChapterID: c, Idx: i + 1, Source: "manual", Story: model.StoryDetail{Time: model.StoryTime{Mode: "day", Clock: "day", Start: minute(100), End: minute(101)}}}
		if c == "b" {
			event.Story.Time.Start = minute(200)
			event.Story.Time.End = minute(201)
		} else {
			body := "📜取信"
			value := "未知"
			if c == "c" {
				body = "三日前换信"
				value = "知情"
			}
			event.Story.Evidence = &model.StoryEvidence{Start: 0, Quote: body, Hash: digest(body)}
			event.Story.Facts = []model.StoryFact{{CharacterID: "x", Field: "知情", Subject: "信被换", Value: value}}
		}
		if err := d.Create(&event).Error; err != nil {
			t.Fatal(err)
		}
		if err := d.Create(&model.EventCharacter{CharacterID: "x", EventID: c}).Error; err != nil {
			t.Fatal(err)
		}
	}
	g, err := loadStateGraph(d, "w")
	if err != nil {
		t.Fatal(err)
	}
	cut := g.events[1]
	if got := g.project("x", cut, false); len(got) != 1 || got[0].Value != "未知" {
		t.Fatalf("spoiler %+v", got)
	}
	if got := g.project("x", cut, true); len(got) != 2 || !got[0].Conflict || !got[1].Conflict {
		t.Fatalf("unresolved state %+v", got)
	}
	if len(g.project("other", cut, true)) != 0 {
		t.Fatal("knowledge leaked")
	}
	g.chapters["a"] = model.Chapter{ID: "a", Idx: 1, Status: "confirmed", Body: "改稿"}
	if len(g.project("x", cut, false)) != 0 {
		t.Fatal("stale evidence")
	}
}
func TestThreadEvidenceAndStaleWrites(t *testing.T) {
	d := timelineDB(t)
	if err := d.Create(&model.Event{ID: "scene", ChapterID: "b", WorkID: "w", Source: "manual"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.NarrativeThread{ID: "thread", WorkID: "w", PlantedChapter: 1, Status: "open"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := changeThread(d, "thread", "mention", pointInput{ChapterID: "c", EventID: "scene"}); err == nil {
		t.Fatal("cross-chapter evidence accepted")
	}
	row, err := changeThread(d, "thread", "mention", pointInput{ChapterID: "b", EventID: "scene"})
	if err != nil {
		t.Fatal(err)
	}
	state, err := currentHistory(d, "w")
	if err != nil {
		t.Fatal(err)
	}
	var out timelineResult
	if err := applyTimeline(d, "w", timelineInput{Op: "archive", EventID: "scene", BaseRevision: state.revision(), RequestID: "archive"}, true, &out); err == nil {
		t.Fatal("orphaned thread evidence")
	}
	n := 1
	payload := pointInput{Index: &n, Version: &row.Version, EventID: "scene"}
	updated, err := changeThread(d, "thread", "detach", payload)
	if err != nil || updated.Points[1].EventID != "" || updated.Points[1].ChapterID != "b" {
		t.Fatalf("detach %+v %v", updated, err)
	}
	if _, err := changeThread(d, "thread", "defer", payload); !errors.Is(err, timelineConflict) {
		t.Fatal("stale write accepted")
	}
}
func TestMentionIsNotKnowledge(t *testing.T) {
	d := timelineDB(t)
	if err := d.Create(&model.Character{ID: "x", WorkID: "w", Name: "林川"}).Error; err != nil {
		t.Fatal(err)
	}
	detail := model.StoryDetail{Mentions: []string{"x"}}
	if err := validateFacts(d, "w", nil, detail); err != nil {
		t.Fatal(err)
	}
	detail.Facts = []model.StoryFact{{CharacterID: "x", Field: "知情", Subject: "密信", Value: "已读"}}
	if err := validateFacts(d, "w", nil, detail); err == nil {
		t.Fatal("mention learned a fact")
	}
	if err := validateFacts(d, "w", []string{"x"}, detail); err == nil {
		t.Fatal("ambiguous participation")
	}
}
