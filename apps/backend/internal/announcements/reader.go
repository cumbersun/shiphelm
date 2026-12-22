// @description Receipt-authorized user projections. Withdrawal redaction is applied before data leaves PostgreSQL.
package announcements

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

func ID(group string) (string, bool) {
	if !strings.HasPrefix(group, "announcement:") {
		return "", false
	}
	id := strings.TrimPrefix(group, "announcement:")
	_, e := uuid.Parse(id)
	return id, e == nil
}
func (s *Store) eligible(ctx context.Context, user string) *gorm.DB {
	return s.DB.WithContext(ctx).Table("console_announcements a").Joins("JOIN console_announcement_recipients r ON r.announcement_id=a.id AND r.user_id=?", user).Joins("JOIN users u ON u.id=r.user_id").Where(availableSQL).Where("a.deleted_at IS NULL AND a.status IN ('published','withdrawn')")
}

const readerColumns = `a.id,a.title,a.type,a.status,a.source_version,a.content_revision,a.published_at,
 CASE WHEN a.status='published' THEN a.summary ELSE '' END AS summary,
 CASE WHEN a.status='published' THEN a.body ELSE '' END AS body`

type Article struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Type            string    `json:"type"`
	Status          string    `json:"status"`
	Summary         string    `json:"summary"`
	Body            string    `json:"body"`
	BannerText      string    `json:"-"`
	SourceVersion   int64     `json:"-"`
	ContentRevision int64     `json:"contentRevision"`
	PublishedAt     time.Time `json:"publishedAt"`
}

func (a Article) Group() notifications.Group {
	v := notifications.Version(a.PublishedAt, 0, a.ID)
	preview := a.Summary
	if a.Status == "withdrawn" {
		preview = "公告已撤回"
	}
	return notifications.Group{ID: "announcement:" + a.ID, Kind: "announcement", AnnouncementID: a.ID, AnnouncementType: a.Type, AnnouncementStatus: a.Status, ContentRevision: a.ContentRevision, Category: "system", ObjectType: "announcement", ObjectID: a.ID, ObjectTitle: a.Title, RootID: a.ID, RootType: "announcement", LatestID: a.ID, LatestType: "announcement", Author: "Codrive 团队", AuthorID: "system:codrive", Preview: preview, At: a.PublishedAt.UnixMilli(), Count: 1, Version: v, UnreadVersion: v}
}
func (s *Store) ReaderDetail(ctx context.Context, user, id string) (Article, error) {
	var a Article
	if _, e := uuid.Parse(id); e != nil {
		return a, problem(404, "NOT_FOUND", "公告不存在")
	}
	e := s.eligible(ctx, user).Select(readerColumns).Where("a.id=?", id).Take(&a).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		e = problem(404, "NOT_FOUND", "公告不存在或无权访问")
	}
	return a, e
}
func (s *Store) Groups(ctx context.Context, user string, targets []notifications.Target, query string, summary bool) ([]notifications.Group, map[string]bool, error) {
	groups := []notifications.Group{}
	matches := map[string]bool{}
	q := s.eligible(ctx, user).Where("a.published_at >= ?", notifications.WindowStart(ctx))
	if targets != nil {
		ids := []string{}
		for _, t := range targets {
			if id, ok := ID(t.ID); ok {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return groups, matches, nil
		}
		q = q.Where("a.id IN ?", ids)
	}
	columns := "a.id,a.title,a.type,a.status,a.source_version,a.content_revision,a.published_at,CASE WHEN a.status='published' THEN a.summary ELSE '' END AS summary"
	type row struct {
		Article
		Matches bool
	}
	rows := []row{}
	if query != "" && !summary {
		q = q.Select(columns+",(a.status='published' AND POSITION(LOWER(?) IN LOWER(a.body))>0) AS matches", query)
	} else {
		q = q.Select(columns)
	}
	if e := q.Order("a.published_at DESC,a.id DESC").Scan(&rows).Error; e != nil {
		return nil, nil, e
	}
	for _, r := range rows {
		g := r.Article.Group()
		groups = append(groups, g)
		if r.Matches {
			matches[g.ID] = true
		}
	}
	return groups, matches, nil
}

type Banner struct {
	ID             string    `json:"id"`
	NotificationID string    `json:"notificationId"`
	Title          string    `json:"title"`
	Type           string    `json:"type"`
	Text           string    `json:"text"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

func (s *Store) Banner(ctx context.Context, user string) (*Banner, error) {
	var b Banner
	e := s.eligible(ctx, user).Where("a.published_at >= ?", notifications.WindowStart(ctx)).Where("a.status='published' AND a.banner_enabled AND a.banner_stopped_at IS NULL AND a.banner_expires_at>? AND r.banner_dismissed_at IS NULL", time.Now()).Select("a.id,a.title,a.type,a.banner_text AS text,a.banner_expires_at AS expires_at").Order("a.published_at DESC,a.id DESC").Take(&b).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	b.NotificationID = "announcement:" + b.ID
	return &b, nil
}
func (s *Store) Dismiss(ctx context.Context, user, id string) error {
	if _, e := s.ReaderDetail(ctx, user, id); e != nil {
		return e
	}
	return s.DB.WithContext(ctx).Exec("UPDATE console_announcement_recipients SET banner_dismissed_at=COALESCE(banner_dismissed_at,?) WHERE announcement_id=? AND user_id=?", time.Now().UTC(), id, user).Error
}
