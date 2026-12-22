package review

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRequirementInfoSitesValidationContract(t *testing.T) {
	for _, tc := range []struct {
		name, sites string
		valid       bool
	}{
		{"multiple sites", `["MAIN","AU"]`, true},
		{"not involved", `["NONE"]`, true},
		{"all actual sites", `["MAIN","AU","TR","UK","BS","BR","AE","JP","EU","MG","VN"]`, true},
		{"missing", `null`, false}, {"empty", `[]`, false},
		{"invalid", `["UNKNOWN"]`, false}, {"duplicate", `["AU","AU"]`, false},
		{"exclusive", `["NONE","MAIN"]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"title":"Title","description":"Description","priority":"P2","complexity":"L2","requirementType":"其它","clientTypes":["web"],"projectId":"p","leadBusinessId":"b","sites":` + tc.sites + `}`
			var values RequirementInfoValues
			if err := json.Unmarshal([]byte(raw), &values); err != nil {
				t.Fatal(err)
			}
			err := ValidateSites(NormalizeRequirementInfoValues(values).Sites, true)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}

func TestHistoricalInformationSitesUsesEmptyJSONArray(t *testing.T) {
	payload, err := json.Marshal(ToReviewConfirmationResponse(&ReviewConfirmation{}))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		ConfirmedValues map[string]any `json:"confirmedValues"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	value, present := body.ConfirmedValues["sites"]
	if _, ok := value.([]any); !present || !ok {
		t.Fatalf("sites=%#v, present=%v; want []", value, present)
	}
}

func TestCurrentInformationSitesIsLiveWithoutChangingOtherFields(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, status := range []string{"pending", "in_progress", "completed"} {
		mt.Run(status, func(mt *mtest.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type", "info_review_sites"}).AddRow("work", "req", status, TypeRequirementInfo, `{"AU","JP"}`))
			if status != "pending" {
				mt.AddMockResponses(
					mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "round"}, {Key: "status", Value: InstanceCompleted}}),
					mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, bson.D{{Key: "roundId", Value: "round"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundCompleted}, {Key: "manualReview", Value: true}, {Key: "sourceSnapshot", Value: bson.M{"editableFields": bson.M{"complexity": "L1", "sites": bson.A{"MAIN"}}}}, {Key: "confirmation", Value: bson.M{"confirmedValues": bson.M{"complexity": "L2", "sites": bson.A{"TR"}}}}}),
				)
			}
			current, err := NewService(db, mt.DB, nil, time.Minute).GetCurrent(context.Background(), "work", true, true)
			if err != nil {
				mt.Fatal(err)
			}
			response := ToCurrentReviewResponse(current)
			if fmt.Sprint(response.LatestSites) != "[AU JP]" {
				mt.Fatalf("latest=%+v", response.LatestSites)
			}
			if status != "pending" {
				if response.SourceSnapshot.EditableFields.Complexity != "L1" || response.Confirmation.ConfirmedValues.Complexity != "L2" || response.SourceSnapshot.EditableFields.Sites[0] != "MAIN" || response.Confirmation.ConfirmedValues.Sites[0] != "TR" || response.ReviewStatus != InstanceCompleted {
					mt.Fatalf("history/status changed: %+v", response)
				}
			}
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName != "find" {
					mt.Fatalf("read must not modify review: %s", event.CommandName)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

func TestInformationSnapshotAddsOnlyPersistedSites(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT r.id").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "title", "info_review_sites"}).AddRow("req", "Title", `{"AU","VN"}`))
	mock.ExpectQuery("FROM requirement_business rb").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
	mock.ExpectQuery("FROM requirement_participants rp").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
	snapshot, err := BuildSourceSnapshot(context.Background(), db, "req", map[string]any{"complexity": "L1", "requirementType": "其它", "clientTypes": []string{"web"}})
	if err != nil {
		t.Fatal(err)
	}
	values := snapshot.EditableFields
	if values.Complexity != "L1" || values.RequirementType != "其它" || fmt.Sprint(values.ClientTypes) != "[web]" || fmt.Sprint(values.Sites) != "[AU VN]" {
		t.Fatalf("snapshot=%+v", values)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInformationConfirmationSitesBSONPreservesLegacyOmission(t *testing.T) {
	raw, err := bson.Marshal(bson.M{"confirmedValues": bson.M{"title": "legacy"}})
	if err != nil {
		t.Fatal(err)
	}
	var legacy ReviewConfirmation
	if err := bson.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	legacy.ConfirmedValues = NormalizeRequirementInfoValues(legacy.ConfirmedValues)
	if legacy.ConfirmedValues.Sites != nil {
		t.Fatalf("legacy omitted sites=%#v", legacy.ConfirmedValues.Sites)
	}
	raw, err = bson.Marshal(ReviewConfirmation{ConfirmedValues: RequirementInfoValues{Sites: []string{}}})
	if err != nil {
		t.Fatal(err)
	}
	var explicit ReviewConfirmation
	if err := bson.Unmarshal(raw, &explicit); err != nil {
		t.Fatal(err)
	}
	if explicit.ConfirmedValues.Sites == nil {
		t.Fatal("explicit empty sites lost across BSON")
	}
}

func TestNewInformationReviewSitesRequiredOnSubmit(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("missing sites rejected without writes", func(mt *mtest.T) {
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
		values := RequirementInfoValues{Title: "Title", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "p", LeadBusinessID: "b"}
		_, err = NewService(db, mt.DB, nil, time.Minute).Confirm(context.Background(), "work", "round", "actor", "Reviewer", values, &RequirementInfoContent{Title: "Title", Description: "Description"}, sitesBaseline())
		typed, ok := IsReviewError(err)
		if !ok || typed.Code != "VALIDATION_FAILED" || typed.HTTPStatus != 400 {
			mt.Fatalf("error=%v", err)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "find" {
				mt.Fatalf("invalid request mutated review: %s", event.CommandName)
			}
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
	})
}

func TestStoredHistoricalInformationConfirmationCanRecoverWithoutSites(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("stored confirmation missing sites", func(mt *mtest.T) {
		sqlDB, mock, err := sqlmock.New()
		if err != nil {
			mt.Fatal(err)
		}
		defer sqlDB.Close()
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			mt.Fatal(err)
		}
		mock.ExpectQuery("FROM work_items wi").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type", "info_review_sites"}).AddRow("work", "req", "completed", TypeRequirementInfo, `{"AU"}`))
		mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(true))
		original := RequirementInfoValues{Title: "Legacy", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "p", LeadBusinessID: "b"}
		round := bson.D{{Key: "roundId", Value: "round"}, {Key: "instanceId", Value: "instance"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundConfirming}, {Key: "manualReview", Value: true}, {Key: "confirmRequest", Value: ReviewConfirmation{ConfirmedValues: original}}}
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "round"}}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
			mtest.CreateSuccessResponse(), mtest.CreateSuccessResponse(),
		)
		got, err := NewService(db, mt.DB, nil, time.Minute).Confirm(context.Background(), "work", "round", "actor", "Reviewer", original, nil, nil)
		if err != nil {
			mt.Fatal(err)
		}
		if got.ConfirmedValues.Sites != nil || got.ConfirmedValues.Title != "Legacy" {
			mt.Fatalf("historical confirmation rewritten: %+v", got)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
	})
}
