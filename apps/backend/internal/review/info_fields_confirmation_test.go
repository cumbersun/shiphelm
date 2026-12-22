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

func baselineInfoFields(requirementType, complexity string, clients ...string) *RequirementInfoFields {
	return &RequirementInfoFields{RequirementType: &requirementType, Complexity: &complexity, ClientTypes: append([]string{}, clients...)}
}

func TestInformationInfoFieldsBaselineNullAndSetContract(t *testing.T) {
	for _, tc := range []struct {
		name              string
		current, expected *RequirementInfoFields
		equal             bool
	}{
		{"both null", &RequirementInfoFields{}, &RequirementInfoFields{}, true},
		{"explicit empty and null", &RequirementInfoFields{ClientTypes: []string{}}, &RequirementInfoFields{}, false},
		{"null and explicit empty", &RequirementInfoFields{}, &RequirementInfoFields{ClientTypes: []string{}}, false},
		{"same set different order", baselineInfoFields("其它", "L2", "web", "BE"), baselineInfoFields("其它", "L2", "BE", "web"), true},
		{"different type", baselineInfoFields("其它", "L2", "web"), baselineInfoFields("新业务需求", "L2", "web"), false},
		{"different complexity", baselineInfoFields("其它", "L2", "web"), baselineInfoFields("其它", "L3", "web"), false},
		{"different clients", baselineInfoFields("其它", "L2", "web"), baselineInfoFields("其它", "L2", "BE"), false},
		{"client exact strings", baselineInfoFields("其它", "L2", "web"), baselineInfoFields("其它", "L2", " web "), false},
		{"explicit blank strings", baselineInfoFields("", ""), &RequirementInfoFields{ClientTypes: []string{}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if sameRequirementInfoFields(tc.current, tc.expected) != tc.equal {
				t.Fatalf("current=%+v expected=%+v", tc.current, tc.expected)
			}
			data, err := bson.Marshal(ReviewConfirmation{ExpectedInfoFields: tc.expected})
			if err != nil {
				t.Fatal(err)
			}
			var restored ReviewConfirmation
			if err := bson.Unmarshal(data, &restored); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(restored.ExpectedInfoFields, tc.expected) {
				t.Fatalf("BSON null/empty baseline changed: %+v", restored.ExpectedInfoFields)
			}
			if _, err := bson.Raw(data).LookupErr("expectedInfoFields"); err != nil {
				t.Fatal("new confirmation must persist a baseline")
			}
		})
	}
	data, err := bson.Marshal(ReviewConfirmation{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bson.Raw(data).LookupErr("expectedInfoFields"); err == nil {
		t.Fatal("historical confirming documents must keep baseline absent")
	}
}

func TestInformationConfirmRejectsStaleInfoFieldsUnderLockAndRecoversBaseline(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		name, status                                string
		request, persisted                          *RequirementInfoFields
		loadedType, loadedComplexity, loadedClients any
		lockedType, lockedComplexity, lockedClients any
	}{
		{"complexity changed after form read", RoundPendingConfirm, baselineInfoFields("其它", "L2", "web"), nil, "其它", "L2", `{"web"}`, "其它", "L3", `{"web"}`},
		{"classification changed after form read", RoundPendingConfirm, baselineInfoFields("其它", "L2", "web"), nil, "其它", "L2", `{"web"}`, "业务流程优化", "L2", `{"web"}`},
		{"clients changed after form read", RoundPendingConfirm, baselineInfoFields("其它", "L2", "web"), nil, "其它", "L2", `{"web"}`, "其它", "L2", `{"BE"}`},
		{"legacy null became explicit empty", RoundPendingConfirm, nil, nil, nil, nil, nil, nil, nil, `{}`},
		{"retry uses stored baseline", RoundConfirming, baselineInfoFields("其它", "L3", "web"), baselineInfoFields("其它", "L2", "web"), "其它", "L3", `{"web"}`, "其它", "L3", `{"web"}`},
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
			columns := []string{"id", "requirement_id", "status", "review_type", "info_review_requirement_type", "info_review_complexity", "info_review_client_types"}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows(columns).AddRow("work", "req", "in_progress", TypeRequirementInfo, tc.loadedType, tc.loadedComplexity, tc.loadedClients))
			if tc.status == RoundConfirming {
				mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(false))
			}
			mock.ExpectQuery("SELECT id::text AS id, status FROM requirements").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req", "ACTIVE"))
			mock.ExpectBegin()
			mock.ExpectExec("source_guard").WithArgs("req").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("SELECT id::text AS id, status, info_review_requirement_type, info_review_complexity, info_review_client_types FROM requirements.*FOR UPDATE").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "info_review_requirement_type", "info_review_complexity", "info_review_client_types"}).AddRow("req", "ACTIVE", tc.lockedType, tc.lockedComplexity, tc.lockedClients))
			mock.ExpectRollback()
			mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(false))
			values := RequirementInfoValues{Sites: []string{"MAIN"}, Title: "Title", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "p", LeadBusinessID: "b"}
			round := bson.D{{Key: "roundId", Value: "round"}, {Key: "instanceId", Value: "instance"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: tc.status}, {Key: "manualReview", Value: true}}
			if tc.status == RoundConfirming {
				round = append(round, bson.E{Key: "confirmRequest", Value: ReviewConfirmation{ExpectedInfoFields: tc.persisted, ExpectedSites: sitesBaseline("MAIN"), ConfirmedValues: values, ConfirmedAt: time.Now()}})
			}
			responses := []bson.D{mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "round"}}), mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round)}
			if tc.status == RoundPendingConfirm {
				responses = append(responses, mtest.CreateSuccessResponse(bson.E{Key: "value", Value: round}), mtest.CreateSuccessResponse())
			}
			responses = append(responses, mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}), mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round), mtest.CreateSuccessResponse())
			mt.AddMockResponses(responses...)
			service := NewService(db, mt.DB, nil, time.Minute)
			service.SetConfirmationGuard(func(ctx context.Context, tx *gorm.DB, id string) error {
				return tx.WithContext(ctx).Exec("SELECT source_guard(?)", id).Error
			})
			wrote := false
			service.SetConfirmationWriter(func(context.Context, *gorm.DB, string, RequirementInfoValues, time.Time, string) (RequirementInfoValues, error) {
				wrote = true
				return RequirementInfoValues{}, errors.New("old draft reached writer")
			})
			_, err = service.Confirm(context.Background(), "work", "round", "actor", "Reviewer", values, &RequirementInfoContent{Title: "Title", Description: "Description"}, sitesBaseline("MAIN"), tc.request)
			typed, ok := IsReviewError(err)
			if wrote || !ok || typed.Code != "REVIEW_INFO_FIELDS_CHANGED" || typed.HTTPStatus != 409 {
				mt.Fatalf("stale values wrote/completed: wrote=%v error=%v", wrote, err)
			}
			var reverted, persisted bool
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName == "findAndModify" {
					baseline := event.Command.Lookup("update").Document().Lookup("$set").Document().Lookup("confirmRequest").Document().Lookup("expectedInfoFields")
					if _, ok := baseline.DocumentOK(); !ok {
						mt.Fatal("baseline not persisted before PostgreSQL write")
					}
					persisted = true
				}
				if event.CommandName == "update" {
					updates, _ := event.Command.Lookup("updates").Array().Values()
					status := updates[0].Document().Lookup("u").Document().Lookup("$set").Document().Lookup("status")
					if value, ok := status.StringValueOK(); ok {
						if value == RoundCompleted {
							mt.Fatal("conflict completed review")
						}
						if value == RoundPendingConfirm {
							reverted = true
						}
					}
				}
			}
			if !reverted || (tc.status == RoundPendingConfirm && !persisted) {
				mt.Fatal("confirmation recovery contract changed")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}
