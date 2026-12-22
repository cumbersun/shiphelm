package backend_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
)

func TestTaskProgressClientRecognizesUnavailableTargetOnlyFromContractError(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		body        string
		unavailable bool
	}{
		{"excluded work item", 404, `{"code":404,"message":"task progress work item not found","data":null}`, true},
		{"missing route", 404, `404 page not found`, false},
		{"unauthorized", 401, `{"message":"unauthorized"}`, false},
		{"backend failure", 500, `{"message":"database unavailable"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL, Timeout: time.Second})
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.GetWorkItemContext(context.Background(), "work-1", "", nil)
			if err == nil || errors.Is(err, backendclient.ErrTaskProgressTargetUnavailable) != tc.unavailable {
				t.Fatalf("error=%v unavailable=%t", err, tc.unavailable)
			}
		})
	}
}

func TestTaskProgressClientUsesBaseURLAndPropagatedHeaders(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Service-Token"); got != "secret" {
			t.Errorf("X-Service-Token = %q", got)
		}
		if got := r.Header.Get("traceparent"); got != "trace-value" {
			t.Errorf("traceparent = %q", got)
		}
		if r.URL.Path != "/internal/v1/task-progress/work-items/work-1/context" || r.URL.Query().Get("userId") != "user-1" {
			t.Errorf("request URL = %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"workspaceId": "space-1", "timezone": "Asia/Shanghai", "workItemId": "work-1",
			"title": "任务", "taskKind": "operation", "status": "in_progress", "assigneeUserId": "user-1", "priority": "P1",
			"hasFinalArtifact": false, "isCurrentAssignee": true, "workItemUpdatedAt": "2026-09-04T00:00:00Z",
			"workItemComments": []any{}, "requirementComments": []any{}, "evidenceCommentIds": []any{}, "fetchedAt": "2026-09-04T01:00:00Z",
		})
	}))
	defer server.Close()

	client, err := backendclient.NewTaskProgressClient(backendclient.Config{
		BaseURL: server.URL, Timeout: time.Second, Headers: map[string]string{"X-Service-Token": "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	contextValue, err := client.GetWorkItemContext(context.Background(), "work-1", "user-1", map[string]string{"traceparent": "trace-value"})
	if err != nil {
		t.Fatalf("GetWorkItemContext() error = %v", err)
	}
	if contextValue.WorkItemID != "work-1" || !contextValue.IsCurrentAssignee || contextValue.TaskKind != "operation" {
		t.Fatalf("context = %#v", contextValue)
	}
}

func TestTaskProgressClientPutResultUsesPUTAndRejectsConflict(t *testing.T) {
	t.Parallel()
	var method string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"message":"stale generation"}`))
	}))
	defer server.Close()
	client, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.PutResult(context.Background(), "work-1", backendclient.ResultRequest{WorkItemID: "work-1"}, nil)
	if method != http.MethodPut || err == nil {
		t.Fatalf("method = %q, error = %v", method, err)
	}
}

func TestTaskProgressClientDecodesRequirementCandidateWorkItems(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/task-progress/requirements/req-1/context" {
			t.Errorf("request URL = %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"requirement":{"requirementId":"req-1","title":"需求"},"comments":[],"candidateWorkItems":[{"workItemId":"work-1","title":"联调","description":"完成接口联调","status":"in_progress","priority":"P1","assigneeUserId":"user-1","requirementNodeId":"node-1","plannedStartAt":null,"plannedEndAt":null}],"fetchedAt":"2026-09-04T01:00:00Z"}`))
	}))
	defer server.Close()
	client, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := client.GetRequirementContext(context.Background(), "req-1", nil)
	if err != nil {
		t.Fatalf("GetRequirementContext() error = %v", err)
	}
	if len(bundle.CandidateWorkItems) != 1 || bundle.CandidateWorkItems[0].WorkItemID != "work-1" {
		t.Fatalf("candidate work items = %#v", bundle.CandidateWorkItems)
	}
}
