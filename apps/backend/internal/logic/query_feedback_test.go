package logic

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackQueryUsesAuthorizedSpaceIntersection(t *testing.T) {
	resource, err := getQueryResource("feedback")
	if err != nil {
		t.Fatal(err)
	}
	// Space authorization must apply even without declarative default fields.
	resource.DefaultFields = nil
	for _, test := range []struct {
		name                 string
		permission           map[string]any
		request              QuerySearchRequest
		wantEmpty, wantError bool
		wantSpaces           []string
	}{
		{"missing context", nil, QuerySearchRequest{Entity: "feedback"}, false, true, nil},
		{"business scope alone is insufficient", map[string]any{"authorized_business_ids": []string{"biz"}}, QuerySearchRequest{Entity: "feedback"}, false, true, nil},
		{"empty authorization", map[string]any{"authorized_space_ids": []string{}}, QuerySearchRequest{Entity: "feedback", SpaceID: "space-a"}, true, false, nil},
		{"omitted space uses authorized scope", map[string]any{"authorized_space_ids": []string{"space-a", "space-c"}}, QuerySearchRequest{Entity: "feedback"}, false, false, []string{"space-a", "space-c"}},
		{"forged space cannot widen", map[string]any{"authorized_space_ids": []string{"space-a"}}, QuerySearchRequest{Entity: "feedback", SpaceID: "space-b"}, true, false, nil},
		{"multiple spaces intersect", map[string]any{"authorized_space_ids": []string{"space-a", "space-c"}}, QuerySearchRequest{Entity: "feedback", SpaceIDs: []string{"space-b", "space-c"}}, false, false, []string{"space-c"}},
		{"single and multiple spaces merge without widening", map[string]any{"authorized_space_ids": []string{"space-a", "space-c"}}, QuerySearchRequest{Entity: "feedback", SpaceID: "space-a", SpaceIDs: []string{"space-b", "space-c"}}, false, false, []string{"space-a", "space-c"}},
		{"authorized spaces are trimmed and deduplicated", map[string]any{"authorized_space_ids": []string{" space-a ", "space-a", "", "space-c"}}, QuerySearchRequest{Entity: "feedback"}, false, false, []string{"space-a", "space-c"}},
		{"disjoint multi-space request denies all", map[string]any{"authorized_space_ids": []string{"space-a"}}, QuerySearchRequest{Entity: "feedback", SpaceIDs: []string{"space-b", "space-c"}}, true, false, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
			if test.permission != nil {
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, test.permission)
			}
			logic := &SearchQueryLogic{ctx: ctx}
			condition, args, err := logic.buildDefaultFilterSQL(&test.request, resource, newQueryBuildState(resource))
			if test.wantError {
				if err == nil {
					t.Fatal("missing permission must fail closed")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if test.wantEmpty {
				if condition != "1 = 0" || len(args) != 0 {
					t.Fatalf("condition=%q args=%v", condition, args)
				}
				return
			}
			if !strings.HasPrefix(condition, "f.space_id::text = ANY(?) AND (") || len(args) != 5 {
				t.Fatalf("condition=%q args=%v", condition, args)
			}
			if !reflect.DeepEqual(args[0], pq.Array(test.wantSpaces)) {
				t.Fatalf("scope=%v want exactly %v", args[0], test.wantSpaces)
			}
		})
	}
}

