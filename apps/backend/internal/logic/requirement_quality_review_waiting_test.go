package logic

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

type qualityWaitingArtifactRepo struct {
	qualitySkipArtifactRepo
	calls []string
}

func (f *qualityWaitingArtifactRepo) ListByWorkItem(ctx context.Context, sourceID, artifactType string) ([]repo.ArtifactRecord, error) {
	f.calls = append(f.calls, artifactType)
	return f.qualitySkipArtifactRepo.ListByWorkItem(ctx, sourceID, artifactType)
}

func TestQualityReconcileRechecksMaterialsWhileWaitingForSelection(t *testing.T) {
	file := func(id, kind, name string) repo.ArtifactRecord {
		return repo.ArtifactRecord{ID: id, WorkItemID: "source", ArtifactType: kind, ArtifactKind: "FILE", FileName: name}
	}
	lookupErr := errors.New("artifact lookup unavailable")
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		name          string
		records       []repo.ArtifactRecord
		initial       bool
		inactive      bool
		incomplete    bool
		lookupErr     error
		initialStatus string
		failureCode   string
		passReason    string
		wantLookups   []string
	}{
		{name: "removed last material automatically passes", passReason: "FINAL_NOT_FOUND", wantLookups: []string{"FINAL", ""}},
		{name: "new completion still automatically passes", initial: true, passReason: "FINAL_NOT_FOUND", wantLookups: []string{"FINAL", ""}},
		{name: "only unsupported final automatically passes", records: []repo.ArtifactRecord{file("pdf", "FINAL", "prd.pdf")}, passReason: "UNSUPPORTED_ARTIFACT_TYPE", wantLookups: []string{"FINAL", ""}},
		{name: "Markdown still waits for selection", records: []repo.ArtifactRecord{file("prd", "FINAL", "prd.md")}, wantLookups: []string{"FINAL"}},
		{name: "multiple Markdown files still wait for selection", records: []repo.ArtifactRecord{file("prd", "FINAL", "prd.md"), file("design", "FINAL", "design.md")}, wantLookups: []string{"FINAL"}},
		{name: "Lark document still waits for selection", records: []repo.ArtifactRecord{{ID: "lark", WorkItemID: "source", ArtifactType: "FINAL", ArtifactKind: "LINK", SourceURL: "https://example.feishu.cn/docx/prdToken"}}, wantLookups: []string{"FINAL"}},
		{name: "uploaded Markdown still blocks automatic pass", records: []repo.ArtifactRecord{file("input", "WORK_ITEM_INPUT", "prd.md")}, failureCode: "QUALITY_PRD_REQUIRED", wantLookups: []string{"FINAL", "", ""}},
		{name: "draft Markdown still blocks automatic pass", records: []repo.ArtifactRecord{file("draft", "DRAFT", "prd.md")}, failureCode: "QUALITY_PRD_REQUIRED", wantLookups: []string{"FINAL", "", ""}},
		{name: "incomplete source still waits", incomplete: true},
		{name: "inactive requirement does not start a cycle", inactive: true},
		{name: "passed review does not start another cycle", initialStatus: review.QualityPassed},
		{name: "real AI failure still blocks", initialStatus: review.QualityFailed},
		{name: "lookup failure does not automatically pass", lookupErr: lookupErr, wantLookups: []string{"FINAL"}},
	} {
		mt.Run(tc.name, func(mt *mtest.T) {
			svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(mt.T)
			defer closeDB()
			artifacts := &qualityWaitingArtifactRepo{qualitySkipArtifactRepo: qualitySkipArtifactRepo{records: tc.records, err: tc.lookupErr}}
			svcCtx.TaskArtifactRepo = artifacts
			logic := &RequirementQualityReviewLogic{ctx: context.Background(), svcCtx: svcCtx, store: review.NewQualityMongoStore(mt.DB)}
			completedAt := time.Date(2026, 11, 11, 15, 31, 44, 276683000, time.UTC)
			source := qualitySourceRow{ID: "source", Status: "completed", CompletedAt: &completedAt}
			if tc.incomplete {
				source.Status, source.CompletedAt = "pending", nil
			}
			unit := review.QualityReviewUnit{
				UnitID: "unit", ReviewWorkItemID: "review", SourceWorkItemID: "source",
				Status: review.QualityWaitingSource, SourceCompletionVersion: qualityCompletionVersion(source),
			}
			if tc.initial {
				unit.SourceCompletionVersion = ""
			}
			if tc.initialStatus != "" {
				unit.Status, unit.CycleID = tc.initialStatus, "existing-cycle"
				if tc.initialStatus == review.QualityFailed {
					unit.Error = &review.QualityReviewError{Code: "AI_DISABLED"}
				}
			}
			mock.ExpectQuery(`(?s)SELECT id, title,.*FROM work_items`).WithArgs("source").
				WillReturnRows(sqlmock.NewRows([]string{"id", "status", "completed_at"}).AddRow(source.ID, source.Status, source.CompletedAt))
			updated := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
			mt.AddMockResponses(updated, recoveryMongoCursor(mt, review.QualityUnitsCollection, unit))

			wantStatus, wantTaskStatus := unit.Status, "pending"
			if tc.initialStatus == review.QualityPassed {
				wantTaskStatus = "completed"
			} else if tc.initialStatus == review.QualityFailed {
				wantTaskStatus = "in_progress"
			}
			if tc.passReason != "" || tc.failureCode != "" {
				started := unit
				started.Status, started.CycleID = review.QualityWaitingAI, "new-cycle"
				started.SourceCompletionVersion = qualityCompletionVersion(source)
				final := started
				if tc.passReason != "" {
					wantStatus, wantTaskStatus = review.QualityPassed, "completed"
					final.Status, final.AutoPassReason = wantStatus, tc.passReason
				} else {
					wantStatus, wantTaskStatus = review.QualityFailed, "in_progress"
					final.Status, final.Error = wantStatus, &review.QualityReviewError{Code: tc.failureCode}
				}
				mt.AddMockResponses(recoveryMongoCursor(mt, review.QualityUnitsCollection, unit), updated,
					recoveryMongoCursor(mt, review.QualityUnitsCollection, started), updated,
					recoveryMongoCursor(mt, review.QualityUnitsCollection, final))
				expectQualityWaitingTaskStatus(mock, wantTaskStatus)
			} else if !tc.inactive && !tc.incomplete && tc.lookupErr == nil && tc.initialStatus == "" {
				mt.AddMockResponses(recoveryMongoCursor(mt, review.QualityUnitsCollection, unit))
			}
			if tc.lookupErr == nil {
				expectQualityWaitingTaskStatus(mock, wantTaskStatus)
			}

			got, _, err := logic.reconcile(&qualityParentRow{ID: "review", SourceWorkItemID: "source"}, !tc.inactive, "actor", "")
			if tc.lookupErr != nil {
				if !errors.Is(err, tc.lookupErr) {
					mt.Fatalf("lookup failure = %v, want %v", err, tc.lookupErr)
				}
			} else {
				if err != nil {
					mt.Fatal(err)
				}
				if got.Status != wantStatus || got.AutoPassReason != tc.passReason {
					mt.Fatalf("review = %+v, want status %s reason %s", got, wantStatus, tc.passReason)
				}
				if wantStatus == review.QualityWaitingSource && got.CycleID != "" {
					mt.Fatalf("waiting review must not start AI: %+v", got)
				}
			}
			if !reflect.DeepEqual(artifacts.calls, tc.wantLookups) {
				mt.Fatalf("artifact lookups = %v, want %v", artifacts.calls, tc.wantLookups)
			}
			updates := 0
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName == "update" {
					updates++
				}
			}
			wantUpdates := 1 // EnsureUnit only; a waiting selection must not launch AI.
			if tc.passReason != "" || tc.failureCode != "" {
				wantUpdates = 3 // EnsureUnit, StartCycle, then the existing pass/failure path.
			}
			if updates != wantUpdates {
				mt.Fatalf("Mongo updates = %d, want %d", updates, wantUpdates)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

func expectQualityWaitingTaskStatus(mock sqlmock.Sqlmock, status string) {
	mock.ExpectExec(`(?s)UPDATE work_items`).
		WithArgs(status, status, sqlmock.AnyArg(), status, sqlmock.AnyArg(), sqlmock.AnyArg(), "review").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if status == "completed" {
		mock.ExpectQuery(`(?s)SELECT requirement_id.*FROM work_items`).WithArgs("review").
			WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))
	}
}
