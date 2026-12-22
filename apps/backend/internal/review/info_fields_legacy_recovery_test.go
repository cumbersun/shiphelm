package review

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestHistoricalInformationConfirmRecoveryProtectsIndependentInfoFields(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		name                                           string
		source                                         ReviewSnapshotEditableFields
		currentType, currentComplexity, currentClients any
		stale                                          bool
	}{
		{"unchanged unset values recover", ReviewSnapshotEditableFields{}, nil, nil, nil, false},
		{"unchanged saved values recover", ReviewSnapshotEditableFields{RequirementType: "其它", Complexity: "L1", ClientTypes: []string{"web", "BE"}}, "其它", "L1", `{"BE","web"}`, false},
		{"classification changed", ReviewSnapshotEditableFields{RequirementType: "其它", Complexity: "L1", ClientTypes: []string{"web"}}, "平台配置/研发基建/统一化", "L1", `{"web"}`, true},
		{"complexity changed", ReviewSnapshotEditableFields{RequirementType: "其它", Complexity: "L1", ClientTypes: []string{"web"}}, "其它", "L3", `{"web"}`, true},
		{"client types changed", ReviewSnapshotEditableFields{RequirementType: "其它", Complexity: "L1", ClientTypes: []string{"web"}}, "其它", "L1", `{"BE"}`, true},
		{"NULL became explicit empty clients", ReviewSnapshotEditableFields{}, nil, nil, `{}`, true},
		{"NULL became explicit empty type", ReviewSnapshotEditableFields{}, "", nil, nil, true},
	} {
		mt.Run(tc.name, func(mt *mtest.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type", "info_review_requirement_type", "info_review_complexity", "info_review_client_types"}).AddRow("work", "req", "in_progress", TypeRequirementInfo, tc.currentType, tc.currentComplexity, tc.currentClients))
			mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(false))
			mock.ExpectQuery("SELECT id::text AS id, status FROM requirements").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req", "ACTIVE"))
			mock.ExpectBegin()
			// This accepts both old and new SQL, so RED proves the old draft reaches
			// the writer rather than merely failing a query-format expectation.
			mock.ExpectQuery("SELECT id::text AS id, status.*FROM requirements.*FOR UPDATE").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "info_review_requirement_type", "info_review_complexity", "info_review_client_types"}).AddRow("req", "ACTIVE", tc.currentType, tc.currentComplexity, tc.currentClients))
			if tc.stale {
				mock.ExpectRollback()
				mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(false))
			} else {
				mock.ExpectExec("UPDATE work_items SET status = 'completed'").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("INSERT INTO audit_logs").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			values := RequirementInfoValues{Title: "Saved draft", Description: "Description", Priority: "P2", RequirementType: "其它", Complexity: "L2", ClientTypes: []string{"web"}, ProjectID: "p", LeadBusinessID: "b"}
			round := bson.D{{Key: "roundId", Value: "round"}, {Key: "instanceId", Value: "instance"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundConfirming}, {Key: "attempts", Value: []ReviewAttempt{{Status: AttemptSucceeded}}}, {Key: "sourceSnapshot", Value: ReviewSourceSnapshot{EditableFields: tc.source}}, {Key: "confirmRequest", Value: ReviewConfirmation{ConfirmedValues: values, ConfirmedAt: time.Now()}}}
			responses := []bson.D{
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "round"}}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
			}
			if tc.stale {
				responses = append(responses, mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}), mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round), mtest.CreateSuccessResponse())
			} else {
				responses = append(responses, mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round), mtest.CreateSuccessResponse(), mtest.CreateSuccessResponse())
			}
			mt.AddMockResponses(responses...)
			service := NewService(db, mt.DB, nil, time.Minute)
			wrote := false
			service.SetConfirmationWriter(func(_ context.Context, _ *gorm.DB, _ string, got RequirementInfoValues, _ time.Time, _ string) (RequirementInfoValues, error) {
				wrote = true
				if tc.stale {
					return got, errors.New("legacy draft overwrote independent info fields")
				}
				return got, nil
			})
			// New request values/baselines must never replace the stored recovery draft.
			incoming := values
			incoming.Complexity = "L3"
			got, err := service.Confirm(context.Background(), "work", "round", "actor", "Reviewer", incoming, nil, nil, baselineInfoFields("其它", "L3", "BE"))
			if tc.stale {
				typed, ok := IsReviewError(err)
				if wrote || !ok || typed.Code != "REVIEW_INFO_FIELDS_CHANGED" || typed.HTTPStatus != 409 {
					mt.Fatalf("legacy stale draft reached writer: wrote=%v error=%v", wrote, err)
				}
			} else if err != nil || !wrote || !reflect.DeepEqual(got.ConfirmedValues, values) || got.ExpectedSites != nil {
				mt.Fatalf("stable legacy recovery changed: got=%+v wrote=%v error=%v", got, wrote, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}