func TestFeedbackFollowingPostgresUsesParticipantsOnly(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	keyword := "FOLLOW-" + uuid.NewString()
	for _, id := range ids {
		if _, err := db.Exec(`INSERT INTO feedback_tickets(id,space_id,feedback_type,title,description,created_by,updated_by) VALUES($1,$2,'suggestion',$3,'正文',$4,$4)`, id, space, keyword, actor); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DELETE FROM feedback_tickets WHERE id=$1`, id)
	}
	for _, role := range []string{"TS", "PD"} {
		if _, err := db.Exec(`INSERT INTO feedback_participants(id,feedback_id,role_code,user_id,created_by) VALUES($1,$2,$3,$4,$4)`, uuid.NewString(), ids[0], role, actor); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO feedback_participants(id,feedback_id,role_code,user_id,created_by,deleted_at) VALUES($1,$2,'TS',$3,$3,now())`, uuid.NewString(), ids[1], actor); err != nil {
		t.Fatal(err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
	l := NewSearchQueryLogic(ctx, &svc.ServiceContext{DefaultDB: gdb})
	filter := QueryFilterNode{Logic: "and", Children: []QueryFilterNode{{Field: "title", Operator: "contains", Value: keyword}, {Field: "mine_following", Operator: "equals", Value: "forged-user"}}}
	result, err := l.Search(&QuerySearchRequest{Entity: "feedback", SpaceID: space, Filter: filter, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if result.Pagination.Total != 1 || len(result.Items) != 1 || result.Items[0]["id"] != ids[0] {
		t.Fatalf("participants must not duplicate rows or include creator-only/deleted participation: %+v", result)
	}
	groups, err := l.Groups(&QueryGroupsRequest{Entity: "feedback", SpaceID: space, Filter: filter, GroupBy: []QueryGroupBy{{Key: "list_state"}}})
	if err != nil {
		t.Fatal(err)
	}
	total := int64(0)
	for _, g := range groups.Groups {
		total += g.Count
	}
	if total != 1 {
		t.Fatalf("groups must share following predicate: %+v", groups)
	}
}

func TestFeedbackQueryPostgresSearchGroupsAndCursor(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatalf("refusing non-test database: %q %v", database, err)
	}
	// The handler and logic packages share this disposable database. A query
	// fixture must not delete another package's in-flight ticket or submissions.
	sentinelID := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO feedback_tickets (id,feedback_no,space_id,feedback_type,title,description,created_by,updated_by) VALUES ($1,$2,'00000000-0000-0000-0000-000000000002','issue','隔离校验','测试夹具隔离','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001')`, sentinelID, "SENTINEL-"+sentinelID); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DELETE FROM feedback_tickets WHERE id=$1`, sentinelID)
	fixture := `DELETE FROM feedback_tickets WHERE id IN (
	'00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000012',
	'00000000-0000-0000-0000-000000000013','00000000-0000-0000-0000-000000000014',
	'00000000-0000-0000-0000-000000000015');
	ALTER TABLE users ADD COLUMN IF NOT EXISTS username TEXT, ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	UPDATE users SET username='测试用户' WHERE id='00000000-0000-0000-0000-000000000001';
	INSERT INTO spaces VALUES ('00000000-0000-0000-0000-000000000009') ON CONFLICT DO NOTHING;
	INSERT INTO feedback_tickets (id,feedback_no,space_id,feedback_type,title,description,stage,current_step,is_suspended,created_by,updated_by) VALUES
	('00000000-0000-0000-0000-000000000011','TEST-FB-11','00000000-0000-0000-0000-000000000002','suggestion','foo 建议','正文','processing','suggestion_evaluation',false,'00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001'),
	('00000000-0000-0000-0000-000000000012','TEST-FB-12','00000000-0000-0000-0000-000000000002','issue','foo 问题','正文','pending_confirmation','ts_confirmation',false,'00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001'),
	('00000000-0000-0000-0000-000000000013','TEST-FB-13','00000000-0000-0000-0000-000000000002','issue','foo 挂起','正文','pending_confirmation','ts_confirmation',true,'00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001'),
	('00000000-0000-0000-0000-000000000014','TEST-FB-14','00000000-0000-0000-0000-000000000002','issue','排除关键词','正文','pending_confirmation','ts_confirmation',false,'00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001'),
	('00000000-0000-0000-0000-000000000015','TEST-FB-15','00000000-0000-0000-0000-000000000009','issue','foo 越权','正文','pending_confirmation','ts_confirmation',false,'00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000001');`
	if _, err := db.Exec(fixture); err != nil {
		t.Fatal(err)
	}
	var retained int
	if err := db.QueryRow(`SELECT count(*) FROM feedback_tickets WHERE id=$1`, sentinelID).Scan(&retained); err != nil || retained != 1 {
		t.Fatalf("query fixture removed another ticket: count=%d err=%v", retained, err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "00000000-0000-0000-0000-000000000001")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"00000000-0000-0000-0000-000000000002"}})
	logic := NewSearchQueryLogic(ctx, &svc.ServiceContext{DefaultDB: gdb})
	filter := QueryFilterNode{Field: "title", Operator: "contains", Value: "foo"}
	search, err := logic.Search(&QuerySearchRequest{Entity: "feedback", Filter: filter, PageSize: 2, Sort: []QuerySort{{Key: "title", Direction: "asc"}, {Key: "created_at", Direction: "desc"}}})
	if err != nil {
		t.Fatal(err)
	}
	if search.Pagination.Total != 3 || len(search.Items) != 2 || search.Pagination.NextCursor == "" {
		t.Fatalf("pagination=%+v items=%v", search.Pagination, search.Items)
	}
	if search.Dicts["feedback_type"]["issue"] != "问题单" {
		t.Fatalf("dicts=%v", search.Dicts)
	}
	next, err := logic.Search(&QuerySearchRequest{Entity: "feedback", Filter: filter, PageSize: 2, Cursor: search.Pagination.NextCursor, Sort: []QuerySort{{Key: "title", Direction: "asc"}, {Key: "created_at", Direction: "desc"}}})
	if err != nil {
		t.Fatal(err)
	}
	if next.Pagination.Total != 3 || len(next.Items) != 1 || next.Pagination.HasMore {
		t.Fatalf("cursor=%+v items=%v", next.Pagination, next.Items)
	}
	seen := map[any]bool{}
	for _, item := range append(search.Items, next.Items...) {
		if _, ok := item["createdAt"].(int64); !ok {
			t.Fatalf("query timestamp is not Unix seconds: %T", item["createdAt"])
		}
		if seen[item["id"]] {
			t.Fatal("duplicate cursor row")
		}
		seen[item["id"]] = true
		if item["feedbackNo"] == "TEST-FB-15" {
			t.Fatal("unauthorized row")
		}
		if _, exists := item["node_data"]; exists {
			t.Fatal("private detail leaked")
		}
	}
	groups, err := logic.Groups(&QueryGroupsRequest{Entity: "feedback", Filter: filter, GroupBy: []QueryGroupBy{{Key: "list_state"}, {Key: "feedback_type"}}})
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, group := range groups.Groups {
		total += group.Count
		if group.Value == "pending_confirmation" && group.Count != 1 {
			t.Fatalf("suspended duplicated: %+v", group)
		}
	}
	if total != search.Pagination.Total || len(groups.Groups) != 3 {
		t.Fatalf("groups=%+v total=%d", groups.Groups, total)
	}
}

