package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/multica"
)

func TestMulticaErrorMapsInvalidCredentialToValidationFailure(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/integrations/multica/credential", nil)

	multicaError(recorder, request, fmt.Errorf("%w: upstream unauthorized", logic.ErrCredentialInvalid))

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnprocessableEntity)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"code":"MULTICA_CREDENTIAL_INVALID"`) {
		t.Fatalf("body = %s, want invalid credential code", body)
	}
	if !strings.Contains(body, `"message":"Token 不可用"`) {
		t.Fatalf("body = %s, want unusable token message", body)
	}
}

func TestMulticaErrorIsolatesRemoteUnauthorizedFromPlatformSession(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/integrations/multica/workspaces", nil)

	multicaError(recorder, request, &multica.Error{
		Status:  http.StatusUnauthorized,
		Code:    "TOKEN_INVALID",
		Message: "upstream token expired",
	})

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d so the frontend does not clear the platform session", recorder.Code, http.StatusUnprocessableEntity)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"code":"MULTICA_CREDENTIAL_INVALID"`) {
		t.Fatalf("body = %s, want invalid Multica credential code", body)
	}
	if !strings.Contains(body, `"message":"Multica Token 不可用"`) {
		t.Fatalf("body = %s, want isolated Multica token message", body)
	}
}

func TestMulticaErrorNormalizesOtherRemoteStatusesAsBadGateway(t *testing.T) {
	for _, remoteStatus := range []int{
		http.StatusBadRequest,
		http.StatusForbidden,
		http.StatusNotFound,
		http.StatusConflict,
		http.StatusUnprocessableEntity,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusServiceUnavailable,
	} {
		t.Run(fmt.Sprintf("remote_%d", remoteStatus), func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/api/integrations/multica/workspaces", nil)
			remoteErr := &multica.Error{
				Status:        remoteStatus,
				Code:          "REMOTE_ERROR_CODE",
				Message:       "remote implementation detail",
				PublicMessage: "remote implementation detail",
			}

			multicaError(recorder, request, fmt.Errorf("load Multica resources: %w", remoteErr))

			if recorder.Code != http.StatusBadGateway {
				t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadGateway)
			}
			body := recorder.Body.String()
			if !strings.Contains(body, `"code":"MULTICA_REQUEST_FAILED"`) {
				t.Fatalf("body = %s, want normalized Multica request code", body)
			}
			if !strings.Contains(body, `"message":"Multica 服务请求失败"`) {
				t.Fatalf("body = %s, want normalized Multica service message", body)
			}
			if strings.Contains(body, "REMOTE_ERROR_CODE") || !strings.Contains(body, `"errMsg":"remote implementation detail"`) {
				t.Fatalf("body = %s, remote error details must not leak", body)
			}
		})
	}
}

func TestMulticaErrorMapsWorkItemPermissionToForbidden(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/integrations/multica/work-items/work-item-1/issues", nil)

	multicaError(recorder, request, logic.ErrMulticaWorkItemForbidden)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"code":"MULTICA_FORBIDDEN"`) {
		t.Fatalf("body = %s, want forbidden code", body)
	}
	if !strings.Contains(body, "您没有权限访问此工作项的 Multica 信息") {
		t.Fatalf("body = %s, want permission message", body)
	}
}

func TestMulticaErrorMapsRemoteIssueOwnedByAnotherBindingToConflict(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/integrations/multica/work-items/work-item-1/issues", nil)

	multicaError(recorder, request, logic.ErrRemoteIssueAlreadyBound)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusConflict)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"code":"MULTICA_REMOTE_ISSUE_ALREADY_BOUND"`) {
		t.Fatalf("body = %s, want remote issue binding conflict code", body)
	}
	if !strings.Contains(body, "远端 Multica Issue 已绑定其他工作项") {
		t.Fatalf("body = %s, want remote issue binding conflict message", body)
	}
}

