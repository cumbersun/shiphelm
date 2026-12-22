package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func TestProjectStatisticsSnapshotRequiresReadScope(t *testing.T) {
	data, err := NewSearchQueryLogic(context.Background(), nil).ProjectStatisticsSnapshot("project", "space")
	if !errors.Is(err, ErrPermSpaceRead) || data != nil {
		t.Fatal("must deny missing list permissions before querying the database")
	}
}

func TestProjectStatisticsSnapshotIncludesListPresentation(t *testing.T) {
	db, mock := newGormMock(t)
	mock.ExpectQuery(`(?is)WITH req AS MATERIALIZED .*r.priority.*template_name_snapshot.*info_review_client_types.*requirement_participants.*estimate_days.*u.avatar_url AS avatar.*planned_start_at.*discoverer_id.*bug_type.*handlers AS .*u.avatar_url AS avatar.*json_build_object`).
		WillReturnRows(sqlmock.NewRows([]string{"snapshot"}).AddRow([]byte(`{"tasks":[],"bugs":[],"requirements":[],"handlers":[]}`)))
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	_, err := NewSearchQueryLogic(ctx, &svc.ServiceContext{DefaultDB: db}).ProjectStatisticsSnapshot("project", "space")
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewChartSnapshotFields(t *testing.T) {
	db, mock := newGormMock(t)
	mock.ExpectQuery("(?is)lead_business_id.*started_at AS started.*resolved_at AS resolved").WillReturnRows(sqlmock.NewRows([]string{"snapshot"}).AddRow([]byte(`{"today":"2026-11-25","bugs":[]}`)))
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	raw, err := NewSearchQueryLogic(ctx, &svc.ServiceContext{DefaultDB: db}).ProjectStatisticsSnapshot("p", "s")
	if err != nil || !strings.Contains(string(raw), `"resolutionEvents":[]`) {
		t.Fatalf("missing review snapshot fields: %s %v", raw, err)
	}
}

func TestProjectResolutionEvents(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("visible bug ids and local days", func(mt *mtest.T) {
		at := time.Date(2026, 11, 24, 16, 0, 0, 0, time.UTC)
		mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+"."+activityEventsCollection, mtest.FirstBatch,
			bson.D{{Key: "object_id", Value: "visible"}, {Key: "event_id", Value: "a"}, {Key: "occurred_at", Value: at}},
			bson.D{{Key: "object_id", Value: "visible"}, {Key: "event_id", Value: "b"}, {Key: "occurred_at", Value: at}},
		))
		got, err := projectResolutionEvents(context.Background(), mt.DB, []string{"visible"}, "2026-11-25")
		if err != nil || len(got) != 2 || got[1].ID != "b" || got[0].Bug != "visible" || !got[0].At.Equal(at) {
			mt.Fatalf("events: %+v, %v", got, err)
		}
		filter := mt.GetStartedEvent().Command.Lookup("filter").Document()
		ids, _ := filter.Lookup("object_id", "$in").Array().Values()
		if len(ids) != 1 || ids[0].StringValue() != "visible" || filter.Lookup("object_type").StringValue() != "bug" || filter.Lookup("event_type").StringValue() != "bug_status_changed" || filter.Lookup("detail.changes", "$elemMatch", "field").StringValue() != "status" || filter.Lookup("detail.changes", "$elemMatch", "new_value").StringValue() != "resolved" {
			mt.Fatal(filter)
		}
		if filter.Lookup("occurred_at", "$gte").DateTime() != at.AddDate(0, 0, -29).UnixMilli() || filter.Lookup("occurred_at", "$lt").DateTime() != at.AddDate(0, 0, 1).UnixMilli() {
			mt.Fatal(filter)
		}
	})
	mt.Run("unavailable store", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 13, Message: "unavailable"}))
		got, err := projectResolutionEvents(context.Background(), mt.DB, []string{"visible"}, "2026-11-25")
		if err == nil || got != nil {
			mt.Fatalf("unavailable history: %v %v", got, err)
		}
	})
}
