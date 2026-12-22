package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestListTopicsPreservesStoredSessionOrder(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sql mock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}
		_ = sqlDB.Close()
	})

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	const spaceID = "882b77e3-e87e-47a9-9c1c-fc4c6e3a3aba"
	shareDate := time.Date(2026, time.September, 25, 0, 0, 0, 0, time.UTC)
	topicColumns := []string{
		"id",
		"space_id",
		"title",
		"function_key",
		"share_category",
		"duration_minutes",
		"share_date",
		"status",
		"is_codrive_integrated",
		"is_delivered",
		"needs_follow_up",
		"is_visible",
		"created_by",
		"version",
		"material_url",
		"material_description",
	}
	mock.ExpectQuery(`SELECT .*vibe_share_topics t.*vibe_share_session_items i.*i\.sort_order ASC NULLS LAST.*`).
		WithArgs(spaceID).
		WillReturnRows(sqlmock.NewRows(topicColumns).
			AddRow("topic-2", spaceID, "第二个议题", "FE", "internal_efficiency", 20, shareDate, "submitted", false, false, false, true, "user-1", 1, "", "").
			AddRow("topic-1", spaceID, "第一个议题", "FE", "internal_efficiency", 20, shareDate, "submitted", false, false, false, true, "user-1", 1, "", ""))

	mock.ExpectQuery(`(?is)SELECT .*topic_id.*FROM "vibe_share_topic_users".*WHERE .*topic_id IN \(\$1,\$2\).*ORDER BY.*`).
		WithArgs("topic-2", "topic-1").
		WillReturnRows(sqlmock.NewRows([]string{"topic_id", "user_id", "display_name", "sort_order", "avatar_url"}).
			AddRow("topic-1", "user-1", "第一个分享人", 1, "https://avatar.example/user-1.png").
			AddRow("topic-2", "user-2", "第二个分享人", 1, "https://avatar.example/user-2.png"))
	mock.ExpectQuery(`(?is)SELECT .*topic_id.*FROM "vibe_share_attachments".*WHERE .*topic_id IN \(\$1,\$2\).*`).
		WithArgs("topic-2", "topic-1").
		WillReturnRows(sqlmock.NewRows([]string{"topic_id", "id", "file_name", "content_type", "size_bytes", "upload_status"}).
			AddRow("topic-1", "attachment-1", "first.pdf", "application/pdf", 10, "ready").
			AddRow("topic-2", "attachment-2", "second.pdf", "application/pdf", 20, "ready"))

	logic := NewVibeShareLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	response, err := logic.ListTopics(types.VibeShareTopicQuery{SpaceID: spaceID})
	if err != nil {
		t.Fatalf("ListTopics() error = %v", err)
	}
	if got := []string{response.Items[0].ID, response.Items[1].ID}; got[0] != "topic-2" || got[1] != "topic-1" {
		t.Fatalf("ListTopics() IDs = %v, want [topic-2 topic-1]", got)
	}
	if got := response.Items[0].SpeakerIDs; len(got) != 1 || got[0] != "user-2" {
		t.Fatalf("topic-2 speaker IDs = %v, want [user-2]", got)
	}
	if got := response.Items[1].SpeakerIDs; len(got) != 1 || got[0] != "user-1" {
		t.Fatalf("topic-1 speaker IDs = %v, want [user-1]", got)
	}
	if got := response.Items[0].AttachmentIDs; len(got) != 1 || got[0] != "attachment-2" {
		t.Fatalf("topic-2 attachment IDs = %v, want [attachment-2]", got)
	}
	if got := response.Items[1].AttachmentIDs; len(got) != 1 || got[0] != "attachment-1" {
		t.Fatalf("topic-1 attachment IDs = %v, want [attachment-1]", got)
	}
}