func TestMulticaErrorDetailContract(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		detail  string
		status  int
		message string
	}{
		{"wrapped credential", fmt.Errorf("%w: %w", logic.ErrCredentialInvalid, &multica.Error{Status: 401, PublicMessage: "expired"}), "expired", 422, "Token 不可用"},
		{"raw response", &multica.Error{Status: 502, Message: "<html>secret</html>"}, "", 502, "Multica 服务请求失败"},
		{"internal", errors.New("database password"), "", 400, "Mutica request failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("X-Trace-ID", "trace-11304")
			w := httptest.NewRecorder()
			multicaError(w, r, tc.err)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || body["message"] != tc.message || body["rid"] != "trace-11304" || w.Header().Get("X-Request-Id") != "trace-11304" || body["data"] != nil {
				t.Fatalf("response %d %s", w.Code, w.Body.String())
			}
			if tc.detail == "" {
				if _, ok := body["errMsg"]; ok {
					t.Fatal(body)
				}
			} else if body["errMsg"] != tc.detail {
				t.Fatal(body)
			}
		})
	}
}

func TestMulticaMissionBindingHTTPContract(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			service := &svc.ServiceContext{Config: config.Config{Multica: config.MulticaConf{Enabled: true, IssueCreateEnabled: true, BaseURL: "https://multica.test"}}, DefaultDB: db, ModelStores: svc.ModelStores{MissionsModel: model.NewMissionModel(db)}}
			mock.ExpectQuery(`SELECT .* FROM "missions"`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "task_type"}).AddRow("mission-1", "pending", "normal"))
			mock.ExpectQuery(`SELECT .* FROM "mission_business"`).WillReturnRows(sqlmock.NewRows([]string{"mission_id"}))
			mock.ExpectQuery(`SELECT .* FROM "mission_members"`).WillReturnRows(sqlmock.NewRows([]string{"mission_id", "user_id", "member_type"}).AddRow("mission-1", "owner", "OWNER"))
			mock.ExpectQuery(`SELECT .* FROM "users"`).WillReturnRows(sqlmock.NewRows([]string{"id", "username"}).AddRow("owner", "经办人"))
			mock.ExpectQuery(`SELECT .* FROM "work_item_multica_bindings" WHERE mission_id=`).WithArgs("mission-1", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "mission_id", "work_item_id", "requirement_node_id", "state"}).AddRow("binding", "mission-1", nil, nil, "bound"))
			r := httptest.NewRequest(method, "/api/integrations/multica/missions/mission-1/binding", strings.NewReader(`{"workspace_id":"workspace","workspace_slug":"quality","agent_id":"agent"}`))
			r.SetPathValue("id", "mission-1")
			ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "owner")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
			r = r.WithContext(ctx)
			w := httptest.NewRecorder()
			if method == http.MethodGet {
				GetMulticaMissionBindingHandler(service)(w, r)
			} else {
				PostMulticaMissionIssueHandler(service)(w, r)
			}
			var body struct {
				Data map[string]any `json:"data"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if w.Code != 200 || body.Data["mission_id"] != "mission-1" {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if _, exists := body.Data["work_item_id"]; exists {
				t.Fatal(body)
			}
			if method == http.MethodPost && body.Data["already_bound"] != true {
				t.Fatal(body)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMulticaMissionErrorStatus(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{logic.ErrMissionPermissionDenied, 403, "MULTICA_FORBIDDEN"},
		{model.ErrMissionNotFound, 404, "MISSION_NOT_FOUND"},
		{logic.ErrMissionInvalidInput, 400, "MULTICA_MISSION_NOT_EXECUTABLE"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/api/integrations/multica/missions/id/issues", nil)
			multicaError(w, r, tc.err)
			var body map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if w.Code != tc.status || body["code"] != tc.code {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if _, ok := body["errMsg"]; ok {
				t.Fatal(body)
			}
		})
	}
}
