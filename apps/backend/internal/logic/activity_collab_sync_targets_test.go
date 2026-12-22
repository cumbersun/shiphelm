package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestActivityTimelineCollabSyncTargets(t *testing.T) {
	const objectID = "b4d2111e-aa23-4e7a-8d36-834b87eb96ac"
	tests := []struct {
		name, objectType, id, permissionSpace string
		enabled                               bool
		setup                                 func(sqlmock.Sqlmock)
		want                                  string
	}{
		{"disabled", "project", objectID, "space-a", false, nil, ""},
		{"not requested", "project", objectID, "space-a", true, nil, ""},
		{"unsupported", "bug", objectID, "space-a", true, nil, ""},
		{"project without scope", "project", objectID, "", true, nil, ""},
		{"project outside scope", "project", objectID, "space-b", true, nil, ""},
		{"feedback outside scope", "feedback", "feedback-a", "space-b", true, nil, "forbidden"},
		{"project bound", "project", objectID, "space-a", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(`FROM lark_chat_bindings`).WithArgs("project", objectID).
				WillReturnRows(sqlmock.NewRows([]string{"chat_id", "chat_name"}).AddRow("oc_project", "项目协作群"))
		}, `{"state":"bound","groups":[{"chatId":"oc_project","name":"项目协作群"}]}`},
		{"requirement bound", "requirement", objectID, "space-a", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(`FROM lark_chat_bindings`).WithArgs("requirement", objectID).
				WillReturnRows(sqlmock.NewRows([]string{"chat_id", "chat_name"}).AddRow("oc_req", "需求协作群"))
		}, `{"state":"bound","groups":[{"chatId":"oc_req","name":"需求协作群"}]}`},
		{"feedback returns all groups", "feedback", "feedback-a", "space-a", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(`FROM "feedback_chat_bindings"`).WithArgs("feedback-a").
				WillReturnRows(sqlmock.NewRows([]string{"chat_id", "chat_name"}).AddRow("oc_cex", "CEX").AddRow("oc_web3", "Web3"))
		}, `{"state":"bound","groups":[{"chatId":"oc_cex","name":"CEX"},{"chatId":"oc_web3","name":"Web3"}]}`},
		{"project unbound", "project", objectID, "space-a", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(`FROM lark_chat_bindings`).WithArgs("project", objectID).
				WillReturnRows(sqlmock.NewRows([]string{"chat_id", "chat_name"}))
		}, `{"state":"unbound","groups":[]}`},
		{"feedback lookup failure", "feedback", "feedback-a", "space-a", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(`FROM "feedback_chat_bindings"`).WithArgs("feedback-a").
				WillReturnError(errors.New("database unavailable"))
		}, `{"state":"unavailable","groups":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, closeDB := newContextV2PostgresTestDB(t)
			defer closeDB()
			if tt.setup != nil {
				tt.setup(mock)
			}
			l, _ := feedbackActivityLogic("reader", []string{tt.permissionSpace})
			if tt.permissionSpace == "" {
				l.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
			}
			l.svcCtx.DefaultDB = db
			l.svcCtx.ProjectRepo = &readScopeProjectRepo{row: repo.ProjectRecord{ID: objectID, SpaceID: "space-a"}}
			l.svcCtx.RequirementsModel = &activityNotifyRequirementsModel{
				requirement: &model.Requirements{
					Id: objectID, CreatedBy: sql.NullString{String: "reader", Valid: true},
				},
			}
			if tt.enabled {
				if err := json.Unmarshal([]byte(`{"CommentSyncEnabled":true}`), &l.svcCtx.Config.LarkChat); err != nil {
					t.Fatal(err)
				}
			}
			reply, err := l.ListTimeline(&types.ActivityTimelineQuery{
				ObjectType: tt.objectType, ObjectID: tt.id, IncludeSystemEvents: "false",
				IncludeCollabSyncTargets: tt.name != "not requested",
			})
			if tt.want == "forbidden" {
				if !errors.Is(err, ErrActivityForbidden) {
					t.Fatalf("want forbidden, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(reply)
			if err != nil {
				t.Fatal(err)
			}
			var shape map[string]json.RawMessage
			if err := json.Unmarshal(data, &shape); err != nil {
				t.Fatal(err)
			}
			if got := string(shape["collabSyncTargets"]); got != tt.want {
				t.Errorf("collabSyncTargets = %s, want %s", got, tt.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Error(err)
			}
		})
	}
}