func TestListTopicsMissingSpaceIDDefaultsToWildcard(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sql mock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}
		_ = sqlDB.Close()
	})

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	shareDate := time.Date(2026, time.September, 25, 0, 0, 0, 0, time.UTC)
	topicColumns := []string{
		"id", "space_id", "title", "function_key", "share_category", "duration_minutes",
		"share_date", "status", "is_codrive_integrated", "is_delivered", "needs_follow_up",
		"is_visible", "created_by", "version", "material_url", "material_description",
	}
	mock.ExpectQuery("(?is)SELECT .*vibe_share_topics t.*WHERE .*t\\.status = 'submitted'.*t\\.is_visible = TRUE.*ORDER BY").
		WillReturnRows(sqlmock.NewRows(topicColumns).
			AddRow("topic-global", nil, "全局议题", "AI", "ai_product", 20, shareDate, "submitted", false, true, false, true, "user-1", 1, "", ""))
	mock.ExpectQuery("(?is)SELECT .*topic_id.*FROM .*vibe_share_topic_users.*WHERE .*topic_id IN \\(\\$1\\).*ORDER BY.*").
		WithArgs("topic-global").
		WillReturnRows(sqlmock.NewRows([]string{"topic_id", "user_id", "display_name", "sort_order", "avatar_url"}).
			AddRow("topic-global", "user-1", "全局分享人", 1, ""))
	mock.ExpectQuery("(?is)SELECT .*topic_id.*FROM .*vibe_share_attachments.*WHERE .*topic_id IN \\(\\$1\\).*").
		WithArgs("topic-global").
		WillReturnRows(sqlmock.NewRows([]string{"topic_id", "id", "file_name", "content_type", "size_bytes", "upload_status"}))

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logic := NewVibeShareLogic(ctx, &svc.ServiceContext{DefaultDB: db})
	response, err := logic.ListTopics(types.VibeShareTopicQuery{})
	if err != nil {
		t.Fatalf("ListTopics missing space ID error = %v", err)
	}
	if response.Total != 1 || response.Items[0].SpaceID != "*" {
		t.Fatalf("unexpected missing-space response: %+v", response)
	}
}
func TestListTopicsSearchesTitleOrSpeakerNameCaseInsensitive(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}
		_ = sqlDB.Close()
	})

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	const spaceID = "882b77e3-e87e-47a9-9c1c-fc4c6e3a3aba"
	shareDate := time.Date(2026, time.September, 25, 0, 0, 0, 0, time.UTC)
	topicColumns := []string{
		"id",
		"space_id",
		"title",
		"function_key",
		"share_category",
		"duration_minutes",
		"share_date",
		"status",
		"is_codrive_integrated",
		"is_delivered",
		"needs_follow_up",
		"is_visible",
		"created_by",
		"version",
		"material_url",
		"material_description",
	}
	mock.ExpectQuery("(?is)lower.*t.title.*LIKE.*EXISTS.*vibe_share_topic_users.*lower.*display_name.*LIKE.*ORDER BY").
		WithArgs(spaceID, "%steve%", "%steve%", "%steve%").
		WillReturnRows(sqlmock.NewRows(topicColumns).
			AddRow("topic-1", spaceID, "AI 议题", "FE", "ai_product", 20, shareDate, "submitted", false, false, false, true, "user-1", 1, "", ""))
	mock.ExpectQuery(`(?is)SELECT .*topic_id.*FROM "vibe_share_topic_users".*WHERE .*topic_id IN \(\$1\).*ORDER BY.*`).
		WithArgs("topic-1").
		WillReturnRows(sqlmock.NewRows([]string{"topic_id", "user_id", "display_name", "sort_order", "avatar_url"}).AddRow("topic-1", "user-2", "Steve Smith", 1, "https://avatar.example/steve.png"))
	mock.ExpectQuery(`(?is)SELECT .*topic_id.*FROM "vibe_share_attachments".*WHERE .*topic_id IN \(\$1\).*`).
		WithArgs("topic-1").
		WillReturnRows(sqlmock.NewRows([]string{"topic_id", "id", "file_name", "content_type", "size_bytes", "upload_status"}))

	logic := NewVibeShareLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	response, err := logic.ListTopics(types.VibeShareTopicQuery{SpaceID: spaceID, Keyword: " Steve "})
	if err != nil {
		t.Fatalf("ListTopics() error = %v", err)
	}
	if response.Total != 1 || len(response.Items) != 1 || response.Items[0].Speakers[0].Name != "Steve Smith" || response.Items[0].Speakers[0].AvatarURL != "https://avatar.example/steve.png" {
		t.Fatalf("unexpected response: %+v", response)
	}
}
