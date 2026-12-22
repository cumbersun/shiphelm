package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"
)

func TestFeedbackTitleLimit(t *testing.T) {
	for _, tc := range []struct {
		name, title string
		valid       bool
	}{
		{"empty", "   ", false},
		{"300 Chinese characters", strings.Repeat("名", 300), true},
		{"301 Chinese characters", strings.Repeat("名", 301), false},
		{"300 ASCII characters", strings.Repeat("a", 300), true},
		{"301 ASCII characters", strings.Repeat("a", 301), false},
		{"trimmed title", "  " + strings.Repeat("名", 300) + "  ", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// An unauthorized target space stops at the access boundary after request
			// validation, so valid titles require no database dependency.
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"other-space"}})
			_, createErr := CreateFeedback(ctx, nil, "operation", "fingerprint", FeedbackCreateRequest{
				SpaceID: "11111111-1111-4111-8111-111111111111", FeedbackType: "issue", Title: tc.title, Description: "说明",
				Attributes: types.FeedbackAttributes{Site: []string{"主站"}, ClientTypes: []string{"FE"}, TagIDs: []string{"其他"}, BusinessModuleID: "module"},
			})
			expected := ErrFeedbackActionRequest
			if tc.valid {
				expected = ErrFeedbackReadDenied
			}
			if !errors.Is(createErr, expected) {
				t.Fatalf("create validation: expected %v, got %v", expected, createErr)
			}
			row := workflowRow("issue", "pending_acceptance", "acceptance")
			row.Title = "原名称"
			err := applyFeedbackDraft(row, FeedbackDraftRequest{Title: &tc.title})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
			if tc.valid && row.Title != strings.TrimSpace(tc.title) {
				t.Fatal("title not saved")
			}
			if !tc.valid && row.Title != "原名称" {
				t.Fatal("invalid title changed record")
			}
		})
	}
}
