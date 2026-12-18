package handler

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"

	"noveleditor/server/internal/db"
	"noveleditor/server/internal/model"
)

func TestTimelinePreservesChapterEventsAndFacts(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "timeline.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	a := &API{DB: database}
	for _, row := range []any{
		&model.Work{ID: "w", Title: "潮声"},
		&model.Chapter{ID: "c", WorkID: "w", Idx: 1, Status: "confirmed", Title: "正文标题", Body: "林川看见了苏晚。", Summary: "偶遇"},
		&model.Event{ID: "a", WorkID: "w", ChapterID: "c", Idx: 1, Source: "plan", Title: "原计划", Summary: "相约"},
		&model.Event{ID: "b", WorkID: "w", ChapterID: "c", Idx: 1, Source: "manual", Title: "另一场戏"},
		&model.Character{ID: "x", WorkID: "w", Name: "林川"},
		&model.Character{ID: "y", WorkID: "w", Name: "苏晚"},
		&model.Relation{ID: "r", WorkID: "w", FromID: "x", ToID: "y", Kind: "共同出场"},
		&model.StateLedger{ID: "f", WorkID: "w", ChapterID: "c", RelationID: "r", Field: "relation", Value: "共同出场", Status: "active"},
	} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := a.RepairTimeline(); err != nil {
		t.Fatal(err)
	}
	var before int64
	if err := database.Raw("SELECT total_changes()").Scan(&before).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		c := app.NewContext(1)
		c.Params = param.Params{{Key: "id", Value: "w"}}
		a.GetTimeline(context.Background(), c)
		var after int64
		if err := database.Raw("SELECT total_changes()").Scan(&after).Error; err != nil || after != before {
			t.Fatalf("GET wrote to database: %d -> %d, %v", before, after, err)
		}
		var got struct {
			Chapters []timelineChapter
			Lanes    []timelineLane
			Events   []timelineEvent
		}
		if err := json.Unmarshal(c.Response.Body(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Chapters) != 1 || len(got.Chapters[0].Events) != 3 {
			t.Fatalf("chapters: %+v", got.Chapters)
		}
		if len(got.Events) != len(got.Chapters[0].Events) {
			t.Fatalf("matrix events: %+v", got.Events)
		}
		for j, e := range got.Chapters[0].Events {
			if got.Events[j].ID != e.ID || got.Events[j].Label == "" {
				t.Fatalf("matrix event %d does not match card: %+v", j, got.Events[j])
			}
			switch e.Source {
			case "plan":
				if e.Title != "原计划" || e.Summary != "相约" || len(e.ActorIDs) != 0 {
					t.Fatalf("plan overwritten: %+v", e)
				}
			case "manual":
				if e.Title != "另一场戏" {
					t.Fatalf("manual event overwritten: %+v", e)
				}
			case "confirm":
				if e.Summary != "偶遇" || len(e.ActorIDs) != 2 || e.ID != got.Chapters[0].EventID {
					t.Fatalf("confirmed event: %+v", e)
				}
			default:
				t.Fatalf("unexpected event: %+v", e)
			}
		}
		if len(got.Lanes) != 2 {
			t.Fatalf("lanes: %+v", got.Lanes)
		}
		for _, lane := range got.Lanes {
			want := map[string]string{"x": "与苏晚共同出场", "y": "与林川共同出场"}[lane.CharacterID]
			if len(lane.Beats) != 1 || len(lane.Beats[0].Facts) != 1 || lane.Beats[0].Facts[0] != want {
				t.Fatalf("lane: %+v", lane)
			}
		}
	}
}
