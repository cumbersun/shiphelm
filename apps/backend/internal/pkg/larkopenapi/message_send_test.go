package larkopenapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendMessageWithUUIDDistinguishesDocumentedRejection(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		code   int
	}{
		{"bot not in group", http.StatusBadRequest, `{"code":230002,"msg":"private chat context"}`, 230002},
		{"group restricts sending", http.StatusBadRequest, `{"code":230018}`, 230018},
		{"missing permission", http.StatusOK, `{"code":230027}`, 230027},
		{"server failure", http.StatusServiceUnavailable, `{"code":230002}`, 0},
		{"undocumented failure", http.StatusBadRequest, `{"code":235555}`, 0},
		{"invalid error body", http.StatusBadRequest, `{"code":230002`, 0},
		{"missing receipt", http.StatusOK, `{"code":0,"data":{}}`, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
					_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"test-token","expire":7200}`))
					return
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			client := NewClient(Config{Enabled: true, BaseURL: server.URL, AppID: "app", AppSecret: "secret"})
			id, err := client.SendMessageWithUUID(context.Background(), "oc_group", "chat_id", "interactive", `{}`, "intent-1")
			if id != "" || err == nil {
				t.Fatalf("id=%q err=%v", id, err)
			}
			var rejection interface{ MessageRejectionCode() int }
			if errors.As(err, &rejection) != (tt.code != 0) {
				t.Fatalf("unexpected rejection classification: %v", err)
			}
			if tt.code != 0 && rejection.MessageRejectionCode() != tt.code {
				t.Fatalf("rejection code=%d, want %d", rejection.MessageRejectionCode(), tt.code)
			}
		})
	}
}

func TestSendMessageWithUUIDReturnsMessageIDAndReusesIntentKey(t *testing.T) {
	var gotUUID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"test-token","expire":7200}`))
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/open-apis/im/v1/messages" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("receive_id_type") != "chat_id" {
			t.Errorf("receive_id_type=%q", r.URL.Query().Get("receive_id_type"))
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("authorization=%q", r.Header.Get("Authorization"))
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		gotUUID = payload["uuid"]
		if payload["receive_id"] != "oc_group" || payload["msg_type"] != "interactive" {
			t.Errorf("payload=%v", payload)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_sent"}}`))
	}))
	defer server.Close()
	client := NewClient(Config{Enabled: true, BaseURL: server.URL, AppID: "app", AppSecret: "secret"})
	gotID, err := client.SendMessageWithUUID(context.Background(), "oc_group", "chat_id", "interactive", `{}`, "intent-1")
	if err != nil || gotID != "om_sent" || gotUUID != "intent-1" {
		t.Fatalf("messageID=%s uuid=%s err=%v", gotID, gotUUID, err)
	}
}

func TestSendMessageWithUUIDRejectsEmptyIntentID(t *testing.T) {
	client := NewClient(Config{Enabled: true, BaseURL: "http://127.0.0.1", AppID: "app", AppSecret: "secret"})
	if _, err := client.SendMessageWithUUID(context.Background(), "oc_group", "chat_id", "interactive", `{}`, " "); err == nil {
		t.Fatal("empty idempotency key must be rejected")
	}
}
