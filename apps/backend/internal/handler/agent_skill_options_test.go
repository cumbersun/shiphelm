package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
)

func TestListAgentSkillOptionsIncludesDisplayNames(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectQuery(`SELECT .*FROM "skills"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "skill_key", "name", "display_name"}).
			AddRow("skill-1", "coverage", "coverage-check", "覆盖率检查").
			AddRow("skill-2", "review", "review", ""))

	req := httptest.NewRequest(http.MethodGet, "/api/agents/skill-options", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	recorder := httptest.NewRecorder()
	ListAgentSkillOptionsHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data struct {
			List []struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data.List) != 2 || response.Data.List[0].ID != "skill-1" || response.Data.List[0].DisplayName != "覆盖率检查" || response.Data.List[1].ID != "skill-2" || response.Data.List[1].DisplayName != "review" {
		t.Fatalf("unexpected skill options: %+v", response.Data.List)
	}
}
