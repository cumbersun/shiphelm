package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestActivityCurrentRequirementStatusUsesReviewProjection(t *testing.T) {
	svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	mock.ExpectQuery(`(?s)SELECT r.id, .*REQUIREMENT_INFO_REVIEW.*REQUIREMENT_QUALITY_REVIEW.*WHERE r.id IN`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text"}).AddRow("req", "设计中"))
	if got := loadRequirementCurrentVisibleNodeDisplay(context.Background(), svc, "req"); got != "设计中" {
		t.Fatalf("activity status=%q, want 设计中 while review is pending", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type statusActivityOutbox struct {
	repo.ActivityOutboxRepository
	command CreateActivityEventCommand
}

func TestRequirementCompletionActivityOnlyRecordsRealRequirementTransition(t *testing.T) {
	for _, tc := range []struct {
		name       string
		newStatus  string
		wantBefore string
		wantAfter  string
	}{
		{name: "node closes while requirement stays active", newStatus: "ACTIVE"},
		{name: "last node completes requirement", newStatus: "DONE", wantBefore: "开发中", wantAfter: "已完成"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
			defer closeDB()
			outbox := &statusActivityOutbox{}
			svc.ActivityOutboxRepo = outbox
			row := &model.Requirements{Id: "req", Status: tc.newStatus, UpdatedAt: time.Now()}
			if err := enqueueRequirementStatusActivityEvent(context.Background(), svc, row, "ACTIVE", "开发中"); err != nil {
				t.Fatal(err)
			}
			if tc.wantAfter == "" {
				if outbox.command.Detail != nil {
					t.Fatalf("unchanged requirement wrote a status event: %+v", outbox.command.Detail)
				}
			} else {
				if outbox.command.Detail == nil || len(outbox.command.Detail.Changes) != 1 {
					t.Fatalf("missing completion status event: %+v", outbox.command)
				}
				change := outbox.command.Detail.Changes[0]
				if change.OldValue != tc.wantBefore || change.NewValue != tc.wantAfter {
					t.Fatalf("completion status = %v → %v, want %s → %s", change.OldValue, change.NewValue, tc.wantBefore, tc.wantAfter)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func (r *statusActivityOutbox) CreateInTx(_ context.Context, _ *gorm.DB, input repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	err := json.Unmarshal(input.EventPayload, &r.command)
	return repo.ActivityOutboxRecord{}, err
}

func TestNewNodeActivityPersistsEffectiveStatusSnapshot(t *testing.T) {
	for _, tc := range []struct{ before, after, wantBefore string }{
		{"需求新建", "设计中", "新建"}, {"设计中", "设计中", "设计中"}, {"开发中", "测试中", "开发中"}, {"发布中", "开发中", "发布中"}, {"测试中", "开发中", "测试中"},
	} {
		t.Run(tc.before+tc.after, func(t *testing.T) {
			svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
			defer closeDB()
			outbox := &statusActivityOutbox{}
			svc.ActivityOutboxRepo = outbox
			mock.ExpectQuery(`(?s)SELECT COALESCE.*FROM requirement_nodes`).WithArgs("node").WillReturnRows(sqlmock.NewRows([]string{"status_text"}).AddRow(tc.before))
			mock.ExpectQuery(`(?s)SELECT r.id, .*WHERE r.id IN`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text"}).AddRow("req", tc.after))
			err := enqueueRequirementNodeStatusActivityEvent(context.Background(), svc, "req", "node", "任意节点标题", "active", "done", time.Now(), "")
			if err != nil {
				t.Fatal(err)
			}
			if tc.before == tc.after {
				if outbox.command.Detail != nil {
					t.Fatal("unchanged status must not produce an event")
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					t.Fatal(err)
				}
				return
			}
			change := outbox.command.Detail.Changes[0]
			if change.OldValue != tc.wantBefore || change.NewValue != tc.after {
				t.Fatalf("persisted change=%+v", change)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRecompletedDeliveryNodeRecordsNextNodeWithoutTemplateStatus(t *testing.T) {
	for _, tc := range []struct{ title, status string }{{"开发联调", "开发中"}, {"测试验证", "测试中"}} {
		t.Run(tc.title, func(t *testing.T) {
			svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
			defer closeDB()
			outbox := &statusActivityOutbox{}
			svc.ActivityOutboxRepo = outbox
			mock.ExpectQuery(`(?s)SELECT COALESCE.*FROM requirement_nodes`).WithArgs("node").
				WillReturnRows(sqlmock.NewRows([]string{"status_text"}).AddRow(tc.status))
			mock.ExpectQuery(`(?s)SELECT r.id, .*WHERE r.id IN`).WithArgs("req").
				WillReturnRows(sqlmock.NewRows([]string{"id", "status_text", "node_title"}).AddRow("req", nil, "预发验证"))
			if err := enqueueRequirementNodeStatusActivityEvent(context.Background(), svc, "req", "node", tc.title, "active", "done", time.Now(), ""); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			cmd := outbox.command
			if cmd.EventType != "requirement_node_completed" || cmd.Detail == nil || len(cmd.Detail.Changes) != 1 {
				t.Fatalf("missing node completion activity: %+v", cmd)
			}
			change := cmd.Detail.Changes[0]
			if change.OldValue != tc.status || change.NewValue != "预发验证" {
				t.Fatalf("unexpected transition: %+v", change)
			}
		})
	}
}

func TestLastNodeActivityDoesNotPersistEmptyNextStatus(t *testing.T) {
	svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	outbox := &statusActivityOutbox{}
	svc.ActivityOutboxRepo = outbox
	mock.ExpectQuery(`(?s)SELECT COALESCE.*FROM requirement_nodes`).WithArgs("node").WillReturnRows(sqlmock.NewRows([]string{"status_text"}).AddRow("开发中"))
	mock.ExpectQuery(`(?s)SELECT r.id, .*WHERE r.id IN`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text"}))
	if err := enqueueRequirementNodeStatusActivityEvent(context.Background(), svc, "req", "node", "开发联调", "active", "done", time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	if outbox.command.Detail != nil {
		t.Fatalf("last node should not persist an empty next status: %+v", outbox.command.Detail)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNewRollbackActivityPersistsEffectiveStatusSnapshot(t *testing.T) {
	svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	outbox := &statusActivityOutbox{}
	svc.ActivityOutboxRepo = outbox
	if err := enqueueRequirementNodeRollbackActivityEvent(context.Background(), svc, "req", "node", "发布中", "设计中", "需求变更", time.Now()); err != nil {
		t.Fatal(err)
	}
	change := outbox.command.Detail.Changes[0]
	if change.OldValue != "发布中" || change.NewValue != "设计中" {
		t.Fatalf("change=%+v", change)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestQualityReviewCompletionWritesStatusActivity(t *testing.T) {
	svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	outbox := &statusActivityOutbox{}
	svc.ActivityOutboxRepo = outbox
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT requirement_id FROM work_items`).WithArgs("review-1").WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("req"))
	mock.ExpectQuery(`SELECT id FROM requirements.*FOR UPDATE`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("req"))
	mock.ExpectQuery(`(?s)SELECT r.id, .*WHERE r.id IN`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text"}).AddRow("req", "设计中"))
	mock.ExpectExec(`(?s)UPDATE work_items`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT r.id, .*WHERE r.id IN`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text"}).AddRow("req", "待评审"))
	mock.ExpectCommit()
	// Completion follow-up has no requirement to process in this isolated fixture.
	mock.ExpectQuery(`(?s)SELECT requirement_id.*FROM work_items`).WithArgs("review-1").WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))
	logic := &RequirementQualityReviewLogic{svcCtx: svc}
	if err := logic.syncReviewWorkItemStatus(context.Background(), "review-1", review.QualityPassed); err != nil {
		t.Fatal(err)
	}
	if outbox.command.Detail == nil {
		t.Fatal("quality completion omitted status activity")
	}
	change := outbox.command.Detail.Changes[0]
	if change.OldValue != "设计中" || change.NewValue != "待评审" {
		t.Fatalf("change=%+v", change)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
