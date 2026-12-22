package logic

import "github.com/google/uuid"

// Hold the parent before any task, node or workflow write. The owning task is
// read again by the caller after this lock, so a concurrent completion cannot
// be overwritten using a snapshot taken before waiting.
func (s *WorkItemService) lockWorkItemRequirement(id string) error {
	if s.svcCtx.DefaultDB == nil {
		return nil
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil
	}
	var requirementID string
	return s.svcCtx.DefaultDB.WithContext(s.ctx).Raw(`
 SELECT r.id FROM requirements r
 JOIN work_items wi ON wi.requirement_id::text=r.id::text
 WHERE wi.id=? AND wi.deleted_at IS NULL AND r.deleted_at IS NULL
 FOR UPDATE OF r`, id).Scan(&requirementID).Error
}
