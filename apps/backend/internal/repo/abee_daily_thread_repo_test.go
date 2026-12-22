package repo

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeDailyThreadRepositoryRemembersAndListsThreadIDs(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailyThreadRepository(db)
	for _, threadID := range []string{"omt_a", "omt_b"} {
		mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_threads.*ON CONFLICT .* DO NOTHING`).
			WithArgs("test", "app-1", "oc_chat", threadID).
			WillReturnResult(sqlmock.NewResult(0, 1))
	}
	if err := store.Remember(context.Background(), "test", "app-1", "oc_chat", []string{"omt_b", " omt_a ", "omt_b", ""}); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)SELECT thread_id FROM lark_abee_daily_threads.*environment = \$1.*app_id = \$2.*chat_id = \$3.*ORDER BY thread_id`).
		WithArgs("test", "app-1", "oc_chat").
		WillReturnRows(sqlmock.NewRows([]string{"thread_id"}).AddRow("omt_a").AddRow("omt_b"))
	ids, err := store.KnownThreadIDs(context.Background(), "test", "app-1", "oc_chat")
	if err != nil || len(ids) != 2 || ids[0] != "omt_a" || ids[1] != "omt_b" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyThreadRepositoryListsOnlyActiveAutoRequirementChats(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailyThreadRepository(db)
	mock.ExpectQuery(`(?s)SELECT DISTINCT BTRIM\(chat_id\).*FROM lark_chat_bindings.*object_type = 'requirement'.*bind_source = 'auto'.*deleted_at IS NULL.*ORDER BY chat_id`).
		WillReturnRows(sqlmock.NewRows([]string{"chat_id"}).AddRow("oc_1").AddRow("oc_2"))
	got, err := store.EligibleAutoChats(context.Background())
	if err != nil || len(got) != 2 || got[0] != "oc_1" || got[1] != "oc_2" {
		t.Fatalf("chats=%v err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyThreadRepositoryListsOnlyFormalTestChat(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)SELECT DISTINCT BTRIM\(chat_id\).*FROM lark_chat_bindings.*chat_id = \$1.*ORDER BY chat_id`).
		WithArgs("oc_target").WillReturnRows(sqlmock.NewRows([]string{"chat_id"}).AddRow("oc_target"))
	got, err := NewAbeeDailyThreadRepositoryForChat(db, "oc_target").EligibleAutoChats(context.Background())
	if err != nil || len(got) != 1 || got[0] != "oc_target" {
		t.Fatalf("scoped chats=%v err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyThreadBackfillSkipsExpiredOneClickGroups(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailyThreadRepositoryForChat(db, "", 3)
	mock.ExpectQuery(`(?s)SELECT DISTINCT BTRIM\(chat_id\).*bind_source = 'auto'.*MIN\(old.created_at\).*make_interval\(months => \$1\) >= now\(\).*ORDER BY chat_id`).
		WithArgs(3).WillReturnRows(sqlmock.NewRows([]string{"chat_id"}).AddRow("oc_recent"))
	chats, err := store.EligibleAutoChats(context.Background())
	if err != nil || len(chats) != 1 || chats[0] != "oc_recent" {
		t.Fatalf("eligible chats=%v err=%v", chats, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyThreadIndexStoresOnlyScopedMetadata(t *testing.T) {
	sql, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_threads.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(sql)
	for _, column := range []string{"environment", "app_id", "chat_id", "thread_id"} {
		if !strings.Contains(text, column) {
			t.Fatalf("missing scope column %s", column)
		}
	}
	for _, forbidden := range []string{"message_body", "app_secret", "access_token", "raw_content"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("thread index must not persist %s", forbidden)
		}
	}
}

func TestAbeeDailyThreadRepositoryRequiresContiguousCoverage(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailyThreadRepository(db)
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, time.FixedZone("UTC+08", 8*3600))
	mock.ExpectQuery(`(?s)SELECT EXISTS.*lark_abee_daily_thread_coverage.*covered_until >= \$4.*date_trunc\('day', MIN\(b.created_at\) AT TIME ZONE 'Asia/Shanghai'\).*bind_source = 'auto'`).
		WithArgs("test", "app-1", "oc_chat", start.UTC(), "oc_chat").
		WillReturnRows(sqlmock.NewRows([]string{"ready"}).AddRow(true))
	ready, err := store.CoverageReady(context.Background(), "test", "app-1", "oc_chat", start)
	if err != nil || !ready {
		t.Fatalf("ready=%v err=%v", ready, err)
	}
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_thread_coverage.*ON CONFLICT.*covered_from <= .*covered_until`).
		WithArgs("test", "app-1", "oc_chat", start.UTC(), start.Add(24*time.Hour).UTC()).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if err := store.MarkCovered(context.Background(), "test", "app-1", "oc_chat", start, start.Add(24*time.Hour)); err == nil {
		t.Fatal("noncontiguous coverage must be rejected")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyThreadRepositoryBackfillCursorUsesEarliestAutoBindingDay(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailyThreadRepository(db)
	start := time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT CASE.*covered_from <= .*first_day_start.*covered_until.*date_trunc\('day', MIN\(created_at\) AT TIME ZONE 'Asia/Shanghai'\).*bind_source = 'auto'`).
		WithArgs("test", "app-1", "oc_chat", "oc_chat").
		WillReturnRows(sqlmock.NewRows([]string{"cursor"}).AddRow(start))
	cursor, err := store.BackfillCursor(context.Background(), "test", "app-1", "oc_chat")
	if err != nil || !cursor.Equal(start) {
		t.Fatalf("cursor=%v err=%v", cursor, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyThreadRepositoryReadsRecallEventsForFrozenWindow(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, time.FixedZone("UTC+08", 8*3600))
	mock.ExpectQuery(`(?s)SELECT message_id FROM lark_abee_daily_message_events.*event_type = 'recalled'.*event_at >= \$4 AND event_at < \$5`).
		WithArgs("test", "app-1", "oc_group", start.UTC(), start.Add(24*time.Hour).UTC()).
		WillReturnRows(sqlmock.NewRows([]string{"message_id"}).AddRow("om_recalled"))
	ids, err := NewAbeeDailyThreadRepository(db).RecalledMessageIDs(context.Background(), "test", "app-1", "oc_group", start, start.Add(24*time.Hour))
	if err != nil || len(ids) != 1 || ids[0] != "om_recalled" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyWindowMessageIDsScopeAndHalfOpenInterval(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 10, 12, 13, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	end := start.Add(5 * time.Minute)
	mock.ExpectQuery(`SELECT message_id FROM lark_abee_daily_message_index WHERE environment = \$1 AND app_id = \$2 AND chat_id = \$3 AND created_at >= \$4 AND created_at < \$5 ORDER BY created_at, message_id`).WithArgs("test", "app", "chat", start.UTC(), end.UTC()).WillReturnRows(sqlmock.NewRows([]string{"message_id"}).AddRow("old-topic-new-reply"))
	ids, err := NewAbeeDailyThreadRepository(db).WindowMessageIDs(context.Background(), "test", "app", "chat", start, end)
	if err != nil || len(ids) != 1 || ids[0] != "old-topic-new-reply" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
