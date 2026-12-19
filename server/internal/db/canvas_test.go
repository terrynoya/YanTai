package db

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"noveleditor/server/internal/model"
)

func TestCanvasMigrationKeepsOldScenes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	old, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = old.AutoMigrate(&model.Work{}, &model.Chapter{}, &model.SceneUnit{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.Work{ID: "w", Title: "旧稿"},
		&model.Chapter{ID: "c", WorkID: "w", Idx: 1, Body: "📜初稿", Status: "confirmed"},
		&model.SceneUnit{ID: "s", WorkID: "w", ChapterID: "c", Title: "旧场景", BodyEnd: 2, Status: "locked"},
	} {
		if err = old.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	sql, _ := old.DB()
	sql.Close()
	for i := 0; i < 2; i++ {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var s model.SceneUnit
		var c model.Chapter
		var count int64
		if db.First(&s, "id=?", "s").Error != nil || db.First(&c, "id=?", "c").Error != nil || c.Body != "📜初稿" || s.Status != "locked" || s.BodyEnd != 2 {
			t.Fatal(c, s)
		}
		if err = db.Model(&model.SceneBinding{}).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("must not guess binding", err)
		}
		if i == 0 {
			if err = db.Create(&model.SceneRelationTurn{ID: "x", WorkID: "w", RelationID: "r", SceneID: "s", Status: "active"}).Error; err != nil {
				t.Fatal(err)
			}
		} else if db.Create(&model.SceneRelationTurn{ID: "y", WorkID: "w", RelationID: "r", SceneID: "s", Status: "active"}).Error == nil {
			t.Fatal("duplicate active turn")
		}
		sql, _ = db.DB()
		sql.Close()
	}
}
