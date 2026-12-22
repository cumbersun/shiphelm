package review

import (
	"context"
	"encoding/json"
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

func TestInformationConfirmRejectsStaleSitesAtLockedRequirement(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, status := range []string{RoundPendingConfirm, RoundConfirming} {
		mt.Run(status+" sidebar changed MAIN to AU after form loaded", func(mt *mtest.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type", "info_review_sites"}).AddRow("work", "req", "in_progress", TypeRequirementInfo, `{"MAIN"}`))
			if status == RoundConfirming {
				mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(false))
			}
			mock.ExpectQuery("SELECT id::text AS id, status FROM requirements").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req", "ACTIVE"))
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id::text AS id, status.*FROM requirements.*FOR UPDATE").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "info_review_sites"}).AddRow("req", "ACTIVE", `{"AU"}`))
			mock.ExpectQuery("SELECT info_review_sites FROM requirements").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"info_review_sites"}).AddRow(`{"AU"}`))
			mock.ExpectRollback()
			mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(false))
			round := bson.D{{Key: "roundId", Value: "round"}, {Key: "instanceId", Value: "instance"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: status}, {Key: "manualReview", Value: true}}
			if status == RoundConfirming {
				round = append(round, bson.E{Key: "confirmRequest", Value: ReviewConfirmation{ExpectedSites: sitesBaseline("MAIN"), ExpectedContent: &RequirementInfoContent{Title: "Title", Description: "Description"}, ConfirmedValues: RequirementInfoValues{Sites: []string{"MAIN"}}, ConfirmedAt: time.Now()}})
			}
			responses := []bson.D{
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "round"}}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
			}
			if status == RoundPendingConfirm {
				responses = append(responses, mtest.CreateSuccessResponse(bson.E{Key: "value", Value: round}), mtest.CreateSuccessResponse())
			}
			responses = append(responses,
				mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round), mtest.CreateSuccessResponse(),
			)
			mt.AddMockResponses(responses...)
			service := NewService(db, mt.DB, nil, time.Minute)
			wrote := false
			service.SetConfirmationWriter(func(context.Context, *gorm.DB, string, RequirementInfoValues, time.Time, string) (RequirementInfoValues, error) {
				wrote = true
				return RequirementInfoValues{}, errors.New("old form reached requirement writer")
			})
			values := RequirementInfoValues{Sites: []string{"MAIN"}, Title: "Title", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "p", LeadBusinessID: "b"}
			baseline := sitesBaseline("MAIN")
			if status == RoundConfirming {
				// A retry may send a newer baseline, but recovery must use the persisted one.
				baseline = sitesBaseline("AU")
			}
			_, err = service.Confirm(context.Background(), "work", "round", "actor", "Reviewer", values, &RequirementInfoContent{Title: "Title", Description: "Description"}, baseline)
			typed, ok := IsReviewError(err)
			if wrote || !ok || typed.HTTPStatus != 409 || typed.Code != "REVIEW_SITES_CHANGED" {
				mt.Fatalf("stale sites must not write/complete: wrote=%v, error=%v", wrote, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
			var reverted bool
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName != "update" {
					continue
				}
				updates, _ := event.Command.Lookup("updates").Array().Values()
				statusValue := updates[0].Document().Lookup("u").Document().Lookup("$set").Document().Lookup("status")
				if value, ok := statusValue.StringValueOK(); ok {
					if value == RoundCompleted {
						mt.Fatal("conflict must not complete Mongo review")
					}
					if value == RoundPendingConfirm {
						reverted = true
					}
				}
			}
			if !reverted {
				mt.Fatal("conflict must revert to pending confirmation")
			}
		})
	}
}

func sitesBaseline(values ...string) *[]string {
	sites := append([]string{}, values...)
	return &sites
}

func TestInformationSitesBaselineRequestAndBSONContract(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       *[]string
	}{
		{"omitted", `{}`, nil},
		{"null", `{"expectedSites":null}`, nil},
		{"historical empty", `{"expectedSites":[]}`, sitesBaseline()},
		{"selected", `{"expectedSites":["MAIN","AU"]}`, sitesBaseline("MAIN", "AU")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request ConfirmReviewRequest
			if err := json.Unmarshal([]byte(tc.body), &request); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(request.ExpectedSites, tc.want) {
				t.Fatalf("request baseline=%#v, want %#v", request.ExpectedSites, tc.want)
			}
			raw, err := bson.Marshal(ReviewConfirmation{ExpectedSites: request.ExpectedSites})
			if err != nil {
				t.Fatal(err)
			}
			var confirmation ReviewConfirmation
			if err := bson.Unmarshal(raw, &confirmation); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(confirmation.ExpectedSites, tc.want) {
				t.Fatalf("stored recovery baseline=%#v, want %#v", confirmation.ExpectedSites, tc.want)
			}
			if tc.want == nil {
				if _, err := bson.Raw(raw).LookupErr("expectedSites"); err == nil {
					t.Fatal("legacy omission should stay absent in BSON")
				}
			} else if _, ok := bson.Raw(raw).Lookup("expectedSites").ArrayOK(); !ok {
				t.Fatal("expected sites must persist as BSON array, including []")
			}
		})
	}
}

