package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/testutil/inspectionstore"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestInspectionUserDatabaseBoundary(t *testing.T) {
	for _, scenario := range []string{"reuse", "read failure", "commit failure"} {
		t.Run(scenario, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
				DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent),
			})
			if err != nil {
				t.Fatal(err)
			}
			const userID = "11111111-1111-4111-8111-111111111111"
			mock.ExpectBegin()
			mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WithArgs("inspection:api").WillReturnResult(sqlmock.NewResult(0, 1))
			query := mock.ExpectQuery(`SELECT .* FROM "users" WHERE user_key =`).WithArgs("inspection:api", 1)
			if scenario == "read failure" {
				query.WillReturnError(errors.New("user database unavailable"))
				mock.ExpectRollback()
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"id", "username", "status", "deleted_at", "extra"}).
					AddRow(userID, "existing name", "ACTIVE", nil, `{"account_type":"inspection"}`))
				mock.ExpectExec(`UPDATE users SET username`).WithArgs("new name", userID).WillReturnResult(sqlmock.NewResult(0, 1))
				commit := mock.ExpectCommit()
				if scenario == "commit failure" {
					commit.WillReturnError(errors.New("commit failed"))
				}
			}
			credentials, _, _ := inspectionstore.New()
			response := callInspectionUser(PutInspectionUserHandler(&svc.ServiceContext{DefaultDB: db, InspectionCredentials: credentials}), "api", `{"displayName":"new name"}`)
			if scenario == "reuse" {
				var envelope struct {
					Data types.InspectionUserResult `json:"data"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
					t.Fatal(err)
				}
				if response.Code != http.StatusOK || envelope.Data.UserID != userID || envelope.Data.Created || envelope.Data.DisplayName != "new name" || envelope.Data.Token == "" {
					t.Fatal("reuse must retain the original user and update their name")
				}
			} else if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "insp_") {
				t.Fatal("database failure must not return credential material")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInspectionCredentialRoutesAndValidation(t *testing.T) {
	server, err := rest.NewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	RegisterInnerRoutes(server, &svc.ServiceContext{Config: config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: inspectionAdminTestToken}}})
	for _, tc := range []struct {
		method, path, url, body string
		want                    int
	}{
		{"GET", "/internal/v1/inspection/credentials", "/internal/v1/inspection/credentials?enabled=maybe", "", 400},
		{"GET", "/internal/v1/inspection/credentials", "/internal/v1/inspection/credentials?enabled=false", "", 503},
		{"PATCH", "/internal/v1/inspection/credentials/:id", "/internal/v1/inspection/credentials/test", `{}`, 400},
		{"PATCH", "/internal/v1/inspection/credentials/:id", "/internal/v1/inspection/credentials/test", `{"enabled":false}`, 503},
	} {
		route := findRoute(server.Routes(), tc.method, tc.path)
		if route == nil {
			t.Fatalf("missing route %s %s", tc.method, tc.path)
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
		r.Header.Set("X-Internal-Admin-Token", inspectionAdminTestToken)
		r = pathvar.WithVars(r, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		route.Handler(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s got=%d want=%d", tc.url, w.Code, tc.want)
		}
	}
}

func TestInspectionCredentialUpdateCacheFailureDoesNotKeepOldEnabledValue(t *testing.T) {
	token, hash, _ := inspectionauth.GenerateToken()
	const id = "11111111-1111-4111-8111-111111111111"
	service, _, cache := inspectionstore.New(inspectionauth.Credential{ID: id, TokenHash: hash, Enabled: true})
	if _, err := service.Authenticate(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	cache.WriteErr = errors.New("redis write failed")
	r := httptest.NewRequest("PATCH", "/internal/v1/inspection/credentials/"+id, strings.NewReader(`{"enabled":false}`))
	r = pathvar.WithVars(r, map[string]string{"id": id})
	w := httptest.NewRecorder()
	UpdateInspectionCredentialHandler(&svc.ServiceContext{InspectionCredentials: service})(w, r)
	if w.Code != 503 {
		t.Fatalf("partially synchronized update status=%d", w.Code)
	}
	cache.WriteErr = nil
	if _, err := service.Authenticate(context.Background(), token); !errors.Is(err, inspectionauth.ErrUnauthorized) {
		t.Fatalf("old enabled state survived update: %v", err)
	}
}

func TestInspectionCredentialListRejectsVerboseResponseLogging(t *testing.T) {
	service, _, _ := inspectionstore.New()
	s := &svc.ServiceContext{InspectionCredentials: service, Config: config.Config{Inner: rest.RestConf{Verbose: true}}}
	w := httptest.NewRecorder()
	ListInspectionCredentialsHandler(s)(w, httptest.NewRequest("GET", "/internal/v1/inspection/credentials", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "verbose") {
		t.Fatal("plaintext list must reject framework response-body logging")
	}
}

func TestInspectionCredentialListLegacyTokenIsEmptyAndStillAuthenticates(t *testing.T) {
	token, hash, _ := inspectionauth.GenerateToken()
	service, _, _ := inspectionstore.New(inspectionauth.Credential{ID: "legacy", UserID: "11111111-1111-4111-8111-111111111111", TokenHash: hash, Enabled: true})
	db, mock := inspectionRoleMockDB(t)
	mock.ExpectQuery(`SELECT .* FROM user_roles ur JOIN roles`).WithArgs("11111111-1111-4111-8111-111111111111", "ACTIVE").WillReturnRows(sqlmock.NewRows([]string{"user_id", "role_key", "role_name"}))
	defer func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	}()
	w := httptest.NewRecorder()
	ListInspectionCredentialsHandler(&svc.ServiceContext{InspectionCredentials: service, DefaultDB: db})(w, httptest.NewRequest("GET", "/internal/v1/inspection/credentials", nil))
	var body struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || len(body.Data.Items) != 1 || body.Data.Items[0]["token"] != "" || len(body.Data.Items[0]["roles"].([]any)) != 0 {
		t.Fatal("legacy plaintext must be an explicit empty string")
	}
	if _, err := service.Authenticate(context.Background(), token); err != nil {
		t.Fatal("legacy hash-only credential lost authentication")
	}
}
