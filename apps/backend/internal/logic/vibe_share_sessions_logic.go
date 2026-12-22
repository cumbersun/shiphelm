package logic

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ArchiveEmptySession marks an empty global session archived and intentionally
// leaves sessions with agenda items untouched.
func (l *VibeShareLogic) ArchiveEmptySession(id string) error {
	db, err := l.db()
	if err != nil {
		return err
	}
	var s struct {
		ID      string
		SpaceID sql.NullString
	}
	if err = db.Table("vibe_share_sessions").Where("id=?", strings.TrimSpace(id)).First(&s).Error; err != nil {
		return err
	}
	var count int64
	if err = db.Table("vibe_share_session_items").Where("session_id=?", s.ID).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return errors.New("session is not empty")
	}
	return db.Table("vibe_share_sessions").Where("id=?", s.ID).Updates(map[string]interface{}{"archive_status": "archived", "updated_at": time.Now()}).Error
}
