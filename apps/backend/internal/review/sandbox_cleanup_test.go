package review

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReviewReleasesOnlyAfterArtifactDownload(t *testing.T) {
	downloaded := false
	cleaned := false
	sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !downloaded {
			t.Error("Pod released before artifact download")
		}
		var body struct {
			Session struct {
				UserID   string `json:"user_id"`
				ThreadID string `json:"thread_id"`
			} `json:"session"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Session.UserID != "owner" || body.Session.ThreadID != "thread" {
			t.Errorf("wrong identity: %+v", body)
		}
		cleaned = true
		w.Write([]byte(`{"code":0,"data":{"status":"deleted"}}`))
	}))
	defer sandbox.Close()
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "a", ModelName: "m", SandboxBaseURL: sandbox.URL})
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread"}`), nil
		case "/api/v1/threads/thread/runs/wait":
			return jsonHTTPResponse(`{"messages":[]}`), nil
		case "/api/v1/threads/thread/files/download":
			downloaded = true
			return jsonHTTPResponse(validSuggestionJSON()), nil
		default:
			t.Fatalf("unexpected route %s", r.URL.Path)
			return nil, nil
		}
	})
	result, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "message", "owner", "work")
	if err != nil || result == nil || !cleaned {
		t.Fatalf("result=%+v err=%v cleaned=%v", result, err, cleaned)
	}
}
