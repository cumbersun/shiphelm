// @description PostgreSQL persistence, module authorization and frozen publication previews.
package announcements

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/console"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"reflect"
	"time"
)

const availableSQL = "u.deleted_at IS NULL AND (u.status='ACTIVE' OR u.status='')"

func (s *Store) authorize(ctx context.Context, actor string) error {
	return (&console.Store{DB: s.DB}).AuthorizeModule(ctx, actor, "announcements")
}
func (s *Store) transaction(ctx context.Context, actor string, fn func(*Store) error) error {
	if s.DB == nil {
		return problem(503, "SERVICE_UNAVAILABLE", "公告服务暂不可用")
	}
	return s.DB.WithContext(ctx).Transaction(func(db *gorm.DB) error {
		if err := db.Exec("SELECT pg_advisory_xact_lock(?)", console.AuthorizationLock).Error; err != nil {
			return err
		}
		tx := &Store{DB: db}
		if err := tx.authorize(ctx, actor); err != nil {
			return err
		}
		return fn(tx)
	})
}
func (s *Store) Get(ctx context.Context, id string) (Announcement, error) {
	var a Announcement
	if _, e := uuid.Parse(id); e != nil {
		return a, problem(404, "NOT_FOUND", "公告不存在")
	}
	err := s.DB.WithContext(ctx).Where("id=? AND deleted_at IS NULL", id).Take(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = problem(404, "NOT_FOUND", "公告不存在")
	}
	return a, err
}
func (s *Store) locked(ctx context.Context, id string) (Announcement, error) {
	return (&Store{DB: s.DB.Clauses(clause.Locking{Strength: "UPDATE"})}).Get(ctx, id)
}
func (s *Store) audience(ctx context.Context, c Content) ([]string, error) {
	ids := []string{}
	q := s.DB.WithContext(ctx).Table("users u").Where(availableSQL)
	if c.AudienceMode == "selected" {
		q = q.Where("u.id IN ?", c.RecipientIDs)
	}
	if err := q.Order("u.id").Pluck("u.id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) == 0 || (c.AudienceMode == "selected" && !reflect.DeepEqual(ids, c.RecipientIDs)) {
		return nil, problem(409, "AUDIENCE_CHANGED", "接收人已失效或范围为空，请重新核对")
	}
	return ids, nil
}
func (s *Store) Preview(ctx context.Context, actor, id string, version int64) (Preview, error) {
	var out Preview
	err := s.transaction(ctx, actor, func(tx *Store) error {
		a, e := tx.locked(ctx, id)
		if e != nil {
			return e
		}
		if a.Version != version {
			return problem(409, "VERSION_CONFLICT", "草稿已改变，请刷新核对")
		}
		if a.Status != "draft" {
			return problem(409, "INVALID_STATE", "仅草稿可以发布")
		}
		c, e := Normalize(a.Content, true, time.Now())
		if e != nil {
			return e
		}
		ids, e := tx.audience(ctx, c)
		if e != nil {
			return e
		}
		out = Preview{Token: uuid.NewString(), ActorID: actor, AnnouncementID: id, Version: version, Content: c, RecipientIDs: ids, RecipientCount: len(ids), ExpiresAt: time.Now().UTC().Add(5 * time.Minute)}
		if e = tx.DB.Where("expires_at < ?", time.Now()).Delete(&Preview{}).Error; e != nil {
			return e
		}
		return tx.DB.Create(&out).Error
	})
	return out, err
}
func (s *Store) preview(ctx context.Context, actor, id, token string) (Preview, error) {
	var p Preview
	if _, e := uuid.Parse(token); e != nil {
		return p, problem(409, "PREVIEW_EXPIRED", "发布核对已失效，请重新预览")
	}
	err := s.DB.WithContext(ctx).Where("token=? AND actor_id=? AND announcement_id=? AND expires_at>?", token, actor, id, time.Now()).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = problem(409, "PREVIEW_EXPIRED", "发布核对已失效，请重新预览")
	}
	return p, err
}
