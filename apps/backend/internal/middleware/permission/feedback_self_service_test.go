package permission

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type feedbackAPIAttachments struct{ model.AttachmentsModel }

func (feedbackAPIAttachments) FindOne(_ context.Context, id string) (*model.Attachments, error) {
	switch id {
	case "feedback-file":
		return &model.Attachments{EntityType: "feedback", EntityId: "feedback-a"}, nil
	case "requirement-file":
		return &model.Attachments{EntityType: "requirement", EntityId: "requirement-a"}, nil
	default:
		return nil, errors.New("not found")
	}
}

func TestFeedbackSharedRoutesDoNotBroadenOtherEntities(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{UserGroupMembersModel: apiPermissionNoUserGroups{}, AttachmentsModel: feedbackAPIAttachments{}}})
	for _, tc := range []struct {
		method, path, body string
		want               bool
	}{
		{"POST", "/api/requirements", `{"feedbackId":"feedback-a","title":"关联需求"}`, true},
		{"POST", "/api/requirements", `{"title":"普通需求"}`, false},
		{"POST", "/api/requirements", `{"feedbackId":""}`, false},
		{"POST", "/api/requirements", `{"feedbackId":123}`, false},
		{"POST", "/api/requirements", `{"feedbackId":"feedback-a"} {}`, false},
		{"POST", "/api/attachments", `{"entityType":"feedback","entityId":"feedback-a","expectedVersion":1}`, true},
		{"POST", "/api/attachments", `{"entityType":"requirement","entityId":"requirement-a"}`, false},
		{"POST", "/api/attachments", `{"entityType":"feedback"}`, false},
		{"DELETE", "/api/attachments/feedback-file", `{"expectedVersion":1}`, true},
		{"DELETE", "/api/attachments/requirement-file", `{"expectedVersion":1}`, false},
		{"DELETE", "/api/attachments/missing", `{}`, false},
		{"PATCH", "/api/attachments/feedback-file", `{}`, false},
		{"DELETE", "/api/attachments/feedback-file/extra", `{}`, false},
	} {
		t.Run(tc.method+tc.path+tc.body, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			allowed, err := validator.Validate(context.Background(), r, "assigned-user", &ValidatorContext{Data: map[string]interface{}{"space_id": "space-a"}})
			if err != nil || allowed != tc.want {
				t.Fatalf("allowed=%v want=%v err=%v", allowed, tc.want, err)
			}
			remaining, _ := io.ReadAll(r.Body)
			if string(remaining) != tc.body {
				t.Fatalf("middleware consumed request body: %q", remaining)
			}
		})
	}
}

func TestFeedbackDedicatedRouteMatchingIsExact(t *testing.T) {
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/feedbacks/id/unknown"},
		{http.MethodPatch, "/api/feedbacks/"},
		{http.MethodPost, "/api/feedbacks/id/bugs/extra"},
		{http.MethodDelete, "/api/feedbacks/id/links/"},
		{http.MethodDelete, "/api/feedbacks/id/unknown"},
	} {
		if isBuiltInSelfServiceAPI(route.path, route.method) {
			t.Fatalf("unexpected bypass: %s %s", route.method, route.path)
		}
	}
}
