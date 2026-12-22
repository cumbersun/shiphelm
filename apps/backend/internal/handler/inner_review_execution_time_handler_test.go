package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

type fakeReviewExecutionTimesGetter struct {
	value *types.ReviewExecutionTimes
	err   error
}

func (g fakeReviewExecutionTimesGetter) Get(string) (*types.ReviewExecutionTimes, error) {
	return g.value, g.err
}

func TestInnerReviewExecutionTimesHandlerReturnsContractEnvelope(t *testing.T) {
	started := int64(1788400000)
	handler := getInnerReviewExecutionTimesHandler(fakeReviewExecutionTimesGetter{value: &types.ReviewExecutionTimes{
		WorkItemID: "review-1", ReviewType: review.TypeRequirementInfo,
		Executions: []types.ReviewExecutionTime{{Status: "running", AttemptNo: 2, StartedAt: &started}},
	}})
	req := httptest.NewRequest(http.MethodGet, "/internal/v1/review-work-items/review-1/execution-times", nil)
	req = pathvar.WithVars(req, map[string]string{"work_item_id": "review-1"})
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body types.GetReviewExecutionTimesResp
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != 200 || body.Message != "success" || body.Data.WorkItemID != "review-1" || len(body.Data.Executions) != 1 {
		t.Fatalf("unexpected response: %+v", body)
	}
}

func TestInnerReviewExecutionTimesHandlerReturnsExplicitNotFoundMessage(t *testing.T) {
	handler := getInnerReviewExecutionTimesHandler(fakeReviewExecutionTimesGetter{
		err: review.NewError(404, "REVIEW_EXECUTION_NOT_FOUND", "review execution not found", false),
	})
	req := httptest.NewRequest(http.MethodGet, "/internal/v1/review-work-items/review-1/execution-times", nil)
	req = pathvar.WithVars(req, map[string]string{"work_item_id": "review-1"})
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body innerContractErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != 404 || body.Message != "未找到该工作项的审查执行记录" {
		t.Fatalf("unexpected response: %+v", body)
	}
}

func TestInnerReviewExecutionTimesHandlerRejectsMissingWorkItemID(t *testing.T) {
	handler := getInnerReviewExecutionTimesHandler(fakeReviewExecutionTimesGetter{err: errors.New("must not be called")})
	req := httptest.NewRequest(http.MethodGet, "/internal/v1/review-work-items//execution-times", nil)
	rec := httptest.NewRecorder()

	handler(rec, req.WithContext(context.Background()))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
