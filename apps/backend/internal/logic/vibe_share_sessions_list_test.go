package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestListSessionsNumbersOnlyDatesWithVisibleTopics(t *testing.T) {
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
	mock.ExpectQuery(`(?is)WITH session_topics.*t\.status = 'submitted' AND t\.is_visible = TRUE.*topic_metrics.*speaker_metrics.*SELECT s\.id.*topic_count.*speaker_count.*total_minutes.*FROM vibe_share_sessions s.*ORDER BY`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id",
			"space_id",
			"share_date",
			"status",
			"archive_status",
			"session_no",
			"meeting_video_name",
			"meeting_video_url",
			"topic_count",
			"speaker_count",
			"total_minutes",
		}).
			AddRow("session-1", nil, "2026-10-01", "upcoming", "active", 1, "本期会议视频", "", 4, 3, 95).
			// Changing dates or hiding the final topic leaves this stored session empty.
			AddRow("session-2", nil, "2026-09-24", "upcoming", "active", 2, "本期会议视频", "", 0, 0, 0).
			AddRow("session-3", nil, "2026-09-17", "upcoming", "active", 3, "本期会议视频", "", 1, 1, 20))

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{spaceID},
	})
	logic := NewVibeShareLogic(ctx, &svc.ServiceContext{DefaultDB: db})

	sessions, err := logic.ListSessions(spaceID)
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("ListSessions() returned %d sessions, want 2", len(sessions))
	}
	if sessions[0].SpaceID != "*" || sessions[1].SpaceID != "*" {
		t.Fatalf("session spaceIds=%q/%q, want wildcard", sessions[0].SpaceID, sessions[1].SpaceID)
	}
	if got := sessions[0]; got.TopicCount != 4 || got.SpeakerCount != 3 || got.TotalMinutes != 95 {
		t.Fatalf("session summary = topic=%d speaker=%d minutes=%d, want 4/3/95", got.TopicCount, got.SpeakerCount, got.TotalMinutes)
	}
	if sessions[0].ID != "session-1" || sessions[0].SessionNo != 2 || sessions[1].ID != "session-3" || sessions[1].SessionNo != 1 {
		t.Fatalf("sessions=%+v, want only nonempty sessions numbered 2 and 1", sessions)
	}

	payload, err := json.Marshal(sessions)
	if err != nil {
		t.Fatalf("marshal sessions: %v", err)
	}
	if strings.Contains(string(payload), `"items"`) {
		t.Fatalf("session list must omit items, got %s", payload)
	}
}

func TestVisibleSessionNumberCountsOnlyEarlierNonemptyDates(t *testing.T) {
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
	mock.ExpectQuery(`(?is)SELECT COUNT\(\*\).*FROM vibe_share_sessions s.*s\.share_date < .*EXISTS.*JOIN vibe_share_topics t.*t\.status = 'submitted' AND t\.is_visible = TRUE`).
		WithArgs("2026-10-01", "2026-10-01", 1).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))

	got, err := visibleSessionNumber(db, "2026-10-01", 1)
	if err != nil || got != 2 {
		t.Fatalf("visibleSessionNumber() = %d, %v; want 2", got, err)
	}
}

func TestListSessionsMissingSpaceIDDefaultsToWildcard(t *testing.T) {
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

	mock.ExpectQuery("(?is)WITH session_topics.*FROM vibe_share_sessions s.*ORDER BY").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "space_id", "share_date", "status", "archive_status", "session_no",
			"meeting_video_name", "meeting_video_url", "topic_count", "speaker_count", "total_minutes",
		}).AddRow("session-global", nil, "2026-09-24", "upcoming", "active", 1, "本期会议视频", "", 1, 1, 20))

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logic := NewVibeShareLogic(ctx, &svc.ServiceContext{DefaultDB: db})

	sessions, err := logic.ListSessions("")
	if err != nil {
		t.Fatalf("ListSessions wildcard error = %v", err)
	}
	if len(sessions) != 1 || sessions[0].SpaceID != "*" {
		t.Fatalf("wildcard sessions=%+v, want global session", sessions)
	}
}
