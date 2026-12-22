package model

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestFindByAgentActionIDScopesToActor(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	model := NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	query := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where context ->> 'actionId' = $1 and actor_id = $2 order by created_at desc limit 1`
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs("act-1", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at",
		}).AddRow("audit-1", "REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "user-1", nil, nil, "{}", `{"actionId":"act-1"}`, time.Now()))

	row, err := model.FindByAgentActionID(context.Background(), "act-1", "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if row.Id != "audit-1" || row.ActorId.String != "user-1" {
		t.Fatalf("row=%+v", row)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAuditLogsFilterActionIDUsesParameterizedJSONLookup(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	model := NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	findQuery := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where 1=1 AND context ->> 'actionId' = $1 order by created_at desc limit 20 offset 0`
	mock.ExpectQuery(regexp.QuoteMeta(findQuery)).WithArgs("act-1").WillReturnRows(sqlmock.NewRows([]string{
		"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at",
	}))
	countQuery := `select count(*) from "public"."audit_logs" where 1=1 AND context ->> 'actionId' = $1`
	mock.ExpectQuery(regexp.QuoteMeta(countQuery)).WithArgs("act-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	filter := AuditLogsFilter{ActionID: "act-1"}
	if _, err := model.FindList(context.Background(), filter, 0, 20); err != nil {
		t.Fatal(err)
	}
	if _, err := model.Count(context.Background(), filter); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAuditLogsFilterRequirementIDIncludesRelatedAgentResources(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	model := NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	requirementCondition := `(context ->> 'requirementId' = $1 OR (resource_type = 'REQUIREMENT' AND resource_id::text = $1) OR (resource_type = 'NODE' AND resource_id::text IN (SELECT id::text FROM requirement_nodes WHERE requirement_id::text = $1 AND deleted_at IS NULL)) OR (resource_type = 'WORK_ITEM' AND resource_id::text IN (SELECT id::text FROM work_items WHERE requirement_id::text = $1 AND deleted_at IS NULL)) OR (resource_type = 'BUG' AND resource_id::text IN (SELECT id::text FROM bugs WHERE requirement_id::text = $1 AND deleted_at IS NULL)))`
	findQuery := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where 1=1 AND ` + requirementCondition + ` order by created_at desc limit 20 offset 0`
	mock.ExpectQuery(regexp.QuoteMeta(findQuery)).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{
		"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at",
	}))
	countQuery := `select count(*) from "public"."audit_logs" where 1=1 AND ` + requirementCondition
	mock.ExpectQuery(regexp.QuoteMeta(countQuery)).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	filter := AuditLogsFilter{RequirementID: "req-1"}
	if _, err := model.FindList(context.Background(), filter, 0, 20); err != nil {
		t.Fatal(err)
	}
	if _, err := model.Count(context.Background(), filter); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFindByAgentIdempotencyKeyAppliesTimeLowerBound(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	model := NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	since := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	query := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where context ->> 'idempotencyKey' = $1 and actor_id = $2 and created_at > $3 order by created_at desc limit 1`
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs("key-1", "user-1", since).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at",
		}).AddRow("audit-1", "REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "user-1", nil, nil, "{}", `{"idempotencyKey":"key-1"}`, time.Now()))

	row, err := model.FindByAgentIdempotencyKey(context.Background(), "key-1", "user-1", since)
	if err != nil {
		t.Fatal(err)
	}
	if row.Id != "audit-1" {
		t.Fatalf("row=%+v", row)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestHasResourceAuditAfterUsesExistsProbe(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	model := NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	after := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	query := `select exists(select 1 from "public"."audit_logs" where resource_type = $1 and resource_id = $2 and created_at > $3)`
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs("REQUIREMENT", "req-1", after).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	touched, err := model.HasResourceAuditAfter(context.Background(), "REQUIREMENT", "req-1", after)
	if err != nil {
		t.Fatal(err)
	}
	if !touched {
		t.Fatal("expected touched=true")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