func TestFeedbackQueryRowDTOAndSuspendedState(t *testing.T) {
	logic := &SearchQueryLogic{}
	for _, test := range []struct {
		kind, stage string
		suspended   bool
	}{
		{"suggestion", "pending_acceptance", false},
		{"suggestion", "processing", false},
		{"suggestion", "pending_confirmation", false},
		{"suggestion", "pending_review", false},
		{"suggestion", "closed", false},
		{"suggestion", "processing", true},
		{"issue", "pending_acceptance", false},
		{"issue", "processing", false},
		{"issue", "pending_confirmation", false},
		{"issue", "pending_review", false},
		{"issue", "closed", false},
		{"issue", "pending_confirmation", true},
	} {
		items, err := logic.aggregateSearchItems("feedback", []map[string]any{{"id": "ticket", "feedback_no": "FB-42", "feedback_type": test.kind, "title": "反馈", "stage": test.stage, "is_suspended": test.suspended, "node_data": "PRIVATE", "user_info": "PRIVATE", "node_result_validity": "PRIVATE", "created_by": "actor"}})
		if err != nil {
			t.Fatal(err)
		}
		row := items[0]
		state := test.stage
		if test.suspended {
			state = "suspended"
		}
		if row["feedbackNo"] != "FB-42" || row["feedbackType"] != test.kind || row["stage"] != test.stage || row["listState"] != state || row["createdById"] != "actor" {
			t.Fatalf("row=%v", row)
		}
		for _, key := range []string{"node_data", "nodeData", "user_info", "userInfo", "node_result_validity"} {
			if _, ok := row[key]; ok {
				t.Fatalf("private detail field leaked: %s", key)
			}
		}
	}
}

func TestFeedbackQueryTimesUseExistingUnixSecondsContract(t *testing.T) {
	created := time.Date(2026, 10, 9, 7, 0, 0, 0, time.UTC)
	items := feedbackQueryItems([]map[string]any{{"id": "ticket", "stage": "processing", "created_at": created, "updated_at": created.Add(time.Minute), "closed_at": nil}})
	if items[0]["createdAt"] != created.Unix() || items[0]["updatedAt"] != created.Add(time.Minute).Unix() || items[0]["closedAt"] != nil {
		t.Fatalf("timestamps do not match requirement/Bug rows: %+v", items[0])
	}
}

