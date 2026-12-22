package logic

import (
	"database/sql"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestWorkItemReviewResultPatch(t *testing.T) {
	for _, tc := range []struct {
		subtype, body, want string
		invalid             bool
	}{
		{"review", `{"review_result":"passed"}`, "passed", false},
		{"review", `{"review_result":"failed"}`, "failed", false},
		{"review", `{"review_result":null}`, "", false},
		{"review", `{}`, "passed", false},
		{"review", `{"review_result":"unknown"}`, "", true},
		{"default", `{"review_result":"passed"}`, "", true},
		{"release", `{"review_result":"failed"}`, "", true},
	} {
		t.Run(tc.subtype+tc.body, func(t *testing.T) {
			wi := &model.WorkItems{TaskSubType: sql.NullString{String: tc.subtype, Valid: true}, ReviewResult: sql.NullString{String: "passed", Valid: true}, Status: "pending"}
			var req types.PatchWorkItemRequest
			if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
				t.Fatal(err)
			}
			err := applyWorkItemReviewResultPatch(wi, &req)
			if (err != nil) != tc.invalid {
				t.Fatalf("error=%v", err)
			}
			if !tc.invalid && (wi.ReviewResult.String != tc.want || wi.ReviewResult.Valid != (tc.want != "")) {
				t.Fatalf("result=%+v", wi.ReviewResult)
			}
			if wi.Status != "pending" {
				t.Fatal("review result must not change status")
			}
		})
	}
}
