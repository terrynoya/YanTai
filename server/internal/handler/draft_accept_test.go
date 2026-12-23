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

func TestPreferLongerDraft(t *testing.T) {
	old := "骑过第二个路口的时候，他想起来。"
	neu := old + "\n\n周正怎么打开的？后面还有一段。"
	if preferLongerDraft(old, neu) != neu {
		t.Fatal("should keep streamed tail")
	}
	if preferLongerDraft(neu, old) != neu {
		t.Fatal("should not shrink to prefix")
	}
}

func TestAcceptDraftUsesClientPreview(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "accept.db"))
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := d.DB()
	t.Cleanup(func() { sql.Close() })
	a := &API{DB: d}
	if err := d.Create(&model.Work{ID: "w", Title: "t"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.Chapter{ID: "c", WorkID: "w", Idx: 1, Status: "draft", Body: "旧正文"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.GenerationDraft{
		ID: "d1", WorkID: "w", ChapterID: "c", Status: "preview",
		Content: "骑过第二个路口的时候，他想起来——周正说“我帮你收起来了”，可他没说是哪一天收的。",
		CreatedAt: time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	preview := "骑过第二个路口的时候，他想起来——周正说“我帮你收起来了”，可他没说是哪一天收的。\n\n昨天下午抽屉是锁着的。周正怎么打开的？\n\n他又骑过第三个路口。"
	c := app.NewContext(1)
	c.Params = param.Params{{Key: "id", Value: "d1"}}
	c.Request.Header.SetMethod("POST")
	c.Request.Header.Set("Content-Type", "application/json")
	body, _ := json.Marshal(map[string]string{"mode": "replace", "content": preview})
	c.Request.SetBody(body)
	c.Request.Header.SetContentLength(len(body))
	a.AcceptDraft(context.Background(), c)
	if c.Response.StatusCode() != 200 {
		t.Fatalf("status %d %s", c.Response.StatusCode(), c.Response.Body())
	}
	var ch model.Chapter
	if err := d.First(&ch, "id = ?", "c").Error; err != nil {
		t.Fatal(err)
	}
	if ch.Body != preview {
		t.Fatalf("body lost tail: %q", ch.Body)
	}
}

func TestUpsertDraftKeepsLonger(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "upsert.db"))
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := d.DB()
	t.Cleanup(func() { sql.Close() })
	a := &API{DB: d}
	if err := d.Create(&model.Work{ID: "w", Title: "t"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.Chapter{ID: "c", WorkID: "w", Idx: 1, Status: "draft"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.WorkLease{WorkID: "w", LeaseID: "lease", Until: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&model.GenerationDraft{
		ID: "d1", WorkID: "w", ChapterID: "c", Status: "preview", Content: "短草稿", CreatedAt: time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	c := app.NewContext(0)
	c.Request.Header.SetMethod("POST")
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Lease-Id", "lease")
	body, _ := json.Marshal(map[string]string{"id": "d1", "workId": "w", "chapterId": "c", "content": "短草稿\n后面几段"})
	c.Request.SetBody(body)
	c.Request.Header.SetContentLength(len(body))
	a.UpsertDraft(context.Background(), c)
	if c.Response.StatusCode() != 200 {
		t.Fatalf("status %d %s", c.Response.StatusCode(), c.Response.Body())
	}
	var row model.GenerationDraft
	_ = d.First(&row, "id = ?", "d1")
	if row.Content != "短草稿\n后面几段" {
		t.Fatalf("got %q", row.Content)
	}
}
