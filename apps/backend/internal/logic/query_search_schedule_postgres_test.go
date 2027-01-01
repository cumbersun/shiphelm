package logic

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestScheduleSearchPostgresPublicSchemaContract 在真实 PG16 公开 UUID schema 上回归资源日历 schedule 查询：
// 1. 空空间查询不触发 uuid = text (SQLSTATE 42883) 并返回空 people 列表；
// 2. 指定空间、日期区间、经办人、关键词和任务范围过滤准确，返回已排期需求、未排期需求及未关闭 Bug；
// 3. 软删工作项/需求/项目以及其他空间数据不可见；
// 4. 单空间 (SpaceID) 与多空间 (SpaceIDs) 共用一致的空间谓词路径，无权空间与空空间按权限边界拒绝。
func TestScheduleSearchPostgresPublicSchemaContract(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("QUERY_VIEWS_TEST_DSN"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("SHIPHELM_TEST_PG_DSN"))
	}
	if dsn == "" {
		t.Skip("requires isolated test PostgreSQL (set QUERY_VIEWS_TEST_DSN or SHIPHELM_TEST_PG_DSN)")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()

	var database string
	if err := db.Raw("SELECT current_database()").Scan(&database).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(database, "_test") {
		t.Fatalf("refusing non-test database %q", database)
	}

	schema := "sched_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)

	// 按公开迁移脚本 (V001 / 011 / 012 / 015) 的真实 UUID 列类型建表。
	must(db.Exec(`
CREATE TABLE users (
	id uuid PRIMARY KEY,
	user_key varchar(64) NOT NULL,
	username varchar(64) NOT NULL,
	avatar_url text DEFAULT '',
	department varchar(128) DEFAULT '',
	deleted_at timestamptz
);
CREATE TABLE projects (
	id uuid PRIMARY KEY,
	space_id uuid NOT NULL,
	name varchar(128) NOT NULL,
	deleted_at timestamptz
);
CREATE TABLE requirements (
	id uuid PRIMARY KEY,
	project_id uuid REFERENCES projects (id),
	template_id uuid,
	current_visible_node_id uuid,
	title varchar(256) NOT NULL,
	status varchar(16) NOT NULL DEFAULT 'ACTIVE',
	created_at timestamptz NOT NULL DEFAULT now(),
	deleted_at timestamptz
);
CREATE TABLE requirement_phases (
	id uuid PRIMARY KEY,
	requirement_id uuid NOT NULL,
	phase_code varchar(32) NOT NULL,
	deleted_at timestamptz
);
CREATE TABLE requirement_nodes (
	id uuid PRIMARY KEY,
	requirement_id uuid NOT NULL,
	requirement_phase_id uuid NOT NULL,
	node_code varchar(16) NOT NULL,
	title varchar(128) NOT NULL,
	deleted_at timestamptz
);
CREATE TABLE requirement_template_phases (
	id uuid PRIMARY KEY,
	template_id uuid NOT NULL,
	phase_code varchar(32) NOT NULL,
	deleted_at timestamptz
);
CREATE TABLE requirement_template_nodes (
	id uuid PRIMARY KEY,
	template_phase_id uuid NOT NULL,
	node_code varchar(16) NOT NULL,
	status_text varchar(64) NOT NULL DEFAULT '',
	deleted_at timestamptz
);
CREATE TABLE work_items (
	id uuid PRIMARY KEY,
	requirement_id uuid REFERENCES requirements (id),
	requirement_node_id uuid REFERENCES requirement_nodes (id),
	work_item_type varchar(32) NOT NULL DEFAULT 'task',
	title varchar(256) NOT NULL,
	assignee_user_id uuid REFERENCES users (id),
	status varchar(32) NOT NULL DEFAULT 'pending',
	planned_start_at timestamptz,
	planned_end_at timestamptz,
	estimate_days varchar(32),
	created_at timestamptz NOT NULL DEFAULT now(),
	deleted_at timestamptz
);
CREATE TABLE bugs (
	id uuid PRIMARY KEY,
	title varchar(512) NOT NULL,
	status varchar(32) NOT NULL DEFAULT 'NEW',
	requirement_id uuid REFERENCES requirements (id),
	discoverer_id uuid REFERENCES users (id),
	assignee_user_id uuid REFERENCES users (id),
	deleted_at timestamptz
);
CREATE TABLE bug_work_items (
	bug_id uuid NOT NULL REFERENCES bugs (id),
	work_item_id uuid NOT NULL REFERENCES work_items (id),
	PRIMARY KEY (bug_id, work_item_id)
);
CREATE TABLE missions (
	id uuid PRIMARY KEY,
	mission_no varchar(64) NOT NULL,
	space_id uuid NOT NULL,
	title varchar(256) NOT NULL,
	priority varchar(16) NOT NULL DEFAULT 'P2',
	status varchar(32) NOT NULL DEFAULT 'in_progress',
	planned_start_at timestamptz,
	planned_end_at timestamptz,
	deleted_at timestamptz
);
CREATE TABLE mission_members (
	id uuid PRIMARY KEY,
	mission_id uuid NOT NULL REFERENCES missions (id),
	user_id uuid NOT NULL REFERENCES users (id),
	member_type varchar(32) NOT NULL DEFAULT 'OWNER',
	deleted_at timestamptz
);
`).Error)

	emptySpaceID := uuid.NewString()
	activeSpaceID := uuid.NewString()
	otherSpaceID := uuid.NewString()
	unauthorizedSpaceID := uuid.NewString()

	userAliceID := uuid.NewString()
	userBobID := uuid.NewString()
	userReporterID := uuid.NewString()

	projActiveID := uuid.NewString()
	projDeletedID := uuid.NewString()
	projOtherSpaceID := uuid.NewString()

	reqActiveID := uuid.NewString()
	reqDeletedID := uuid.NewString()
	reqInDeletedProjID := uuid.NewString()
	reqOtherSpaceID := uuid.NewString()

	wiScheduledID := uuid.NewString()
	wiOutOfRangeID := uuid.NewString()
	wiUnscheduledID := uuid.NewString()
	wiSoftDeletedID := uuid.NewString()
	wiDeletedReqID := uuid.NewString()
	wiDeletedProjID := uuid.NewString()
	wiOtherSpaceID := uuid.NewString()
	wiBobID := uuid.NewString()

	bugOpenID := uuid.NewString()
	bugClosedID := uuid.NewString()

	must(db.Exec(
		`INSERT INTO users(id, user_key, username, department) VALUES (?, 'alice', 'Alice', 'Eng'), (?, 'bob', 'Bob', 'Eng'), (?, 'reporter', 'Reporter', 'QA')`,
		userAliceID, userBobID, userReporterID,
	).Error)
	must(db.Exec(
		`INSERT INTO projects(id, space_id, name, deleted_at) VALUES (?, ?, 'Active Project', NULL), (?, ?, 'Deleted Project', now()), (?, ?, 'Other Space Project', NULL)`,
		projActiveID, activeSpaceID,
		projDeletedID, activeSpaceID,
		projOtherSpaceID, otherSpaceID,
	).Error)
	must(db.Exec(
		`INSERT INTO requirements(id, project_id, title, status, created_at, deleted_at) VALUES
			(?, ?, '活跃排期需求', 'ACTIVE', '2026-09-15T08:00:00Z', NULL),
			(?, ?, '已软删需求', 'ACTIVE', '2026-09-15T08:00:00Z', now()),
			(?, ?, '已删项目需求', 'ACTIVE', '2026-09-15T08:00:00Z', NULL),
			(?, ?, '他空间需求', 'ACTIVE', '2026-09-15T08:00:00Z', NULL)`,
		reqActiveID, projActiveID,
		reqDeletedID, projActiveID,
		reqInDeletedProjID, projDeletedID,
		reqOtherSpaceID, projOtherSpaceID,
	).Error)
	must(db.Exec(
		`INSERT INTO work_items(id, requirement_id, work_item_type, title, assignee_user_id, status, planned_start_at, planned_end_at, estimate_days, deleted_at) VALUES
			(?, ?, 'task', 'Alice 已排期任务', ?, 'in_progress', '2026-09-14T00:00:00Z', '2026-09-18T00:00:00Z', '2.5', NULL),
			(?, ?, 'task', 'Alice 区间外任务', ?, 'in_progress', '2026-10-10T00:00:00Z', '2026-10-12T00:00:00Z', '1', NULL),
			(?, ?, 'task', 'Alice 未排期任务', ?, 'pending', NULL, NULL, '1', NULL),
			(?, ?, 'task', 'Alice 软删任务', ?, 'in_progress', '2026-09-15T00:00:00Z', '2026-09-16T00:00:00Z', '1', now()),
			(?, ?, 'task', '软删需求下任务', ?, 'in_progress', '2026-09-15T00:00:00Z', '2026-09-16T00:00:00Z', '1', NULL),
			(?, ?, 'task', '软删项目下任务', ?, 'in_progress', '2026-09-15T00:00:00Z', '2026-09-16T00:00:00Z', '1', NULL),
			(?, ?, 'task', '他空间任务', ?, 'in_progress', '2026-09-15T00:00:00Z', '2026-09-16T00:00:00Z', '1', NULL),
			(?, ?, 'task', 'Bob 已排期任务', ?, 'in_progress', '2026-09-15T00:00:00Z', '2026-09-17T00:00:00Z', '1.5', NULL)`,
		wiScheduledID, reqActiveID, userAliceID,
		wiOutOfRangeID, reqActiveID, userAliceID,
		wiUnscheduledID, reqActiveID, userAliceID,
		wiSoftDeletedID, reqActiveID, userAliceID,
		wiDeletedReqID, reqDeletedID, userAliceID,
		wiDeletedProjID, reqInDeletedProjID, userAliceID,
		wiOtherSpaceID, reqOtherSpaceID, userAliceID,
		wiBobID, reqActiveID, userBobID,
	).Error)
	must(db.Exec(
		`INSERT INTO bugs(id, title, status, requirement_id, discoverer_id, assignee_user_id, deleted_at) VALUES
			(?, 'Alice 未关闭缺陷', 'OPEN', ?, ?, ?, NULL),
			(?, 'Alice 已关闭缺陷', 'closed', ?, ?, ?, NULL)`,
		bugOpenID, reqActiveID, userReporterID, userAliceID,
		bugClosedID, reqActiveID, userReporterID, userAliceID,
	).Error)
	must(db.Exec(
		`INSERT INTO bug_work_items(bug_id, work_item_id) VALUES (?, ?), (?, ?)`,
		bugOpenID, wiScheduledID,
		bugClosedID, wiScheduledID,
	).Error)

	svcCtx := &svc.ServiceContext{
		DefaultDB: db,
	}
	authCtx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]any{
		"authorized_space_ids": []string{emptySpaceID, activeSpaceID},
	})
	logic := NewSearchQueryLogic(authCtx, svcCtx)

	extractPeople := func(t *testing.T, resp *QuerySearchResponse) []schedulePerson {
		t.Helper()
		if len(resp.Items) != 1 {
			t.Fatalf("expected 1 aggregate item, got %d", len(resp.Items))
		}
		people, ok := resp.Items[0]["people"].([]schedulePerson)
		if !ok {
			t.Fatalf("unexpected people type: %T", resp.Items[0]["people"])
		}
		return people
	}

	t.Run("empty space returns empty people without type error", func(t *testing.T) {
		resp, err := logic.Search(&QuerySearchRequest{
			Entity:  "schedule",
			SpaceID: emptySpaceID,
			Filter: QueryFilterNode{
				Logic: "and",
				Children: []QueryFilterNode{
					{Field: "planned_end_at", Operator: "date_range_overlap", Value: []any{"2026-09-14", "2026-09-20"}},
				},
			},
			Page:     1,
			PageSize: 1000,
		})
		if err != nil {
			t.Fatalf("empty space search failed: %v", err)
		}
		if people := extractPeople(t, resp); len(people) != 0 {
			t.Fatalf("expected 0 people in empty space, got %+v", people)
		}
	})

	t.Run("date range, assignee, keyword, unscheduled, bugs, and soft-delete isolation", func(t *testing.T) {
		resp, err := logic.Search(&QuerySearchRequest{
			Entity:  "schedule",
			SpaceID: activeSpaceID,
			Filter: QueryFilterNode{
				Logic: "and",
				Children: []QueryFilterNode{
					{Field: "planned_end_at", Operator: "date_range_overlap", Value: []any{"2026-09-14", "2026-09-20"}},
					{Field: "assignee_user", Operator: "in", Value: []any{userAliceID}},
					{Field: "keyword", Operator: "contains", Value: "Alice"},
				},
			},
			Page:     1,
			PageSize: 1000,
		})
		if err != nil {
			t.Fatalf("filtered schedule search failed: %v", err)
		}
		people := extractPeople(t, resp)
		if len(people) != 1 || people[0].UserID != userAliceID {
			t.Fatalf("expected only Alice, got %+v", people)
		}
		alice := people[0]
		if alice.ScheduledCount != 1 || len(alice.Demands) != 1 || len(alice.Demands[0].Tasks) != 1 {
			t.Fatalf("expected 1 scheduled task for Alice (excluding soft-deleted/other-space/out-of-range), got %+v", alice)
		}
		if alice.Demands[0].Tasks[0].WorkItemID != wiScheduledID {
			t.Fatalf("unexpected scheduled task: %+v", alice.Demands[0].Tasks[0])
		}
		if alice.UnscheduledCount != 1 || len(alice.UnscheduledDemands) != 1 || len(alice.UnscheduledDemands[0].Tasks) != 1 {
			t.Fatalf("expected 1 unscheduled task for Alice, got %+v", alice.UnscheduledDemands)
		}
		if alice.UnscheduledDemands[0].Tasks[0].WorkItemID != wiUnscheduledID {
			t.Fatalf("unexpected unscheduled task: %+v", alice.UnscheduledDemands[0].Tasks[0])
		}
		if alice.OpenBugCount != 1 || len(alice.Bugs) != 1 || alice.Bugs[0].BugID != bugOpenID || alice.Bugs[0].ReporterName != "Reporter" {
			t.Fatalf("expected 1 open bug with reporter name, got %+v", alice.Bugs)
		}
	})

	t.Run("multi-space SpaceIDs path shares the same UUID-aligned predicate", func(t *testing.T) {
		resp, err := logic.Search(&QuerySearchRequest{
			Entity:   "schedule",
			SpaceIDs: []string{emptySpaceID, activeSpaceID},
			Filter: QueryFilterNode{
				Logic: "and",
				Children: []QueryFilterNode{
					{Field: "planned_end_at", Operator: "date_range_overlap", Value: []any{"2026-09-14", "2026-09-20"}},
				},
			},
			Page:     1,
			PageSize: 1000,
		})
		if err != nil {
			t.Fatalf("multi-space schedule search failed: %v", err)
		}
		people := extractPeople(t, resp)
		if len(people) != 2 {
			t.Fatalf("expected Alice and Bob in activeSpace, got %+v", people)
		}
		if people[0].UserID != userAliceID || people[1].UserID != userBobID {
			t.Fatalf("unexpected people order/membership: %+v", people)
		}
	})

	t.Run("unauthorized space and missing space are rejected", func(t *testing.T) {
		if _, err := logic.Search(&QuerySearchRequest{Entity: "schedule", SpaceID: unauthorizedSpaceID}); !errors.Is(err, ErrQuerySpaceDenied) {
			t.Fatalf("unauthorized space err = %v, want ErrQuerySpaceDenied", err)
		}
		if _, err := logic.Search(&QuerySearchRequest{Entity: "schedule"}); !errors.Is(err, ErrQuerySpaceRequired) {
			t.Fatalf("empty space err = %v, want ErrQuerySpaceRequired", err)
		}
	})
}
