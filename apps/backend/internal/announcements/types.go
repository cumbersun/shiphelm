// Package announcements owns publication content and frozen audiences; personal reading state stays in notifications.
package announcements

import (
	"gateai_aicp/apps/backend/internal/console"
	"gorm.io/gorm"
	"time"
)

type Store struct{ DB *gorm.DB }
type Content struct {
	Title           string     `json:"title"`
	Type            string     `json:"type"`
	Summary         string     `json:"summary"`
	Body            string     `json:"body"`
	AudienceMode    string     `json:"audienceMode"`
	RecipientIDs    []string   `json:"recipientIds" gorm:"serializer:json;type:jsonb"`
	BannerEnabled   bool       `json:"bannerEnabled"`
	BannerText      string     `json:"bannerText"`
	BannerExpiresAt *time.Time `json:"bannerExpiresAt"`
}
type Announcement struct {
	ID                    string `json:"id" gorm:"primaryKey"`
	Content               `gorm:"embedded"`
	Status                string `json:"status"`
	Version               int64  `json:"version"`
	SourceVersion         int64  `json:"sourceVersion"`
	ContentRevision       int64  `json:"contentRevision"`
	RecipientCount        int    `json:"recipientCount"`
	console.RecordAuthors `gorm:"embedded"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
	PublishedAt           *time.Time `json:"publishedAt"`
	BannerStoppedAt       *time.Time `json:"bannerStoppedAt"`
	WithdrawnAt           *time.Time `json:"withdrawnAt"`
	DeletedAt             *time.Time `json:"-"`
}

func (Announcement) TableName() string { return "console_announcements" }

type Mutation struct {
	Content
	ExpectedVersion int64  `json:"expectedVersion"`
	OperationID     string `json:"operationId"`
	PreviewToken    string `json:"previewToken"`
}
type Preview struct {
	Token          string    `json:"token" gorm:"primaryKey"`
	ActorID        string    `json:"-"`
	AnnouncementID string    `json:"announcementId"`
	Version        int64     `json:"version"`
	Content        Content   `json:"content" gorm:"serializer:json;type:jsonb"`
	RecipientIDs   []string  `json:"-" gorm:"serializer:json;type:jsonb"`
	RecipientCount int       `json:"recipientCount"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

func (Preview) TableName() string { return "console_announcement_publish_previews" }
func problem(status int, reason, message string) error {
	return &console.Error{Status: status, Reason: reason, Message: message}
}
