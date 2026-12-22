package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestVibeShareStatisticsRatesZeroSafe(t *testing.T) {
	if got := vibeShareRate(0, 0); got != 0 {
		t.Fatalf("zero rate=%v", got)
	}
	if got := vibeShareRate(2, 4); got != 0.5 {
		t.Fatalf("rate=%v", got)
	}
}

func TestVibeShareStatisticsMissingSpaceIDDefaultsToWildcard(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	mock.ExpectQuery("(?is)select .* from vibe_share_topics t .*where .*t\\.status = 'submitted'.*t\\.is_visible = TRUE.*order by t\\.function_key, t\\.title, t\\.id").
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "function_key", "share_date", "status", "is_codrive_integrated", "is_delivered"}).
			AddRow("topic-global", "Global topic", "AI", nil, "submitted", false, true))
	mock.ExpectQuery("(?is)select .* from \"vibe_share_topic_users\" .*where topic_id in \\(\\$1\\).*order by topic_id, sort_order").
		WithArgs("topic-global").
		WillReturnRows(sqlmock.NewRows([]string{"topic_id", "user_id", "sort_order"}).AddRow("topic-global", "user-1", 0))

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logic := NewVibeShareLogic(ctx, &svc.ServiceContext{DefaultDB: db})

	got, err := logic.Statistics(types.VibeShareStatisticsQuery{})
	if err != nil {
		t.Fatalf("statistics wildcard: %v", err)
	}
	if got.Metrics.Submitted != 1 || len(got.Details) != 1 {
		t.Fatalf("wildcard statistics=%+v, want one topic", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}
func TestVibeShareStatisticsBatchesTopicSpeakers(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	spaceID := "space-1"
	topic1 := "topic-1"
	topic2 := "topic-2"
	mock.ExpectQuery("(?is)select .* from vibe_share_topics t .*where .*t\\.status = 'submitted'.*t\\.is_visible = TRUE.*t\\.space_id = \\$1.*order by t\\.function_key, t\\.title, t\\.id").
		WithArgs(spaceID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "function_key", "share_date", "status", "is_codrive_integrated", "is_delivered"}).
			AddRow(topic1, "Topic 1", "AI", nil, "submitted", false, true).
			AddRow(topic2, "Topic 2", "BE", nil, "submitted", true, false))
	mock.ExpectQuery("(?is)select .* from \"vibe_share_topic_users\" .*where topic_id in \\(\\$1,\\$2\\).*order by topic_id, sort_order").
		WithArgs(topic1, topic2).
		WillReturnRows(sqlmock.NewRows([]string{"topic_id", "user_id", "sort_order"}).
			AddRow(topic1, "user-1", 0).
			AddRow(topic2, "user-2", 0).
			AddRow(topic1, "user-3", 1))

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := NewVibeShareLogic(ctx, &svc.ServiceContext{DefaultDB: db})

	got, err := logic.Statistics(types.VibeShareStatisticsQuery{SpaceID: spaceID})
	if err != nil {
		t.Fatalf("statistics: %v", err)
	}
	if len(got.Details) != 2 {
		t.Fatalf("details=%d, want 2", len(got.Details))
	}
	if got.Details[0].Topic != "Topic 1" || len(got.Details[0].Speakers) != 2 || got.Details[0].Speakers[1] != "user-3" {
		t.Fatalf("topic 1 details=%+v", got.Details[0])
	}
	if got.Details[1].Topic != "Topic 2" || len(got.Details[1].Speakers) != 1 || got.Details[1].Speakers[0] != "user-2" {
		t.Fatalf("topic 2 details=%+v", got.Details[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}
