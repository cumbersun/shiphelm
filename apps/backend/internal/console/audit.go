package console

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type auditRow struct {
	Audit
	BeforeJSON []byte `gorm:"column:before_state"`
	AfterJSON  []byte `gorm:"column:after_state"`
}

func decodeAudit(row auditRow) (Audit, error) {
	a := row.Audit
	if a.ResourceType == "announcement" {
		var before, after map[string]any
		if len(row.BeforeJSON) > 0 {
			if err := json.Unmarshal(row.BeforeJSON, &before); err != nil {
				return a, err
			}
		}
		if err := json.Unmarshal(row.AfterJSON, &after); err != nil {
			return a, err
		}
		a.BeforeState = before
		a.AfterState = after
		return a, nil
	}
	var before *Snapshot
	var after Snapshot
	if len(row.BeforeJSON) > 0 {
		if err := json.Unmarshal(row.BeforeJSON, &before); err != nil {
			return a, err
		}
	}
	err := json.Unmarshal(row.AfterJSON, &after)
	if before != nil {
		a.BeforeState = before
	}
	a.AfterState = after
	return a, err
}
func (s *Store) Audits(ctx context.Context, f Filters) (Page[Audit], error) {
	p := Page[Audit]{Items: []Audit{}, Page: f.Page, PageSize: f.PageSize}
	q := s.DB.WithContext(ctx).Table("console_audit_logs")
	for key, value := range map[string]string{"actor_id": f.ActorID, "resource_type": f.ResourceType, "resource_id": f.ResourceID, "action": f.Action} {
		if value != "" {
			q = q.Where(key+" = ?", value)
		}
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at < ?", *f.To)
	}
	if err := q.Count(&p.Total).Error; err != nil {
		return p, err
	}
	var rows []auditRow
	if err := q.Order("created_at DESC,id DESC").Limit(f.PageSize).Offset((f.Page - 1) * f.PageSize).Scan(&rows).Error; err != nil {
		return p, err
	}
	for _, row := range rows {
		a, err := decodeAudit(row)
		if err != nil {
			return p, err
		}
		a.BeforeState = nil
		a.AfterState = Snapshot{}
		p.Items = append(p.Items, a)
	}
	return p, s.loadAuditAvatars(ctx, p.Items)
}
func (s *Store) Audit(ctx context.Context, id string) (Audit, error) {
	var row auditRow
	err := s.DB.WithContext(ctx).Table("console_audit_logs").Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Audit{}, problem(404, "AUDIT_NOT_FOUND", "操作记录不存在")
	}
	if err != nil {
		return Audit{}, err
	}
	a, err := decodeAudit(row)
	if err != nil {
		return Audit{}, err
	}
	items := []Audit{a}
	err = s.loadAuditAvatars(ctx, items)
	return items[0], err
}

// Resolve current pictures by user ID while retaining the recorded display names.
func (s *Store) loadAuditAvatars(ctx context.Context, items []Audit) error {
	ids := make([]string, 0, 2*len(items))
	for _, item := range items {
		if item.ActorID != nil {
			ids = append(ids, *item.ActorID)
		}
		if item.ResourceType == "member" && uuid.Validate(item.ResourceID) == nil {
			ids = append(ids, item.ResourceID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var users []struct {
		ID        string
		AvatarURL string
	}
	if err := s.DB.WithContext(ctx).Table("users").Select("id, avatar_url").Where("id IN ? AND deleted_at IS NULL", ids).Scan(&users).Error; err != nil {
		return err
	}
	pictures := make(map[string]string, len(users))
	for _, user := range users {
		pictures[user.ID] = user.AvatarURL
	}
	for i := range items {
		item := &items[i]
		if item.ActorID != nil {
			item.ActorAvatarURL = pictures[*item.ActorID]
		}
		if item.ResourceType == "member" {
			item.TargetAvatarURL = pictures[item.ResourceID]
		}
	}
	return nil
}
