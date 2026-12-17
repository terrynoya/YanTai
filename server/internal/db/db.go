package db

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"noveleditor/server/internal/model"
)

func Open(path string) (*gorm.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	gdb, err := gorm.Open(sqlite.Open(path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, err
	}
	if err := gdb.AutoMigrate(
		&model.Work{},
		&model.Page{},
		&model.Chapter{},
		&model.Character{},
		&model.Relation{},
		&model.AgentThread{},
		&model.GenerationDraft{},
		&model.ChapterVersion{},
		&model.Appearance{},
		&model.WorkLease{},
		&model.ImportJob{},
		&model.Location{},
		&model.Event{},
		&model.EventCharacter{},
		&model.StateLedger{},
		&model.NarrativeThread{},
		&model.PendingProposal{},
		&model.WorkSnapshot{},
		&model.WorkSnapshotChapter{},
		&model.ChapterOutline{},
		&model.SceneUnit{},
	); err != nil {
		return nil, err
	}
	return gdb, nil
}
