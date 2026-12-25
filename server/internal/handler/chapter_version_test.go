package handler

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"

	"noveleditor/server/internal/db"
	"noveleditor/server/internal/model"
)

func TestDiffAndGetVersion(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "ver.db"))
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := d.DB()
	t.Cleanup(func() { sql.Close() })
	a := &API{DB: d}
	if err := d.Create(&model.Work{ID: "w", Title: "t"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.Chapter{ID: "c", WorkID: "w", Idx: 1, Status: "draft", Body: "改后正文"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.ChapterVersion{
		ID: "v1", WorkID: "w", ChapterID: "c", Title: "一", Source: "manual",
		Body: "改前正文", CreatedAt: time.Now().Add(-time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}
	c := app.NewContext(1)
	c.Params = param.Params{{Key: "id", Value: "c"}}
	c.Request.SetRequestURI("/diff?from=v1")
	a.DiffChapter(context.Background(), c)
	if c.Response.StatusCode() != 200 {
		t.Fatalf("diff %d %s", c.Response.StatusCode(), c.Response.Body())
	}
	var out struct {
		Added   int `json:"added"`
		Deleted int `json:"deleted"`
		Same    bool `json:"same"`
		Spans   []struct{ Kind, Text string }
	}
	if err := json.Unmarshal(c.Response.Body(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Same || out.Added == 0 || out.Deleted == 0 {
		t.Fatalf("want visible change, got %+v", out)
	}

	g := app.NewContext(2)
	g.Params = param.Params{{Key: "id", Value: "c"}, {Key: "versionId", Value: "v1"}}
	a.GetVersion(context.Background(), g)
	if g.Response.StatusCode() != 200 {
		t.Fatalf("get %d %s", g.Response.StatusCode(), g.Response.Body())
	}
	var ver model.ChapterVersion
	if err := json.Unmarshal(g.Response.Body(), &ver); err != nil {
		t.Fatal(err)
	}
	if ver.Body != "改前正文" {
		t.Fatalf("body %q", ver.Body)
	}
}
