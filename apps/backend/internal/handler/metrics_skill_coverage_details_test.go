package handler

import (
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
	"net/http/httptest"
	"testing"
)

func TestSkillCoverageDetailsRejectsUnavailableOrUnauthorizedRequests(t *testing.T) {
	for _, tc := range []struct {
		name        string
		db          *gorm.DB
		disableAuth bool
		scope       string
		status      int
	}{
		{"missing database", nil, true, "all", 500},
		{"unauthorized", &gorm.DB{}, false, "all", 403},
		{"invalid scope", &gorm.DB{}, true, "invalid", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &svc.ServiceContext{DefaultDB: tc.db}
			ctx.Config.Auth.DisableMiddleware = tc.disableAuth
			w := httptest.NewRecorder()
			GetSkillCoverageDetailsHandler(ctx)(w, httptest.NewRequest("GET", "/api/metrics/skill-coverage/details?scope="+tc.scope, nil))
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}
