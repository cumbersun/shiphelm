package middleware

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type acceptanceAuditSink struct {
	model.AuditLogsModel
	rows []*model.AuditLogs
}

func (s *acceptanceAuditSink) Insert(_ context.Context, row *model.AuditLogs) (sql.Result, error) {
	s.rows = append(s.rows, row)
	return nil, nil
}

func TestAcceptanceManagementExcludedFromGenericAuditEvenWithMatchingRule(t *testing.T) {
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/product-acceptance-review"},
		{http.MethodGet, "/api/product-acceptance-review/diagnostics"},
		{http.MethodPost, "/api/product-acceptance-review/manual"},
		{http.MethodGet, "/api/product-acceptance-review/runs/recoverable"},
		{http.MethodPost, "/api/product-acceptance-review/runs/resume"},
		{http.MethodPut, "/api/product-acceptance-review/selections/selection/assignee"},
		{http.MethodPut, "/api/product-acceptance-review/missed-schedules/schedule/handling"},
	} {
		t.Run(route.path, func(t *testing.T) {
			sink := &acceptanceAuditSink{}
			mw := &AuditMiddleware{svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{AuditLogsModel: sink}}, rules: []*model.AuditRules{{
				Method: route.method, PathPattern: route.path, ResourceType: "REQUIREMENT", ActionType: "UPDATE",
				FieldExtractors: `[{"field_key":"resource_id","source":"body","source_path":"requirementId","required":true},{"field_key":"reviewer","source":"response","source_path":"reviewer"}]`,
			}}}
			request := httptest.NewRequest(route.method, route.path, strings.NewReader(`{"requirementId":"private-requirement"}`))
			response := &captureResponseWriter{ResponseWriter: httptest.NewRecorder(), statusCode: 200, body: *bytes.NewBufferString(`{"reviewer":"unpublished-leader"}`)}
			mw.recordAudit(request, response, []byte(`{"requirementId":"private-requirement"}`))
			if len(sink.rows) != 0 {
				t.Fatalf("private role decision entered generic audit: %+v", sink.rows[0])
			}
		})
	}
}

func TestAcceptancePrivateAuditDoesNotBufferBodyOrResponse(t *testing.T) {
	// Match the registered management routes, including reads and error
	// responses. Both generic middleware orders must leave private traffic alone.
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/product-acceptance-review/reviewers"},
		{http.MethodGet, "/api/product-acceptance-review/capabilities"},
		{http.MethodGet, "/api/product-acceptance-review/missed-schedules"},
		{http.MethodPut, "/api/product-acceptance-review/missed-schedules/schedule/handling"},
		{http.MethodGet, "/api/product-acceptance-review/diagnostics"},
		{http.MethodPost, "/api/product-acceptance-review/manual"},
		{http.MethodGet, "/api/product-acceptance-review/runs/recoverable"},
		{http.MethodPost, "/api/product-acceptance-review/runs/resume"},
		{http.MethodPut, "/api/product-acceptance-review/selections/selection/assignee"},
	} {
		for _, status := range []int{http.StatusOK, http.StatusForbidden, http.StatusConflict} {
			for _, auditFirst := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%d/audit-first=%t", route.path, status, auditFirst), func(t *testing.T) {
					const body = `{"requirementId":"private-requirement","reason":"private-repair"}`
					const result = `{"reviewer":"unpublished-leader","count":17}`
					request := httptest.NewRequest(route.method, route.path+"?requirementId=private-requirement", strings.NewReader(body))
					request.Header.Set("Content-Type", "application/json")
					originalBody := request.Body
					sink := &acceptanceAuditSink{}
					audit := &AuditMiddleware{svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{AuditLogsModel: sink}}, rules: []*model.AuditRules{{
						Method: route.method, PathPattern: route.path, ResourceType: "REQUIREMENT", ActionType: "UPDATE",
						FieldExtractors: `[{"field_key":"resource_id","source":"body","source_path":"requirementId","required":true}]`,
					}}}
					requestEvents := &RequestEventMiddleware{enabled: true, captureBody: true}
					recorder := httptest.NewRecorder()
					called := false
					handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						called = true
						if r.Body != originalBody {
							t.Error("private body was buffered before handler")
						}
						if w != recorder {
							t.Error("private response was wrapped for generic capture")
						}
						w.WriteHeader(status)
						_, _ = w.Write([]byte(result))
					})
					if auditFirst {
						handler = audit.Handle(requestEvents.Handle(handler))
					} else {
						handler = requestEvents.Handle(audit.Handle(handler))
					}
					handler(recorder, request)
					if !called || recorder.Code != status || recorder.Body.String() != result {
						t.Fatal("private handler response was altered")
					}
					if len(sink.rows) != 0 {
						t.Fatal("private request entered public audit")
					}
				})
			}
		}
	}
}

func TestPublicMissionAuditAndSimilarPrefixRemainEnabled(t *testing.T) {
	for _, path := range []string{"/api/missions/mission", "/api/product-acceptance-review-public/item"} {
		sink := &acceptanceAuditSink{}
		mw := &AuditMiddleware{svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{AuditLogsModel: sink}}, rules: []*model.AuditRules{{
			Method: http.MethodPatch, PathPattern: path, ResourceType: "MISSION", ActionType: "UPDATE",
			FieldExtractors: `[{"field_key":"resource_id","source":"response","source_path":"id","required":true}]`,
		}}}
		request := httptest.NewRequest(http.MethodPatch, path, nil)
		response := &captureResponseWriter{ResponseWriter: httptest.NewRecorder(), statusCode: 200, body: *bytes.NewBufferString(`{"id":"public-mission"}`)}
		mw.recordAudit(request, response, nil)
		if len(sink.rows) != 1 || sink.rows[0].ResourceId.String != "public-mission" {
			t.Fatalf("public audit lost for %s: %+v", path, sink.rows)
		}
	}
}
