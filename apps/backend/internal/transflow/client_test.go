package transflow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientListUsesTranslationTasksContractAndMapsResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/translation-tasks" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer pat-token" {
			t.Fatalf("Authorization = %q", got)
		}
		if got := r.Header.Get("x-api-caller"); got != "" {
			t.Fatalf("x-api-caller = %q, want empty", got)
		}
		if got := r.URL.Query().Get("requirementId"); got != "req-1" {
			t.Fatalf("requirementId = %q", got)
		}
		if got := r.URL.Query().Get("page"); got != "2" {
			t.Fatalf("page = %q", got)
		}
		if got := r.URL.Query().Get("pageSize"); got != "20" {
			t.Fatalf("pageSize = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"tasks": []map[string]any{{
					"_id": "order-1", "name": "Codrive 对接翻译", "taskType": 1,
					"status":   1,
					"deadline": 1710100000000, "mcmOpenId": "ou_mcm", "mcmName": "Carol",
					"creator": "alice@example.com", "createTime": 1710000000000,
				}},
				"total": 41, "page": 2, "pageSize": 20, "totalPages": 3,
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{BaseURL: server.URL + "/trans-api", AccessToken: "pat-token", RequestTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.List(context.Background(), "req-1", 2, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items = %d", len(result.Items))
	}
	item := result.Items[0]
	if item.OrderID != "order-1" || item.TaskTitle != "Codrive 对接翻译" {
		t.Fatalf("item = %+v", item)
	}
	if item.TaskType.Code != "1" || item.TaskType.Name != "中译英" || item.Status.Code != "1" || item.Status.Name != "词条待添加" {
		t.Fatalf("taskType/status = %+v/%+v", item.TaskType, item.Status)
	}
	if item.ExpectedDeadline == nil || item.ExpectedDeadline.UnixMilli() != 1710100000000 || item.CreatedAt.UnixMilli() != 1710000000000 {
		t.Fatalf("timestamps = deadline:%v createdAt:%v", item.ExpectedDeadline, item.CreatedAt)
	}
	if item.MCMOwner == nil || item.MCMOwner.OpenID != "ou_mcm" || item.MCMOwner.Name != "Carol" {
		t.Fatalf("mcmOwner = %+v", item.MCMOwner)
	}
	if result.Pagination.TotalItems != 41 || result.Pagination.Page != 2 || !result.Pagination.HasNext {
		t.Fatalf("pagination = %+v", result.Pagination)
	}
}

func TestClientListPreservesUserKeyMCMOwnerAndPublishedLabels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"tasks": []map[string]any{{
					"_id": "order-1", "name": "英译多任务", "taskType": 2,
					"status": 3, "createTime": 1710000000000,
					"mcmOwner": "sample-owner", "taskTypeLabel": "英译多", "statusLabel": "英译多翻译中",
				}},
				"total": 1, "page": 1, "pageSize": 20, "totalPages": 1,
			},
		})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{BaseURL: server.URL, AccessToken: "pat", RequestTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.List(context.Background(), "req-1", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	item := result.Items[0]
	if item.MCMOwner == nil || item.MCMOwner.UserKey != "sample-owner" {
		t.Fatalf("mcmOwner = %+v", item.MCMOwner)
	}
	if item.TaskType.Name != "英译多" || item.Status.Name != "英译多翻译中" {
		t.Fatalf("taskType/status labels = %q/%q", item.TaskType.Name, item.Status.Name)
	}
}

func TestClientReadRetriesButWriteDoesNot(t *testing.T) {
	reads := 0
	writes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			reads++
			if reads < 3 {
				http.Error(w, "temporary", http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
				"tasks": []any{}, "total": 0, "page": 1, "pageSize": 20, "totalPages": 0,
			}})
			return
		}
		writes++
		http.Error(w, "temporary", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{BaseURL: server.URL, AccessToken: "pat", RequestTimeout: time.Second, RetryBackoff: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.List(context.Background(), "req-1", 1, 20); err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if reads != 3 {
		t.Fatalf("read attempts = %d, want 3", reads)
	}
	_, _ = client.Link(context.Background(), "order-1", "https://codrive.example.com/project-space/requirements/req-1")
	if writes != 1 {
		t.Fatalf("write attempts = %d, want 1", writes)
	}
}

func TestClientLinkUsesRequirementEndpointAndBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/translation-tasks/order-1/requirement" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 1 || body["requirementUrl"] != "https://codrive.example.com/project-space/requirements/req-1" {
			t.Fatalf("body = %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": "需求关联成功", "data": map[string]any{"task": map[string]any{
			"requirementId": "req-1", "id": "order-1", "name": "title", "taskType": 1,
			"status": 1, "statusLabel": "词条待添加", "taskTypeLabel": "中译英",
			"creator": "sample-creator", "detailUrl": "https://translation.example.com/translation-tasks/order-1",
		}}})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{BaseURL: server.URL, AccessToken: "pat", RequestTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Link(context.Background(), "order-1", "https://codrive.example.com/project-space/requirements/req-1")
	if err != nil || result.Task.ID != "order-1" || result.Task.RequirementID != "req-1" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestClientUnlinkUsesRequirementEndpointWithoutBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/translation-tasks/order-1/requirement" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if len(body) != 0 || r.Header.Get("Content-Type") != "" {
			t.Fatalf("body=%q content-type=%q", body, r.Header.Get("Content-Type"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": "已取消需求关联", "data": map[string]any{"task": map[string]any{
			"id": "order-1", "name": "title", "taskType": 1,
			"status": 1, "statusLabel": "词条待添加", "taskTypeLabel": "中译英",
			"creator": "sample-creator", "detailUrl": "https://translation.example.com/translation-tasks/order-1",
		}}})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{BaseURL: server.URL, AccessToken: "pat", RequestTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Unlink(context.Background(), "order-1")
	if err != nil || result.Task.ID != "order-1" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestClientReadsPublishedErrorField(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "该翻译单已关联其他需求"})
	}))
	defer server.Close()

	client, err := NewClient(ClientConfig{BaseURL: server.URL, AccessToken: "pat", RequestTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Link(context.Background(), "order-1", "https://codrive.example.com/project-space/requirements/req-1")
	var clientErr *ClientError
	if !errors.As(err, &clientErr) || clientErr.HTTPStatus != http.StatusConflict || clientErr.Message != "该翻译单已关联其他需求" {
		t.Fatalf("error = %#v", err)
	}
}
