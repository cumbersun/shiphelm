package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type platformUsageRoleAssignments struct {
	admin  bool
	err    error
	userID string
}

func (roles *platformUsageRoleAssignments) IsSystemAdmin(_ context.Context, userID string) (bool, error) {
	roles.userID = userID
	return roles.admin, roles.err
}
func (*platformUsageRoleAssignments) IsSpaceAdmin(context.Context, string, string) (bool, error) {
	return false, nil
}
func (*platformUsageRoleAssignments) ListSpaceAdminSpaceIDs(context.Context, string) ([]string, error) {
	return nil, nil
}
func (*platformUsageRoleAssignments) IsSpaceOwner(context.Context, string, string) (bool, error) {
	return false, nil
}

func TestPlatformUsageRejectsUnavailableOrUnauthorizedRequests(t *testing.T) {
	for _, tc := range []struct {
		name        string
		db          *gorm.DB
		disableAuth bool
		status      int
	}{
		{"missing database", nil, true, http.StatusInternalServerError},
		{"unauthorized", &gorm.DB{}, false, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &svc.ServiceContext{DefaultDB: tc.db}
			ctx.Config.Auth.DisableMiddleware = tc.disableAuth
			w := httptest.NewRecorder()
			GetMetricsPlatformUsageHandler(ctx)(w, httptest.NewRequest("GET", "/api/metrics/platform-usage", nil))
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestPlatformUsageEnforcesSystemAdmin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		roles  *platformUsageRoleAssignments
		status int
	}{
		{"non-admin", &platformUsageRoleAssignments{}, http.StatusForbidden},
		{"role store failure", &platformUsageRoleAssignments{err: errors.New("role lookup failed")}, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &svc.ServiceContext{DefaultDB: &gorm.DB{}, RoleAssignmentsModel: tc.roles}
			r := httptest.NewRequest("GET", "/api/metrics/platform-usage", nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "user-1"))
			w := httptest.NewRecorder()
			GetMetricsPlatformUsageHandler(ctx)(w, r)
			if w.Code != tc.status || tc.roles.userID != "user-1" {
				t.Fatalf("status=%d user=%s body=%s", w.Code, tc.roles.userID, w.Body.String())
			}
		})
	}
}

func TestPlatformUsageHandlerResponseAndDatabaseFailure(t *testing.T) {
	for _, failure := range []string{"", "throughput unavailable", "activity unavailable"} {
		name := failure
		if name == "" {
			name = "response"
		}
		t.Run(name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent)})
			if err != nil {
				t.Fatal(err)
			}
			query, args := metricsPlatformThroughputQuery(metricsFilter{})
			expect := mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(args[0])
			if failure == "throughput unavailable" {
				expect.WillReturnError(errors.New("throughput unavailable"))
			} else {
				expect.WillReturnRows(sqlmock.NewRows([]string{"level", "business_id", "business_name", "parent_business_id", "created", "completed"}).
					AddRow("total", "", "", "", int64(4), int64(2)).
					AddRow("parent", "parent-1", "一级业务线", "", int64(4), int64(2)).
					AddRow("child", "child-1", "二级业务线", "parent-1", int64(4), int64(2)))
				availability := mock.ExpectQuery("(?s)SELECT.*exists")
				if failure == "activity unavailable" {
					availability.WillReturnError(errors.New(failure))
				} else {
					availability.WillReturnRows(sqlmock.NewRows([]string{"request_events_available", "nexus_outbox_available", "activity_outbox_available"}).AddRow(false, false, false))
				}
			}
			roles := &platformUsageRoleAssignments{admin: true}
			ctx := &svc.ServiceContext{DefaultDB: db, RoleAssignmentsModel: roles}
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/api/metrics/platform-usage", nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "admin-1"))
			GetMetricsPlatformUsageHandler(ctx)(w, r)
			if roles.userID != "admin-1" {
				t.Fatalf("admin identity not checked: %s", roles.userID)
			}
			if failure != "" {
				if w.Code != 500 || !strings.Contains(w.Body.String(), failure) {
					t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
				}
			} else {
				if w.Code != 200 {
					t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
				}
				var response struct {
					Data metricsPlatformUsageResp `json:"data"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				data := response.Data
				if data.Total.Created != 4 || data.Total.Completed != 2 || len(data.ByParentBusiness) != 1 || len(data.ByBusiness) != 1 {
					t.Fatalf("unexpected response: %+v", data)
				}
				if data.ActivityAvailable || data.ActiveUsers != 0 || data.ActivityNote == "" {
					t.Fatalf("missing unavailable activity metadata: %+v", data)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPlatformUsageResponseIncludesEmptyArrays(t *testing.T) {
	response := metricsPlatformUsageFromRows(metricsFilter{}, nil)
	data, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"byParentBusiness":[]`, `"byBusiness":[]`, `"total":{"created":0,"completed":0}`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %s: %s", want, data)
		}
	}
}

func TestPlatformUsageCountsActiveUsersInResponse(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	query, _ := metricsPlatformThroughputQuery(metricsFilter{})
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(metricsExcludedTestSpaceID).
		WillReturnRows(sqlmock.NewRows([]string{"level", "created", "completed"}).AddRow("total", 4, 2))
	mock.ExpectQuery("SELECT exists ").WillReturnRows(sqlmock.NewRows([]string{
		"request_events_available", "nexus_outbox_available", "activity_outbox_available",
	}).AddRow(true, false, false))
	mock.ExpectQuery("(?s)with recorded_actions.*count\\(distinct a.actor_id\\)").
		WithArgs(metricsExcludedTestSpaceID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(7))
	ctx := &svc.ServiceContext{DefaultDB: db}
	ctx.Config.Auth.DisableMiddleware = true
	w := httptest.NewRecorder()
	GetMetricsPlatformUsageHandler(ctx)(w, httptest.NewRequest("GET", "/api/metrics/platform-usage", nil))
	var response struct {
		Data metricsPlatformUsageResp `json:"data"`
	}
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Data.ActivityAvailable || response.Data.ActiveUsers != 7 || response.Data.Total.Created != 4 || response.Data.Total.Completed != 2 {
		t.Fatalf("combined metrics response: %+v", response.Data)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
