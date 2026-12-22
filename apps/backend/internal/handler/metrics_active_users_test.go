package handler

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestMetricsActiveUsersUnavailableAndQueryErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "missing operation stores"},
		{name: "database errors are not zero users", err: errors.New("database unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			q := mock.ExpectQuery("(?s)SELECT.*request_events_available.*nexus_outbox_available.*activity_outbox_available")
			if tc.err != nil {
				q.WillReturnError(tc.err)
			} else {
				q.WillReturnRows(sqlmock.NewRows([]string{"request_events_available", "nexus_outbox_available", "activity_outbox_available"}).AddRow(false, false, false))
			}
			count, available, note, err := countMetricsActiveUsers(context.Background(), &svc.ServiceContext{DefaultDB: db}, metricsFilter{})
			if !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
			if count != 0 || available || (tc.err == nil && !strings.Contains(note, "未配置")) {
				t.Fatalf("count=%d available=%v note=%q", count, available, note)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMetricsActiveUsersAggregateErrorIsNotReportedAsZero(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("(?s)SELECT.*request_events_available.*nexus_outbox_available.*activity_outbox_available").
		WillReturnRows(sqlmock.NewRows([]string{"request_events_available", "nexus_outbox_available", "activity_outbox_available"}).AddRow(true, false, false))
	wantErr := errors.New("operation query failed")
	mock.ExpectQuery("(?s)with recorded_actions.*count\\(distinct a.actor_id\\)").
		WithArgs(metricsExcludedTestSpaceID).WillReturnError(wantErr)
	count, available, _, err := countMetricsActiveUsers(context.Background(), &svc.ServiceContext{DefaultDB: db}, metricsFilter{})
	if count != 0 || available || !errors.Is(err, wantErr) {
		t.Fatalf("count=%d available=%v err=%v", count, available, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMetricsActiveUsersQueryHasNoLiteralQuestionMark(t *testing.T) {
	query, _ := metricsActiveUsersQuery(metricsFilter{SpaceID: "space-1"}, metricsActiveUserSources{
		RequestEventsAvailable: true,
		NexusOutboxAvailable:   true,
	})
	if strings.Contains(query, "?") {
		t.Fatal("GORM treats literal question marks in SQL expressions as argument placeholders")
	}
}

func TestMetricsActiveUsersPostgres(t *testing.T) {
	dsn := os.Getenv("METRICS_TEST_DSN")
	if dsn == "" {
		t.Skip("set METRICS_TEST_DSN for PostgreSQL integration tests")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	tx := db.Begin()
	defer tx.Rollback()
	for _, query := range []string{
		`create temp table request_events (id bigint, user_id uuid, method text, path text, request_body jsonb, response_body jsonb, status text, status_code int, completed_at timestamptz)`,
		`create temp table nexus_outbox (request_event_id bigint, object_type text, object_id text, aggregate_type text, aggregate_id text, payload jsonb, lane text)`,
		`create temp table activity_outbox (event_payload jsonb, created_at timestamptz)`,
		`create temp table requirements (id uuid, project_id uuid, lead_business_id uuid)`,
		`create temp table projects (id uuid, space_id uuid, lead_business_id uuid)`,
		`create temp table requirement_nodes (id uuid, requirement_id uuid)`,
		`create temp table work_items (id uuid, requirement_id uuid)`,
		`create temp table requirement_tasks (id uuid, requirement_id uuid)`,
		`create temp table bugs (id uuid, requirement_id uuid, project_id uuid, space_id uuid, primary_business_id uuid)`,
		`create temp table business (id uuid, parent_id uuid, deleted_at timestamptz)`,
		`create temp table space_business (space_id uuid, business_id uuid, deleted_at timestamptz)`,
		`insert into business values ('00000000-0000-0000-0000-000000000101', null, null), ('00000000-0000-0000-0000-000000000102', '00000000-0000-0000-0000-000000000101', null)`,
		`insert into projects values ('00000000-0000-0000-0000-000000000201','00000000-0000-0000-0000-000000000301', '00000000-0000-0000-0000-000000000102'), ('00000000-0000-0000-0000-000000000202','96db050c-e893-4e76-89d2-41554ed2da69',null)`,
		`insert into requirements values ('00000000-0000-0000-0000-000000000401','00000000-0000-0000-0000-000000000201',null), ('00000000-0000-0000-0000-000000000402','00000000-0000-0000-0000-000000000202',null)`,
		`insert into work_items values ('00000000-0000-0000-0000-000000000501','00000000-0000-0000-0000-000000000401')`,
		`insert into requirement_nodes values ('00000000-0000-0000-0000-000000000601','00000000-0000-0000-0000-000000000401')`,
	} {
		if err := tx.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	uuid := func(n string) string { return "00000000-0000-0000-0000-000000000" + n }
	addRequest := func(id int, user, method, path, at string, status int, body string) {
		t.Helper()
		if err := tx.Exec(`insert into request_events values (?,nullif(?,'')::uuid,?,?,?::jsonb,'{}'::jsonb,?, ?,?::timestamptz)`, id, user, method, path, body, func() string {
			if status >= 200 && status < 300 {
				return "completed"
			}
			return "failed"
		}(), status, at).Error; err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/requirements/" + uuid("401")
	addRequest(1, uuid("001"), "PATCH", path, "2026-09-01T00:00:00+08:00", 200, `{}`)
	addRequest(2, uuid("001"), "POST", path+"/cards/design/complete", "2026-09-15T10:00:00+08:00", 200, `{}`)
	// This comment editor differs from the original author. Only request user_id is the actor.
	addRequest(3, uuid("002"), "PATCH", "/api/activity/comments/comment-id", "2026-09-30T23:59:59+08:00", 200, `{}`)
	if err := tx.Exec(`insert into nexus_outbox values (3,'activity_comment','comment-id','activity_comment','comment-id',?::jsonb,'default')`, `{"scope":{"requirementId":"`+uuid("401")+`"},"payload":{"objectType":"requirement","objectId":"`+uuid("401")+`","actorUserId":"`+uuid("099")+`","updatedBy":"`+uuid("098")+`"}}`).Error; err != nil {
		t.Fatal(err)
	}
	// A successful global action without a downstream domain event still counts.
	addRequest(4, uuid("003"), "POST", "/api/skill-favorites", "2026-09-15T10:00:00+08:00", 200, `{}`)
	// Failed, unauthenticated, read-only and login requests must not count.
	addRequest(5, uuid("004"), "PATCH", path, "2026-09-15T10:00:00+08:00", 500, `{}`)
	addRequest(6, "", "PATCH", path, "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(7, uuid("005"), "POST", "/api/agent/requirements:search", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(8, uuid("006"), "POST", "/api/auth/login/sso", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(9, uuid("007"), "POST", "/api/query/search", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(10, uuid("008"), "POST", "/api/workbench/work-items/query", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(11, uuid("009"), "POST", "/api/agent/context/v2/read", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(12, uuid("010"), "GET", path, "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(13, uuid("011"), "PATCH", path, "2026-10-01T00:00:00+08:00", 200, `{}`)
	addRequest(14, uuid("012"), "PATCH", "/api/requirements/"+uuid("402"), "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(15, uuid("015"), "POST", "/api/query", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(16, uuid("016"), "POST", "/api/query/batch", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(17, uuid("017"), "POST", "/api/workbench/board/query", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(19, uuid("019"), "POST", "/api/abee/limen/threads/search", "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(20, uuid("020"), "PATCH", "/api/requirement-nodes/"+uuid("601")+"/members", "2026-09-15T10:00:00+08:00", 200, `{}`)
	for _, query := range []string{
		`insert into business values ('00000000-0000-0000-0000-000000000103',null,null), ('00000000-0000-0000-0000-000000000104','00000000-0000-0000-0000-000000000103',null)`,
		`insert into space_business values ('96db050c-e893-4e76-89d2-41554ed2da69','00000000-0000-0000-0000-000000000103',null)`,
		`insert into projects values ('00000000-0000-0000-0000-000000000203','00000000-0000-0000-0000-000000000301','00000000-0000-0000-0000-000000000104')`,
		`insert into requirements values ('00000000-0000-0000-0000-000000000403','00000000-0000-0000-0000-000000000203',null)`,
	} {
		if err := tx.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	addRequest(18, uuid("018"), "PATCH", "/api/requirements/"+uuid("403"), "2026-09-15T10:00:00+08:00", 200, `{}`)
	// Activity outbox task events refer to human work items, not Agent tasks.
	for _, actorType := range []string{"user", "system"} {
		actorID := uuid("013")
		if actorType == "system" {
			actorID = uuid("014")
		}
		payload := `{"objectType":"task","objectId":"` + uuid("501") + `","actor":{"type":"` + actorType + `","userId":"` + actorID + `"},"source":"web","occurredAt":"2026-09-15T02:00:00Z"}`
		if err := tx.Exec(`insert into activity_outbox values (?::jsonb,'2026-10-07')`, payload).Error; err != nil {
			t.Fatal(err)
		}
	}
	// The same person's HTTP mutation and durable event count only once.
	if err := tx.Exec(`insert into activity_outbox values (?::jsonb,'2026-09-15')`, `{"objectType":"requirement","objectId":"`+uuid("401")+`","actor":{"type":"user","userId":"`+uuid("001")+`"},"source":"mcp","occurredAt":"2026-09-15T02:00:00Z"}`).Error; err != nil {
		t.Fatal(err)
	}
	from, _ := parseMetricsTime("2026-09-01", false)
	to, _ := parseMetricsTime("2026-09-30", true)
	filter := metricsFilter{From: &from, To: &to, RequirementStatus: "completed", ExcludeDeliveryOutliers: true}
	for _, tc := range []struct {
		name   string
		filter metricsFilter
		want   int64
	}{
		{"global users are deduplicated across action stores", filter, 5},
		{"space follows action ownership", func() metricsFilter { f := filter; f.SpaceID = uuid("301"); return f }(), 4},
		{"parent business includes child ownership", func() metricsFilter { f := filter; f.BusinessID = uuid("101"); return f }(), 4},
		{"child business", func() metricsFilter { f := filter; f.BusinessID = uuid("102"); return f }(), 4},
		{"project ownership", func() metricsFilter { f := filter; f.ProjectID = uuid("201"); return f }(), 4},
		{"test space is always excluded", func() metricsFilter { f := filter; f.SpaceID = metricsExcludedTestSpaceID; return f }(), 0},
		{"status and delivery outlier switches are irrelevant", func() metricsFilter {
			f := filter
			f.RequirementStatus = "all"
			f.ExcludeDeliveryOutliers = false
			return f
		}(), 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count, available, note, err := countMetricsActiveUsers(context.Background(), &svc.ServiceContext{DefaultDB: tx}, tc.filter)
			if err != nil || !available || count != tc.want {
				t.Fatalf("count=%d available=%v note=%q error=%v, want %d", count, available, note, err, tc.want)
			}
			if !strings.Contains(note, "历史") || !strings.Contains(note, "未启用") {
				t.Fatalf("missing coverage/capture configuration note: %q", note)
			}
		})
	}
	// The action source does not depend on the downstream consumer being configured.
	tx.Exec(`savepoint without_nexus`)
	if err := tx.Exec(`drop table nexus_outbox`).Error; err != nil {
		t.Fatal(err)
	}
	count, available, _, err := countMetricsActiveUsers(context.Background(), &svc.ServiceContext{DefaultDB: tx}, filter)
	if err != nil || count != 5 || !available {
		t.Fatalf("without Nexus: count=%d available=%v err=%v", count, available, err)
	}
	addRequest(21, uuid("021"), "PATCH", "/api/agent/projects/"+uuid("201"), "2026-09-15T10:00:00+08:00", 200, `{}`)
	addRequest(22, uuid("022"), "POST", "/api/agent/requirements/"+uuid("401")+"/stages:advance", "2026-09-15T10:00:00+08:00", 200, `{}`)
	for _, scopedFilter := range []metricsFilter{
		func() metricsFilter { f := filter; f.SpaceID = uuid("301"); return f }(),
		func() metricsFilter { f := filter; f.ProjectID = uuid("201"); return f }(),
		func() metricsFilter { f := filter; f.BusinessID = uuid("101"); return f }(),
	} {
		count, available, _, err := countMetricsActiveUsers(context.Background(), &svc.ServiceContext{DefaultDB: tx}, scopedFilter)
		if err != nil || !available || count != 5 {
			t.Fatalf("Agent ownership without Nexus: count=%d available=%v err=%v, want 5", count, available, err)
		}
	}
	tx.Exec(`rollback to savepoint without_nexus`)
	if err := tx.Exec(`alter table request_events drop column user_id`).Error; err != nil {
		t.Fatal(err)
	}
	count, available, note, err := countMetricsActiveUsers(context.Background(), &svc.ServiceContext{DefaultDB: tx}, filter)
	if err != nil || count != 2 || !available || !strings.Contains(note, "仅统计用户动态事件") {
		t.Fatalf("outbox only: count=%d available=%v note=%q err=%v", count, available, note, err)
	}
	// Availability depends on the actual source schema, independently of Mongo.
	if err := tx.Exec(`drop table activity_outbox`).Error; err != nil {
		t.Fatal(err)
	}
	count, available, note, err = countMetricsActiveUsers(context.Background(), &svc.ServiceContext{DefaultDB: tx}, metricsFilter{})
	if err != nil || count != 0 || available || !strings.Contains(note, "未配置") {
		t.Fatalf("missing actor column: count=%d available=%v note=%q err=%v", count, available, note, err)
	}
}

func TestMetricsActiveUsersInvalidContext(t *testing.T) {
	_, available, _, err := countMetricsActiveUsers(context.Background(), nil, metricsFilter{})
	if err == nil || available {
		t.Fatal("missing service database must be an error")
	}
}
