package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware/permission"
	"github.com/zeromicro/go-zero/core/logx"
)

type acceptanceFailingValidator struct{}

func (acceptanceFailingValidator) Name() string { return "dependency" }
func (acceptanceFailingValidator) ShouldSkip(context.Context, *http.Request, *permission.ValidatorContext) bool {
	return false
}
func (acceptanceFailingValidator) Validate(context.Context, *http.Request, string, *permission.ValidatorContext) (bool, error) {
	return false, errors.New("private dependency details")
}

func TestAcceptancePermissionErrorsAreRedactedWithoutChangingOtherRoutes(t *testing.T) {
	for _, tc := range []struct {
		path     string
		redacted bool
	}{
		{"/api/missions", true},
		{"/api/missions/mission/acceptance/result", true},
		{"/api/agent/missions/mission/acceptance/actions", true},
		{"/api/product-acceptance-review/diagnostics", true},
		{"/api/requirements/requirement/acceptance-review-context", true},
		{"/api/requirements/requirement/acceptance-snapshots/snapshot", true},
		{"/api/projects/project", false},
		{"/api/missions-public/item", false},
		{"/api/product-acceptance-review-public/item", false},
		{"/api/requirements/requirement/acceptance-snapshots-public", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			mw := &PermissionMiddleware{validators: []permission.PermissionValidator{acceptanceFailingValidator{}}, logger: logx.WithContext(context.Background())}
			request := httptest.NewRequest(http.MethodGet, tc.path, nil)
			request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, "viewer"))
			response := httptest.NewRecorder()
			reached := false
			mw.Handle(func(http.ResponseWriter, *http.Request) { reached = true })(response, request)
			if reached || response.Code != http.StatusInternalServerError {
				t.Fatalf("dependency failure reached handler or changed status: %v %d", reached, response.Code)
			}
			if strings.Contains(response.Body.String(), "private dependency details") == tc.redacted {
				t.Fatalf("wrong error redaction boundary: %s", response.Body.String())
			}
			if tc.redacted && !strings.Contains(response.Body.String(), "internal server error") {
				t.Fatal("generic server error missing")
			}
		})
	}
}
