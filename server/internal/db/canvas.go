package db

import "gorm.io/gorm"

// Dependencies must also survive writes through the older outline and Agent routes.
func migrateCanvasC(tx *gorm.DB) error {
	for _, sql := range []string{
		`CREATE TRIGGER IF NOT EXISTS canvas_protect_version BEFORE DELETE ON chapter_versions WHEN OLD.source='canvas_revision' AND EXISTS(SELECT 1 FROM canvas_changes WHERE work_id=OLD.work_id AND kind='revise_scene' AND instr(before,OLD.id)>0) BEGIN SELECT RAISE(ABORT,'版本仍被故事画布撤销记录引用');END`,
		`CREATE UNIQUE INDEX IF NOT EXISTS canvas_occurrence ON event_presentations(work_id,event_id) WHERE role='occurrence'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS canvas_active_turn ON scene_relation_turns(work_id,scene_id,relation_id) WHERE status='active'`,
		`CREATE TRIGGER IF NOT EXISTS canvas_scene_delete BEFORE DELETE ON scene_units WHEN
 EXISTS(SELECT 1 FROM event_presentations WHERE scene_id=OLD.id) OR EXISTS(SELECT 1 FROM scene_bindings WHERE scene_id=OLD.id) OR EXISTS(SELECT 1 FROM scene_relation_turns WHERE scene_id=OLD.id AND status='active')
 BEGIN SELECT RAISE(ABORT,'场景有关联，请先在故事画布解除绑定、呈现和转折');END`,
		`CREATE TRIGGER IF NOT EXISTS canvas_event_delete BEFORE DELETE ON events WHEN
 EXISTS(SELECT 1 FROM event_presentations WHERE event_id=OLD.id) OR EXISTS(SELECT 1 FROM event_causes WHERE from_event_id=OLD.id OR to_event_id=OLD.id) OR EXISTS(SELECT 1 FROM scene_relation_turns WHERE source_event_id=OLD.id AND status='active')
 BEGIN SELECT RAISE(ABORT,'事件仍有场景或因果关联，请先解除');END`,
		`CREATE TRIGGER IF NOT EXISTS canvas_event_move BEFORE UPDATE OF chapter_id ON events WHEN
 EXISTS(SELECT 1 FROM event_presentations p JOIN scene_units s ON p.scene_id=s.id WHERE p.event_id=OLD.id AND p.role='occurrence' AND s.chapter_id<>NEW.chapter_id)
 BEGIN SELECT RAISE(ABORT,'请先解除原章主呈现');END`,
		`CREATE TRIGGER IF NOT EXISTS canvas_chapter_delete BEFORE DELETE ON chapters WHEN EXISTS(SELECT 1 FROM scene_bindings WHERE chapter_id=OLD.id) OR EXISTS(SELECT 1 FROM scene_units s WHERE s.chapter_id=OLD.id AND (EXISTS(SELECT 1 FROM event_presentations WHERE scene_id=s.id) OR EXISTS(SELECT 1 FROM scene_relation_turns WHERE scene_id=s.id AND status='active')))
 BEGIN SELECT RAISE(ABORT,'此章仍有场景关联');END`,
	} {
		if err := tx.Exec(sql).Error; err != nil {
			return err
		}
	}
	return nil
}
