package logic

import (
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestApplyRequirementReviewResultPatchUpdatesReviewWorkItems(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()

	const requirementID = "req-1"
	mock.ExpectExec(`UPDATE work_items AS wi\s+SET review_result = \$1, updated_at = \$2\s+FROM requirement_nodes AS rn`).
		WithArgs("passed", sqlmock.AnyArg(), requirementID, requirementID).
		WillReturnResult(sqlmock.NewResult(0, 2))

	err := l.applyRequirementReviewResultPatch(requirementID, types.NullableString{Set: true, Value: "passed"})
	if err != nil {
		t.Fatalf("applyRequirementReviewResultPatch: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplyRequirementReviewResultPatchClearsWithNullOrUnreviewed(t *testing.T) {
	for _, body := range []string{`{"reviewResult":null}`, `{"reviewResult":"unreviewed"}`} {
		t.Run(body, func(t *testing.T) {
			l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
			defer closeDB()

			var req types.LifecyclePatchRequirementRequest
			if err := json.Unmarshal([]byte(body), &req); err != nil {
				t.Fatal(err)
			}
			mock.ExpectExec(`UPDATE work_items AS wi\s+SET review_result = \$1, updated_at = \$2\s+FROM requirement_nodes AS rn`).
				WithArgs(nil, sqlmock.AnyArg(), "req-1", "req-1").
				WillReturnResult(sqlmock.NewResult(0, 1))

			if err := l.applyRequirementReviewResultPatch("req-1", req.ReviewResult); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestApplyRequirementReviewResultPatchRejectsInvalidValue(t *testing.T) {
	l, _, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	err := l.applyRequirementReviewResultPatch("req-1", types.NullableString{Set: true, Value: "legacy"})
	if err == nil || !strings.Contains(err.Error(), "invalid reviewResult") {
		t.Fatalf("got %v", err)
	}
}

func TestApplyRequirementReviewResultPatchRequiresTargetWhenSettingConclusion(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	mock.ExpectExec(`UPDATE work_items AS wi\s+SET review_result = \$1, updated_at = \$2\s+FROM requirement_nodes AS rn`).
		WithArgs("failed", sqlmock.AnyArg(), "req-1", "req-1").
		WillReturnResult(sqlmock.NewResult(0, 0))

	err := l.applyRequirementReviewResultPatch("req-1", types.NullableString{Set: true, Value: "failed"})
	if err == nil || !strings.Contains(err.Error(), "没有可更新的外审任务") {
		t.Fatalf("got %v", err)
	}
}

func TestLifecyclePatchRequirementRequestUnmarshalsReviewResult(t *testing.T) {
	var req types.LifecyclePatchRequirementRequest
	if err := json.Unmarshal([]byte(`{"reviewResult":"failed"}`), &req); err != nil {
		t.Fatal(err)
	}
	if !req.ReviewResult.Set || req.ReviewResult.Null || req.ReviewResult.Value != "failed" {
		t.Fatalf("%+v", req.ReviewResult)
	}
}
