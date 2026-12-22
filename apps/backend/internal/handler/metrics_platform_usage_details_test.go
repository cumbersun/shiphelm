package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPlatformUsageDetailsValidatesMetricAndAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name, metric string
		db           *gorm.DB
		disableAuth  bool
		roles        *platformUsageRoleAssignments
		status       int
	}{
		{"missing database", "created", nil, true, nil, 500},
		{"missing roles", "created", &gorm.DB{}, false, nil, 403},
		{"non-admin", "created", &gorm.DB{}, false, &platformUsageRoleAssignments{}, 403},
		{"role failure", "created", &gorm.DB{}, false, &platformUsageRoleAssignments{err: errors.New("role failure")}, 500},
		{"missing metric", "", &gorm.DB{}, true, nil, 400},
		{"invalid metric", "all", &gorm.DB{}, true, nil, 400},
		{"case-sensitive metric", "CREATED", &gorm.DB{}, true, nil, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &svc.ServiceContext{DefaultDB: tc.db}
			if tc.roles != nil {
				ctx.RoleAssignmentsModel = tc.roles
			}
			ctx.Config.Auth.DisableMiddleware = tc.disableAuth
			r := httptest.NewRequest("GET", "/api/metrics/platform-usage/details?metric="+tc.metric, nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "user-1"))
			w := httptest.NewRecorder()
			GetMetricsPlatformUsageDetailsHandler(ctx)(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if tc.roles != nil && tc.roles.userID != "user-1" {
				t.Fatal("admin identity not checked")
			}
		})
	}
}

func TestPlatformUsageDetailsResponseAndDatabaseFailure(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "response", true: "database failure"}[failure], func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent)})
			if err != nil {
				t.Fatal(err)
			}
			query, _ := metricsPlatformThroughputDetailsQuery(metricsFilter{}, "created", metricsPage{Limit: 2})
			expect := mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(metricsExcludedTestSpaceID)
			if failure {
				expect.WillReturnError(errors.New("detail database unavailable"))
			} else {
				expect.WillReturnRows(sqlmock.NewRows([]string{"requirement_id", "requirement_no", "title", "project_name", "business_name", "status", "created_at", "completed_at", "total_count"}).
					AddRow("req-1", "REQ-1", "创建需求", "项目", "业务线", "ACTIVE", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), nil, 5))
			}
			roles := &platformUsageRoleAssignments{admin: true}
			ctx := &svc.ServiceContext{DefaultDB: db, RoleAssignmentsModel: roles}
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/api/metrics/platform-usage/details?metric=created&limit=2&requirementStatus=completed&excludeDeliveryOutliers=true", nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "admin-1"))
			GetMetricsPlatformUsageDetailsHandler(ctx)(w, r)
			if failure {
				if w.Code != 500 || !strings.Contains(w.Body.String(), "detail database unavailable") {
					t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
				}
			} else {
				var resp struct {
					Data deliveryCycleDetailsResp `json:"data"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
					t.Fatal(err)
				}
				data := resp.Data
				if w.Code != 200 || !data.Configured || data.Source != "codrive" || data.Segment != "created" || data.Total != 5 || data.Limit != 2 || data.Offset != 0 || !data.HasMore || len(data.Items) != 1 {
					t.Fatalf("response=%+v body=%s", data, w.Body.String())
				}
				item := data.Items[0]
				if item.RequirementID != "req-1" || item.StoryID != "req-1" || item.StoryKey != "REQ-1" || item.StoryName != "创建需求" || item.Status != "ACTIVE" || item.FinishTime != "" || item.DeliveryDays != nil || item.CreateAt == "" || item.StoryURL == "" {
					t.Fatalf("item=%+v", item)
				}
			}
			if roles.userID != "admin-1" {
				t.Fatal("admin identity not checked")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPlatformUsageDetailsEmptyPageRetainsTotal(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	query, _ := metricsPlatformThroughputDetailsQuery(metricsFilter{}, "completed", metricsPage{Limit: 500, Offset: 1000})
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(metricsExcludedTestSpaceID).WillReturnRows(sqlmock.NewRows([]string{"requirement_id", "total_count"}).AddRow(nil, 5))
	ctx := &svc.ServiceContext{DefaultDB: db}
	ctx.Config.Auth.DisableMiddleware = true
	w := httptest.NewRecorder()
	GetMetricsPlatformUsageDetailsHandler(ctx)(w, httptest.NewRequest("GET", "/api/metrics/platform-usage/details?metric=completed&limit=999&offset=1000", nil))
	var resp struct {
		Data deliveryCycleDetailsResp `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || resp.Data.Total != 5 || resp.Data.HasMore || resp.Data.Limit != 500 || resp.Data.Offset != 1000 || len(resp.Data.Items) != 0 || !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("body=%s", w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPlatformUsageDetailsRouteAndContract(t *testing.T) {
	// HTTP endpoint and the generated API draft must both expose the same read-only contract.
	for _, file := range []struct{ path, expected string }{
		{"routes.go", `Path: "/api/metrics/platform-usage/details", Handler: GetMetricsPlatformUsageDetailsHandler(svcCtx)`},
		{"../../api/outer/outer.api", `get /platform-usage/details (MetricsPlatformUsageDetailsQuery) returns (MetricsPlatformUsageDetailsResp)`},
	} {
		content, err := os.ReadFile(file.path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), file.expected) {
			t.Fatalf("missing details endpoint in %s", file.path)
		}
	}
}