func TestFeedbackQueryPostgresPhaseAndSuspensionFilters(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	keyword := "PHASE-" + uuid.NewString()
	for _, test := range []struct {
		kind, stage, step string
		suspended         bool
	}{
		{"suggestion", "processing", "suggestion_evaluation", false},
		{"suggestion", "processing", "suggestion_evaluation", true},
		{"issue", "pending_confirmation", "ts_confirmation", false},
		{"issue", "pending_confirmation", "ts_confirmation", true},
	} {
		id := uuid.NewString()
		if _, err := db.Exec(`INSERT INTO feedback_tickets(id,space_id,feedback_type,title,description,stage,current_step,is_suspended,created_by,updated_by) VALUES($1,$2,$3,$4,'正文',$5,$6,$7,$8,$8)`, id, space, test.kind, keyword, test.stage, test.step, test.suspended, actor); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DELETE FROM feedback_tickets WHERE id=$1`, id)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
	l := NewSearchQueryLogic(ctx, &svc.ServiceContext{DefaultDB: gdb})
	for _, phase := range []string{"processing", "pending_confirmation"} {
		filter := QueryFilterNode{Logic: "and", Children: []QueryFilterNode{
			{Field: "title", Operator: "contains", Value: keyword},
			{Field: "stage", Operator: "equals", Value: phase},
		}}
		rows, err := l.Search(&QuerySearchRequest{Entity: "feedback", SpaceID: space, Filter: filter, PageSize: 20})
		if err != nil || rows.Pagination.Total != 2 {
			t.Fatalf("phase filter must include both active and suspended tickets: rows=%+v err=%v", rows, err)
		}
		for _, row := range rows.Items {
			if row["stage"] != phase {
				t.Fatalf("suspension changed phase: %+v", row)
			}
		}
		filter.Children = append(filter.Children, QueryFilterNode{Field: "list_state", Operator: "equals", Value: "suspended"})
		rows, err = l.Search(&QuerySearchRequest{Entity: "feedback", SpaceID: space, Filter: filter, PageSize: 20})
		if err != nil || rows.Pagination.Total != 1 || len(rows.Items) != 1 {
			t.Fatalf("combined phase/state filter must select only suspended ticket: rows=%+v err=%v", rows, err)
		}
		if rows.Items[0]["listState"] != "suspended" || rows.Items[0]["stage"] != phase {
			t.Fatalf("phase/state DTO mismatch: %+v", rows.Items[0])
		}
	}
	for _, test := range []struct {
		key  string
		want map[string]int64
	}{
		{"stage", map[string]int64{"processing": 2, "pending_confirmation": 2}},
		{"list_state", map[string]int64{"processing": 1, "pending_confirmation": 1, "suspended": 2}},
	} {
		groups, err := l.Groups(&QueryGroupsRequest{Entity: "feedback", SpaceID: space,
			Filter: QueryFilterNode{Field: "title", Operator: "contains", Value: keyword}, GroupBy: []QueryGroupBy{{Key: test.key}}})
		if err != nil || len(groups.Groups) != len(test.want) {
			t.Fatalf("%s groups=%+v err=%v", test.key, groups, err)
		}
		for _, group := range groups.Groups {
			value, ok := group.Value.(string)
			if !ok || test.want[value] != group.Count {
				t.Fatalf("%s must group by its own semantics: %+v", test.key, groups)
			}
		}
	}
}

func TestFeedbackBusinessVisibilityPostgres(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var database string
	if err := db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || database != "req4364_tests" {
		t.Fatalf("refusing non-test database: %q %v", database, err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(query string, args ...any) {
		t.Helper()
		if err := tx.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}

	member, creator := uuid.NewString(), uuid.NewString()
	space, managedSpace, foreignSpace := uuid.NewString(), uuid.NewString(), uuid.NewString()
	ownBusiness, otherBusiness := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO users (id) VALUES (?), (?)", member, creator)
	exec("INSERT INTO spaces (id) VALUES (?), (?), (?)", space, managedSpace, foreignSpace)
	exec("INSERT INTO business (id) VALUES (?), (?)", ownBusiness, otherBusiness)
	title := "visibility-" + uuid.NewString()
	allIDs := []string{}
	addTicket := func(spaceID string, businessID any, createdBy string) string {
		id := uuid.NewString()
		exec(`INSERT INTO feedback_tickets (id, space_id, business_id, feedback_type, title, description, created_by, updated_by)
			VALUES (?, ?, ?, 'suggestion', ?, 'fixture', ?, ?)`, id, spaceID, businessID, title, createdBy, createdBy)
		allIDs = append(allIDs, id)
		return id
	}
	addParticipant := func(id, role string) {
		exec(`INSERT INTO feedback_participants (id, feedback_id, role_code, user_id, created_by)
			VALUES (?, ?, ?, ?, ?)`, uuid.NewString(), id, role, member, creator)
	}

	own := addTicket(space, ownBusiness, creator)
	addTicket(space, otherBusiness, creator)
	watching := addTicket(space, otherBusiness, creator)
	addParticipant(watching, "WATCHER")
	removed := addTicket(space, otherBusiness, creator)
	addParticipant(removed, "WATCHER")
	exec("UPDATE feedback_participants SET deleted_at=now() WHERE feedback_id=?", removed)
	created := addTicket(space, nil, member)
	addTicket(space, nil, creator)
	managed := addTicket(managedSpace, otherBusiness, creator)
	foreign := addTicket(foreignSpace, ownBusiness, creator)
	addParticipant(foreign, "WATCHER")

	for _, tc := range []struct {
		name              string
		memberBusinessIDs []string
		managedSpaceIDs   []string
		want              []string
	}{
		{"business member", []string{ownBusiness}, nil, []string{own, watching, created}},
		{"no business membership", nil, nil, []string{watching, created}},
		{"space admin in one space", []string{ownBusiness}, []string{managedSpace}, []string{own, watching, created, managed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, member)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{
				"authorized_space_ids":          []string{space, managedSpace},
				"authorized_business_ids":       []string{ownBusiness, otherBusiness},
				"owner_authorized_business_ids": tc.memberBusinessIDs,
				"managed_space_ids":             tc.managedSpaceIDs,
				"is_space_admin":                len(tc.managedSpaceIDs) > 0,
			})
			service := &svc.ServiceContext{DefaultDB: tx, FeedbackRepo: repo.NewFeedbackRepository(tx)}
			logic := NewSearchQueryLogic(ctx, service)
			filter := QueryFilterNode{Field: "title", Operator: "contains", Value: title}
			want := map[string]bool{}
			for _, id := range tc.want {
				want[id] = true
			}
			assertIDs := func(source string, got []string) {
				t.Helper()
				if len(got) != len(want) {
					t.Errorf("%s returned %d tickets, want %d", source, len(got), len(want))
				}
				seen := map[string]bool{}
				for _, id := range got {
					if !want[id] || seen[id] {
						t.Errorf("%s returned unauthorized or duplicate ticket %s", source, id)
					}
					seen[id] = true
				}
			}

			search, err := logic.Search(&QuerySearchRequest{Entity: "feedback", Filter: filter, PageSize: 20})
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, item := range search.Items {
				got = append(got, item["id"].(string))
			}
			assertIDs("search", got)
			if search.Pagination.Total != int64(len(want)) {
				t.Errorf("search total = %d, want %d", search.Pagination.Total, len(want))
			}
			groups, err := logic.Groups(&QueryGroupsRequest{Entity: "feedback", Filter: filter, GroupBy: []QueryGroupBy{{Key: "list_state"}}})
			if err != nil {
				t.Fatal(err)
			}
			var count int64
			for _, group := range groups.Groups {
				count += group.Count
			}
			if count != int64(len(want)) {
				t.Errorf("groups count = %d, want %d", count, len(want))
			}

			for _, id := range allIDs {
				_, err := readAuthorizedFeedback(ctx, service, id)
				if (want[id] && err != nil) || (!want[id] && !errors.Is(err, ErrFeedbackReadDenied)) {
					t.Errorf("detail for %s: want readable %v, error = %v", id, want[id], err)
				}
			}
			mentions, err := FeedbackMentionTargets(ctx, service, allIDs)
			if err != nil {
				t.Fatal(err)
			}
			got = nil
			for _, ticket := range mentions {
				got = append(got, ticket.ID)
			}
			assertIDs("workbench mentions", got)
		})
	}
}