func TestInformationConfirmRequiresSitesBaselineBeforeStarting(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("legacy open page must refresh", func(mt *mtest.T) {
		sqlDB, mock, err := sqlmock.New()
		if err != nil {
			mt.Fatal(err)
		}
		defer sqlDB.Close()
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			mt.Fatal(err)
		}
		mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type"}).AddRow("work", "req", "in_progress", TypeRequirementInfo))
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "round"}}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, bson.D{{Key: "roundId", Value: "round"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualReview", Value: true}}),
		)
		values := RequirementInfoValues{Sites: []string{"MAIN"}, Title: "Title", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "p", LeadBusinessID: "b"}
		_, err = NewService(db, mt.DB, nil, time.Minute).Confirm(context.Background(), "work", "round", "actor", "Reviewer", values, &RequirementInfoContent{Title: "Title", Description: "Description"}, nil)
		typed, ok := IsReviewError(err)
		if !ok || typed.Code != "REVIEW_SITES_CHANGED" || typed.HTTPStatus != 409 || typed.Message != "所属站点已被修改，请刷新后重新确认" {
			mt.Fatalf("expected localized conflict, error=%v", err)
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

func TestInformationConfirmAcceptsSitesBaselineAndPersistsIt(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		name    string
		current any
		base    *[]string
	}{
		{"historic NULL", nil, sitesBaseline()},
		{"explicit empty", `{}`, sitesBaseline()},
		{"same set different order", `{"MAIN","AU"}`, sitesBaseline("AU", "MAIN")},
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
			mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type"}).AddRow("work", "req", "in_progress", TypeRequirementInfo))
			mock.ExpectQuery("SELECT id::text AS id, status FROM requirements").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req", "ACTIVE"))
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id::text AS id, status.*FROM requirements.*FOR UPDATE").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req", "ACTIVE"))
			mock.ExpectQuery("SELECT info_review_sites FROM requirements").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"info_review_sites"}).AddRow(tc.current))
			mock.ExpectQuery("SELECT title, COALESCE").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"title", "description"}).AddRow("Title", "Description"))
			mock.ExpectExec("UPDATE work_items SET status = 'completed'").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("INSERT INTO audit_logs").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			round := bson.D{{Key: "roundId", Value: "round"}, {Key: "instanceId", Value: "instance"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualReview", Value: true}}
			mt.AddMockResponses(
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "round"}}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
				mtest.CreateSuccessResponse(bson.E{Key: "value", Value: round}), mtest.CreateSuccessResponse(),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
				mtest.CreateSuccessResponse(), mtest.CreateSuccessResponse(),
			)
			service := NewService(db, mt.DB, nil, time.Minute)
			values := RequirementInfoValues{Sites: []string{"TR"}, Title: "Title", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "p", LeadBusinessID: "b"}
			wrote := false
			service.SetConfirmationWriter(func(_ context.Context, _ *gorm.DB, _ string, got RequirementInfoValues, _ time.Time, _ string) (RequirementInfoValues, error) {
				wrote = true
				return got, nil
			})
			confirmation, err := service.Confirm(context.Background(), "work", "round", "actor", "Reviewer", values, &RequirementInfoContent{Title: "Title", Description: "Description"}, tc.base)
			if err != nil || !wrote || !reflect.DeepEqual(confirmation.ConfirmedValues.Sites, []string{"TR"}) || !reflect.DeepEqual(confirmation.ExpectedSites, tc.base) {
				mt.Fatalf("confirmation=%+v, wrote=%v, error=%v", confirmation, wrote, err)
			}
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName != "findAndModify" {
					continue
				}
				stored := event.Command.Lookup("update").Document().Lookup("$set").Document().Lookup("confirmRequest").Document().Lookup("expectedSites")
				array, ok := stored.ArrayOK()
				if !ok {
					mt.Fatal("baseline must be persisted before PostgreSQL confirmation")
				}
				var actual []string
				if err := bson.UnmarshalValue(stored.Type, array, &actual); err != nil || !reflect.DeepEqual(actual, *tc.base) {
					mt.Fatalf("persisted baseline=%#v, error=%v", actual, err)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}
