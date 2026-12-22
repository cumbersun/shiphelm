package review

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInformationGetLatestInfoFieldsWhileTaskPending(t *testing.T) {
	for _, tc := range []struct {
		name                                 string
		requirementType, complexity, clients any
		want                                 map[string]any
	}{
		{"unset", nil, nil, nil, map[string]any{"requirementType": nil, "complexity": nil, "clientTypes": nil}},
		{"saved", "其它", "L2", `{"web","BE"}`, map[string]any{"requirementType": "其它", "complexity": "L2", "clientTypes": []any{"web", "BE"}}},
		{"explicit clear", "", "", `{}`, map[string]any{"requirementType": "", "complexity": "", "clientTypes": []any{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type", "info_review_requirement_type", "info_review_complexity", "info_review_client_types"}).AddRow("work", "req", "pending", TypeRequirementInfo, tc.requirementType, tc.complexity, tc.clients))
			current, err := NewService(db, nil, nil, time.Minute).GetCurrent(context.Background(), "work", true, true)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(ToCurrentReviewResponse(current))
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(body["latestInfoFields"], tc.want) {
				t.Fatalf("latestInfoFields=%#v want %#v", body["latestInfoFields"], tc.want)
			}
			if current.ReviewStatus != InstancePending || current.Permissions["canConfirm"] {
				t.Fatalf("GET changed task behavior: %+v", current)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInformationInfoFieldsBaselineJSONContract(t *testing.T) {
	for _, raw := range []string{
		`{"expectedInfoFields":{"requirementType":null,"complexity":null,"clientTypes":null}}`,
		`{"expectedInfoFields":{"requirementType":"","complexity":"","clientTypes":[]}}`,
		`{"expectedInfoFields":{"requirementType":"其它","complexity":"L2","clientTypes":["web"]}}`,
	} {
		t.Run(raw, func(t *testing.T) {
			var request ConfirmReviewRequest
			if err := json.Unmarshal([]byte(raw), &request); err != nil {
				t.Fatal(err)
			}
			actual, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			var wantBody, actualBody map[string]any
			json.Unmarshal([]byte(raw), &wantBody)
			json.Unmarshal(actual, &actualBody)
			if !reflect.DeepEqual(actualBody["expectedInfoFields"], wantBody["expectedInfoFields"]) {
				t.Fatalf("baseline lost null/explicit empty distinction: %s", actual)
			}
		})
	}
}

func TestInformationLatestInfoFieldsPreservesReviewHistory(t *testing.T) {
	confirmation := &ReviewConfirmation{ConfirmedValues: RequirementInfoValues{Complexity: "L1", RequirementType: "其它", ClientTypes: []string{"web"}}}
	source := ReviewSourceSnapshot{CapturedAt: time.Now(), EditableFields: ReviewSnapshotEditableFields{Complexity: "L1", RequirementType: "其它", ClientTypes: []string{"web"}}}
	current := &CurrentReview{LatestInfoFields: baselineInfoFields("其它", "L3", "BE"), SourceSnapshot: source, Confirmation: confirmation, TaskStatus: "completed", ReviewStatus: InstanceCompleted}
	out := ToCurrentReviewResponse(current)
	if out.LatestInfoFields == nil || *out.LatestInfoFields.Complexity != "L3" || out.Confirmation.ConfirmedValues.Complexity != "L1" || out.SourceSnapshot.EditableFields.Complexity != "L1" || current.Confirmation.ConfirmedValues.Complexity != "L1" || current.SourceSnapshot.EditableFields.Complexity != "L1" || out.TaskStatus != "completed" || out.ReviewStatus != InstanceCompleted {
		t.Fatalf("latest values changed completed review history: %+v", out)
	}
}

func TestInformationConfirmMissingInfoFieldsBaselineRejectsSavedFields(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("old draft cannot overwrite sidebar", func(mt *mtest.T) {
		sqlDB, mock, err := sqlmock.New()
		if err != nil {
			mt.Fatal(err)
		}
		defer sqlDB.Close()
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			mt.Fatal(err)
		}
		mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type", "info_review_requirement_type", "info_review_complexity", "info_review_client_types"}).AddRow("work", "req", "in_progress", TypeRequirementInfo, "其它", "L3", `{"BE"}`))
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "round"}}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, bson.D{{Key: "roundId", Value: "round"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualReview", Value: true}}),
		)
		values := RequirementInfoValues{Sites: []string{"MAIN"}, Title: "Title", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "p", LeadBusinessID: "b"}
		_, err = NewService(db, mt.DB, nil, time.Minute).Confirm(context.Background(), "work", "round", "actor", "Reviewer", values, &RequirementInfoContent{Title: "Title", Description: "Description"}, sitesBaseline("MAIN"))
		typed, ok := IsReviewError(err)
		if !ok || typed.Code != "REVIEW_INFO_FIELDS_CHANGED" || typed.HTTPStatus != 409 {
			mt.Fatalf("old draft should refresh: %v", err)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "find" {
				mt.Fatalf("missing baseline mutated review: %s", event.CommandName)
			}
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
	})
}
