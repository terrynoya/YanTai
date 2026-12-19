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
		&model.TimelineChange{},
		&model.EventCharacter{},
		&model.StateLedger{},
		&model.NarrativeThread{},
		&model.PendingProposal{},
		&model.WorkSnapshot{},
		&model.WorkSnapshotChapter{},
		&model.ChapterOutline{},
		&model.SceneUnit{},
		&model.RelationStageSource{}, &model.CanvasChange{}, &model.CanvasPreview{}, &model.CanvasReview{},
		&model.EventPresentation{}, &model.EventCause{}, &model.SceneBinding{}, &model.SceneRelationTurn{},
	); err != nil {
		return nil, err
	}
	// Bind only the oldest legacy summary per source. Never discard duplicate rows.
	if err := gdb.Transaction(func(tx *gorm.DB) error {
		if err := migrateCanvasC(tx); err != nil {
			return err
		}
		if err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS timeline_origin ON events(work_id,origin_key) WHERE origin_key <> ''`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE events AS e SET origin_key = source || '/' || chapter_id
    WHERE source IN ('plan','confirm') AND chapter_id <> '' AND coalesce(origin_key,'')=''
    AND NOT EXISTS (SELECT 1 FROM events x WHERE x.work_id=e.work_id AND x.origin_key=e.source || '/' || e.chapter_id)
    AND e.id=(SELECT x.id FROM events x WHERE x.work_id=e.work_id AND x.chapter_id=e.chapter_id AND x.source=e.source ORDER BY x.created_at,x.id LIMIT 1)`).Error; err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return gdb, nil
}
