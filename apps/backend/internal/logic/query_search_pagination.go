package logic

import "gorm.io/gorm"

func applyQuerySearchPagination(db *gorm.DB, entity string, offset, limit int) *gorm.DB {
	// Calendar returns one complete people/requirements projection, not a page of tasks.
	if entity == "schedule" {
		return db.Offset(-1).Limit(-1)
	}
	return db.Offset(offset).Limit(limit)
}
