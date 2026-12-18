package handler

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
	"noveleditor/server/internal/model"
)

func TestRelationHistory(t *testing.T) {
	d := timelineDB(t)
	a := &API{DB: d}
	for _, v := range []any{
		&model.Work{ID: "w"}, &model.Work{ID: "other"},
		&model.Character{ID: "x", WorkID: "w", Name: "林川"}, &model.Character{ID: "y", WorkID: "w", Name: "苏晚"},
		&model.Character{ID: "z", WorkID: "other"}, &model.Chapter{ID: "foreign", WorkID: "other", Idx: 1},
	} {
		if err := d.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	post := func(r string, input relationInput, status int) model.Relation {
		t.Helper()
		c := app.NewContext(2)
		c.Params = param.Params{{Key: "id", Value: "w"}, {Key: "relation", Value: r}}
		c.Request.Header.SetMethod("POST")
		c.Request.Header.Set("Content-Type", "application/json")
		data, _ := json.Marshal(input)
		c.Request.SetBody(data)
		c.Request.Header.SetContentLength(len(data))
		if r == "" {
			a.CreateRelation(context.Background(), c)
		} else {
			a.AddRelationStage(context.Background(), c)
		}
		if c.Response.StatusCode() != status {
			t.Fatalf("status %d, want %d: %s", c.Response.StatusCode(), status, c.Response.Body())
		}
		var result model.Relation
		if status == 201 {
			if err := json.Unmarshal(c.Response.Body(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	post("", relationInput{FromID: "x", ToID: "z", Kind: "好友"}, 400)
	post("", relationInput{FromID: "x", ToID: "x", Kind: "好友"}, 400)
	post("", relationInput{FromID: "x", ToID: "y", Kind: "好友", ChapterID: "foreign"}, 404)
	var count int64
	d.Model(&model.Relation{}).Count(&count)
	if count != 0 {
		t.Fatal("invalid first stage left a relation")
	}
	r := post("", relationInput{FromID: "x", ToID: "y", Kind: "好友", ChapterID: "a"}, 201)
	post(r.ID, relationInput{ChapterID: "c", Kind: "和解"}, 201)
	r = post(r.ID, relationInput{ChapterID: "b", Kind: "争执"}, 201)
	if len(r.Stages) != 3 || r.Stages[1].Value != "争执" {
		t.Fatalf("invalid ordering: %+v", r)
	}
	post(r.ID, relationInput{ChapterID: "b", Kind: "覆盖"}, 409)
	change := relationInput{ChapterID: "b", Kind: "反目", Note: "换信", ReplaceID: r.Stages[1].ID}
	r = post(r.ID, change, 201)
	post(r.ID, change, 409)
	post(r.ID, relationInput{ChapterID: "foreign", Kind: "跨作品"}, 404)
	if len(r.Stages) != 3 || r.Stages[1].Note != "换信" {
		t.Fatalf("unexpected stages %+v", r.Stages)
	}
	for idx, want := range []string{"", "好友", "反目", "和解"} {
		var stored []model.Relation
		d.Where("id=?", r.ID).Find(&stored)
		projected := relationsBefore(d, "w", stored, &model.Chapter{Idx: idx + 1})
		got := ""
		if len(projected) > 0 {
			got = projected[0].Kind
		}
		if got != want {
			t.Fatalf("writing chapter %d: got %q want %q", idx+1, got, want)
		}
	}
	rows := a.ledgerForPrompt("w", 3, []string{"x"})
	if len(rows) != 1 || rows[0].Value != "林川 → 苏晚 · 反目" {
		t.Fatalf("prompt: %+v", rows)
	}
	legacy := post("", relationInput{FromID: "x", ToID: "y", Kind: "同事"}, 201)
	legacy = post(legacy.ID, relationInput{ChapterID: "b", Kind: "离职"}, 201)
	if legacy.Kind != "同事" || len(legacy.Stages) != 1 {
		t.Fatal(legacy)
	}
}
