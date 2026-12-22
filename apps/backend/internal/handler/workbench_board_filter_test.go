package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestWorkbenchBoardRejectsInvalidQuickFilter(t *testing.T) {
	for _, body := range []string{`{"quickFilter":"unknown"}`, `{"quickFilter":"unknown","status":"pending","pageSize":10}`} {
		request := httptest.NewRequest("POST", "/api/workbench/board/query", strings.NewReader(body))
		request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, "user-1"))
		recorder := httptest.NewRecorder()
		QueryWorkbenchBoardHandler(&svc.ServiceContext{})(recorder, request)
		if recorder.Code != 400 {
			t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
		}
	}
}

func TestWorkbenchBoardFullQueryIgnoresPageSizeAndReturnsMissionSlices(t *testing.T) {
	request := httptest.NewRequest("POST", "/api/workbench/board/query", strings.NewReader(`{"pageSize":30,"quickFilter":"all"}`))
	request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, "user-1"))
	recorder := httptest.NewRecorder()
	QueryWorkbenchBoardHandler(&svc.ServiceContext{})(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Data struct {
			Columns []struct {
				Status       string          `json:"status"`
				MissionCount int             `json:"missionCount"`
				Missions     json.RawMessage `json:"missions"`
			} `json:"columns"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v body=%s", err, recorder.Body.String())
	}
	if len(envelope.Data.Columns) != 4 {
		t.Fatalf("columns=%d, want 4", len(envelope.Data.Columns))
	}
	for _, column := range envelope.Data.Columns {
		if string(column.Missions) != "[]" {
			t.Fatalf("column %s missions=%s, want [] (full query must not paginate groups or omit missions)", column.Status, column.Missions)
		}
		if column.MissionCount != 0 {
			t.Fatalf("column %s missionCount=%d, want 0", column.Status, column.MissionCount)
		}
	}
}

type spaceScopeRecorder struct {
	repo.WorkbenchBoardRepository
	ids []string
}

func (r *spaceScopeRecorder) Available() bool { return false }
func (r *spaceScopeRecorder) WithExcludedSpaces(ids ...string) repo.WorkbenchBoardRepository {
	r.ids = ids
	return r
}

func TestWorkbenchBoardIgnoresRemovedTestSpacePreference(t *testing.T) {
	for _, body := range []string{`{}`, `{"excludeTestSpace":false}`, `{"excludeTestSpace":true}`, `{"excludeTestSpace":"true"}`} {
		repository := &spaceScopeRecorder{}
		request := httptest.NewRequest("POST", "/api/workbench/board/query", strings.NewReader(body))
		request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, "user-1"))
		recorder := httptest.NewRecorder()
		QueryWorkbenchBoardHandler(&svc.ServiceContext{ModelStores: svc.ModelStores{WorkbenchBoardRepo: repository}})(recorder, request)
		if recorder.Code != 200 {
			t.Fatalf("%s: %d %s", body, recorder.Code, recorder.Body.String())
		}
		if len(repository.ids) != 0 {
			t.Fatal("removed preference still changes configured space scope")
		}
	}
}

type currentStageRecorder struct {
	repo.WorkbenchBoardRepository
	filters []types.WorkbenchBoardFilter
	users   []string
}

func (r *currentStageRecorder) Available() bool { return true }
func (r *currentStageRecorder) FindBoardItems(ctx context.Context, user string, since time.Time, filters ...types.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, error) {
	r.filters = append(r.filters, filters...)
	r.users = append(r.users, user)
	return nil, nil
}
func TestWorkbenchCurrentStageContract(t *testing.T) {
	for _, body := range []string{`{}`, `{"currentStageOnly":true}`, `{"currentStageOnly":false}`, `{"currentStageOnly":"true"}`} {
		repository := &currentStageRecorder{}
		request := httptest.NewRequest("POST", "/api/workbench/board/query", strings.NewReader(body))
		request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, "user-1"))
		response := httptest.NewRecorder()
		QueryWorkbenchBoardHandler(&svc.ServiceContext{ModelStores: svc.ModelStores{WorkbenchBoardRepo: repository}})(response, request)
		if body == `{"currentStageOnly":"true"}` {
			if response.Code != 400 {
				t.Fatal("invalid boolean accepted")
			}
			continue
		}
		if response.Code != 200 || len(repository.filters) != 1 || repository.filters[0].CurrentStageOnly != (body == `{"currentStageOnly":true}`) || repository.users[0] != "user-1" {
			t.Fatalf("scope/identity lost: status=%d filters=%+v", response.Code, repository.filters)
		}
	}
}
