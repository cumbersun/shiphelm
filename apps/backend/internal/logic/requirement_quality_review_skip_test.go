package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

type qualitySkipArtifactRepo struct {
	repo.TaskArtifactRepository
	records []repo.ArtifactRecord
	err     error
}

func TestQualityReconcileRecoversMissingPRDOnlyWithoutMarkdown(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		name     string
		code     string
		trigger  bool
		records  []repo.ArtifactRecord
		wantPass bool
	}{
		{name: "previous regression recovers", code: "QUALITY_PRD_REQUIRED", trigger: true, wantPass: true},
		{name: "uploaded Markdown still blocks", code: "QUALITY_PRD_REQUIRED", trigger: true, records: []repo.ArtifactRecord{{ID: "input", WorkItemID: "source", ArtifactType: "WORK_ITEM_INPUT", ArtifactKind: "FILE", FileName: "prd.md"}}},
		{name: "AI failure still blocks", code: "AI_DISABLED", trigger: true},
		{name: "inactive requirement does not recover", code: "QUALITY_PRD_REQUIRED"},
	} {
		mt.Run(tc.name, func(mt *mtest.T) {
			svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(mt.T)
			defer closeDB()
			svcCtx.TaskArtifactRepo = qualitySkipArtifactRepo{records: tc.records}
			logic := &RequirementQualityReviewLogic{ctx: context.Background(), svcCtx: svcCtx, store: review.NewQualityMongoStore(mt.DB)}
			now := time.Now().UTC().Truncate(time.Millisecond)
			source := qualitySourceRow{ID: "source", Status: "completed", CompletedAt: &now}
			unit := review.QualityReviewUnit{UnitID: "unit", ReviewWorkItemID: "review", SourceWorkItemID: "source", CycleID: "cycle", SourceCompletionVersion: qualityCompletionVersion(source), Status: review.QualityFailed, Error: &review.QualityReviewError{Code: tc.code}}
			mock.ExpectQuery(`(?s)SELECT id, title,.*FROM work_items`).WithArgs("source").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "completed_at"}).AddRow("source", "completed", now))
			updated := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
			mt.AddMockResponses(updated, recoveryMongoCursor(mt, review.QualityUnitsCollection, unit))
			status := "in_progress"
			if tc.wantPass {
				status = "completed"
				passed := unit
				passed.Status, passed.AutoPassReason, passed.Error = review.QualityPassed, "FINAL_NOT_FOUND", nil
				mt.AddMockResponses(updated, recoveryMongoCursor(mt, review.QualityUnitsCollection, passed))
				mock.ExpectExec(`(?s)UPDATE work_items`).WithArgs(status, status, sqlmock.AnyArg(), status, sqlmock.AnyArg(), sqlmock.AnyArg(), "review").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery(`(?s)SELECT requirement_id.*FROM work_items`).WithArgs("review").WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))
			}
			mock.ExpectExec(`(?s)UPDATE work_items`).WithArgs(status, status, sqlmock.AnyArg(), status, sqlmock.AnyArg(), sqlmock.AnyArg(), "review").WillReturnResult(sqlmock.NewResult(0, 1))
			if tc.wantPass {
				mock.ExpectQuery(`(?s)SELECT requirement_id.*FROM work_items`).WithArgs("review").WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))
			}
			got, _, err := logic.reconcile(&qualityParentRow{ID: "review", SourceWorkItemID: "source"}, tc.trigger, "actor", "")
			if err != nil {
				mt.Fatal(err)
			}
			if (got.Status == review.QualityPassed) != tc.wantPass {
				mt.Fatalf("unexpected review status: %+v", got)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

func (f qualitySkipArtifactRepo) ListByWorkItem(_ context.Context, sourceID, artifactType string) ([]repo.ArtifactRecord, error) {
	if sourceID != "source" {
		return nil, errors.New("unexpected source task")
	}
	var records []repo.ArtifactRecord
	for _, record := range f.records {
		if artifactType == "" || record.ArtifactType == artifactType {
			records = append(records, record)
		}
	}
	return records, f.err
}

func TestQualityStartCycleSkipsOnlyWhenNoMarkdownExists(t *testing.T) {
	file := func(id, kind, name string) repo.ArtifactRecord {
		return repo.ArtifactRecord{ID: id, WorkItemID: "source", ArtifactType: kind, ArtifactKind: "FILE", FileName: name}
	}
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		name        string
		records     []repo.ArtifactRecord
		reason      string
		code        string
		missingRepo bool
	}{
		{name: "no artifacts", reason: "FINAL_NOT_FOUND"},
		{name: "non Markdown final", records: []repo.ArtifactRecord{file("pdf", "FINAL", "prd.pdf")}, reason: "UNSUPPORTED_ARTIFACT_TYPE"},
		{name: "Markdown link is not a file", records: []repo.ArtifactRecord{{ID: "link", ArtifactType: "FINAL", ArtifactKind: "LINK", FileName: "prd.md"}}, reason: "UNSUPPORTED_ARTIFACT_TYPE"},
		{name: "single final still requires AI", records: []repo.ArtifactRecord{file("prd", "FINAL", "prd.md")}, code: "AI_DISABLED"},
		{name: "multiple finals require selection", records: []repo.ArtifactRecord{file("prd", "FINAL", "prd.md"), file("design", "FINAL", "design.md")}, code: "QUALITY_PRD_SELECTION_REQUIRED"},
		{name: "uploaded Markdown must not be skipped", records: []repo.ArtifactRecord{file("input", "WORK_ITEM_INPUT", "prd.md")}, code: "QUALITY_PRD_REQUIRED"},
		{name: "draft Markdown must not be skipped", records: []repo.ArtifactRecord{file("draft", "DRAFT", "prd.md")}, code: "QUALITY_PRD_REQUIRED"},
		{name: "PDF final with uploaded Markdown", records: []repo.ArtifactRecord{file("pdf", "FINAL", "prd.pdf"), file("input", "WORK_ITEM_INPUT", "prd.md")}, code: "QUALITY_PRD_REQUIRED"},
		{name: "artifact storage unavailable still blocks", missingRepo: true, code: "ARTIFACT_STORAGE_UNAVAILABLE"},
	} {
		mt.Run(tc.name, func(mt *mtest.T) {
			svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(mt.T)
			defer closeDB()
			svcCtx.TaskArtifactRepo = qualitySkipArtifactRepo{records: tc.records}
			if tc.missingRepo {
				svcCtx.TaskArtifactRepo = nil
			}
			logic := &RequirementQualityReviewLogic{ctx: context.Background(), svcCtx: svcCtx, store: review.NewQualityMongoStore(mt.DB)}
			unit := review.QualityReviewUnit{UnitID: "unit", ReviewWorkItemID: "review", SourceWorkItemID: "source", Status: review.QualityWaitingSource}
			started := unit
			started.CycleID, started.SourceCompletionVersion, started.Status = "cycle", "v1", review.QualityWaitingAI
			updated := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
			mt.AddMockResponses(recoveryMongoCursor(mt, review.QualityUnitsCollection, unit), updated,
				recoveryMongoCursor(mt, review.QualityUnitsCollection, started), updated)
			status := "in_progress"
			if tc.reason != "" {
				status = "completed"
			}
			mock.ExpectExec(`(?s)UPDATE work_items`).WithArgs(status, status, sqlmock.AnyArg(), status, sqlmock.AnyArg(), sqlmock.AnyArg(), "review").WillReturnResult(sqlmock.NewResult(0, 1))
			if status == "completed" {
				mock.ExpectQuery(`(?s)SELECT requirement_id.*FROM work_items`).WithArgs("review").WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))
			}
			if err := logic.startCycle(&unit, &qualitySourceRow{ID: "source", Status: "completed"}, "v1", "actor", ""); err != nil {
				mt.Fatal(err)
			}
			var finalSet bson.M
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName == "update" {
					var command struct {
						Updates []struct {
							Update bson.M `bson:"u"`
						} `bson:"updates"`
					}
					if err := bson.Unmarshal(event.Command, &command); err != nil {
						mt.Fatal(err)
					}
					finalSet = command.Updates[0].Update["$set"].(bson.M)
				}
			}
			if tc.reason != "" {
				if finalSet["status"] != review.QualityPassed || finalSet["autoPassReason"] != tc.reason || finalSet["workingArtifact"] != nil {
					mt.Fatalf("expected automatic pass without a selected PRD, got %+v", finalSet)
				}
			} else if finalSet["status"] != review.QualityFailed || finalSet["error"].(bson.M)["code"] != tc.code {
				mt.Fatalf("expected blocking failure %s, got %+v", tc.code, finalSet)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

func TestQualityStartCycleArtifactLookupFailureDoesNotPass(t *testing.T) {
	svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	failure := errors.New("artifact lookup failed")
	svcCtx.TaskArtifactRepo = qualitySkipArtifactRepo{err: failure}
	// No Mongo store or SQL write is available: a lookup error must propagate
	// before either the review cycle or the task status can change.
	logic := &RequirementQualityReviewLogic{ctx: context.Background(), svcCtx: svcCtx}
	if err := logic.startCycle(&review.QualityReviewUnit{}, &qualitySourceRow{ID: "source"}, "v1", "actor", ""); !errors.Is(err, failure) {
		t.Fatalf("artifact lookup failure was swallowed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
