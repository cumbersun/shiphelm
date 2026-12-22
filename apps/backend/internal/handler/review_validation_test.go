package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"gateai_aicp/apps/backend/internal/review"
)

func TestParseReviewPagination(t *testing.T) {
	tests := []struct {
		name       string
		query      url.Values
		wantOffset int
		wantLimit  int
		wantError  bool
	}{
		{name: "defaults", query: url.Values{}, wantOffset: 0, wantLimit: 20},
		{name: "explicit", query: url.Values{"offset": {"5"}, "limit": {"100"}}, wantOffset: 5, wantLimit: 100},
		{name: "invalid offset", query: url.Values{"offset": {"abc"}}, wantError: true},
		{name: "negative offset", query: url.Values{"offset": {"-1"}}, wantError: true},
		{name: "zero limit", query: url.Values{"limit": {"0"}}, wantError: true},
		{name: "limit too large", query: url.Values{"limit": {"101"}}, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			offset, limit, err := parseReviewPagination(test.query)
			if (err != nil) != test.wantError {
				t.Fatalf("error = %v, wantError = %v", err, test.wantError)
			}
			if err == nil && (offset != test.wantOffset || limit != test.wantLimit) {
				t.Fatalf("pagination = (%d, %d), want (%d, %d)", offset, limit, test.wantOffset, test.wantLimit)
			}
		})
	}
}

func TestWriteReviewValidationErrorUsesStableErrorData(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/review-work-items/work-1/rounds", nil)
	recorder := httptest.NewRecorder()
	writeReviewValidationError(request, recorder, "分页数量无效")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
	var body struct {
		Code    int                    `json:"code"`
		Message string                 `json:"message"`
		Data    review.ReviewErrorData `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Code != http.StatusBadRequest || body.Data.Code != "VALIDATION_FAILED" || body.Data.Retryable {
		t.Fatalf("unexpected error response: %+v", body)
	}
	if body.Message != "分页数量无效" {
		t.Fatalf("message = %q, want 分页数量无效", body.Message)
	}
}
