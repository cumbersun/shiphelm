package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/local-gateway/pkg/types"
	"gateai_aicp/apps/local-gateway/pkg/version"
)

func TestHealthReportsGatewayVersion(t *testing.T) {
	rec := httptest.NewRecorder()
	Health(rec, httptest.NewRequest("GET", "/api/health", nil))
	var response struct{ Data types.HealthData }
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.Version != version.Version {
		t.Fatalf("health version %q, CLI version %q", response.Data.Version, version.Version)
	}
}
