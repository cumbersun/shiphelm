// @description Paged administration queries; callers must authorize the announcements module.
package announcements

import (
	"context"
	"gateai_aicp/apps/backend/internal/console"
	"gorm.io/gorm"
)

type Filters struct {
	Q, Type, Status string
	Page, PageSize  int
}

func (s *Store) List(ctx context.Context, f Filters) (console.Page[Announcement], error) {
	p := console.Page[Announcement]{Items: []Announcement{}, Page: f.Page, PageSize: f.PageSize}
	if f.Type != "" && !map[string]bool{"maintenance": true, "incident": true, "product": true, "release": true, "other": true}[f.Type] {
		return p, fieldError("type", "请选择有效公告类型")
	}
	if f.Status != "" && f.Status != "draft" && f.Status != "published" && f.Status != "withdrawn" {
		return p, fieldError("status", "公告状态无效")
	}
	q := s.DB.WithContext(ctx).Model(&Announcement{}).Where("deleted_at IS NULL")
	if f.Q != "" {
		q = q.Where("POSITION(LOWER(?) IN LOWER(title))>0", f.Q)
	}
	if f.Type != "" {
		q = q.Where("type=?", f.Type)
	}
	if f.Status != "" {
		q = q.Where("status=?", f.Status)
	}
	if e := q.Count(&p.Total).Error; e != nil {
		return p, e
	}
	e := q.Omit("body", "recipient_ids").Order("updated_at DESC,id DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&p.Items).Error
	if e != nil {
		return p, e
	}
	authors := make([]*console.RecordAuthors, len(p.Items))
	// Bodies and draft audience IDs are loaded on detail only.
	for i := range p.Items {
		authors[i] = &p.Items[i].RecordAuthors
		p.Items[i].Body = ""
		p.Items[i].RecipientIDs = nil
	}
	return p, console.LoadRecordAuthors(ctx, s.DB, authors)
}
func userPage(q *gorm.DB, page, size int) (console.Page[console.User], error) {
	p := console.Page[console.User]{Items: []console.User{}, Page: page, PageSize: size}
	if e := q.Count(&p.Total).Error; e != nil {
		return p, e
	}
	e := q.Select("u.id,u.username AS name,u.user_key AS account_label,COALESCE(u.avatar_url,'') AS avatar_url,(" + availableSQL + ") AS account_available").Order("u.username,u.id").Offset((page - 1) * size).Limit(size).Scan(&p.Items).Error
	return p, e
}
func (s *Store) SearchUsers(ctx context.Context, q string, page, size int) (console.Page[console.User], error) {
	db := s.DB.WithContext(ctx).Table("users u").Where(availableSQL)
	if q != "" {
		db = db.Where("POSITION(LOWER(?) IN LOWER(u.username))>0 OR POSITION(LOWER(?) IN LOWER(u.user_key))>0", q, q)
	}
	return userPage(db, page, size)
}
func (s *Store) Recipients(ctx context.Context, actor, id, token string, page, size int) (console.Page[console.User], error) {
	q := s.DB.WithContext(ctx).Table("users u")
	if token != "" {
		p, e := s.preview(ctx, actor, id, token)
		if e != nil {
			return console.Page[console.User]{}, e
		}
		q = q.Where("u.id IN ?", p.RecipientIDs)
	} else {
		a, e := s.Get(ctx, id)
		if e != nil {
			return console.Page[console.User]{}, e
		}
		if a.Status == "draft" {
			q = q.Where("u.id IN ?", a.RecipientIDs)
		} else {
			q = q.Joins("JOIN console_announcement_recipients r ON r.user_id=u.id AND r.announcement_id=?", id)
		}
	}
	return userPage(q, page, size)
}
