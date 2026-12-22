package larkopenapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReplyMessageWithUUIDUsesExactSourceAndFrozenIntent(t *testing.T) {
	var calls int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			w.Write([]byte(`{"code":0,"tenant_access_token":"test","expire":7200}`))
			return
		}
		calls++
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Method != "POST" || r.URL.Path != "/open-apis/im/v1/messages/om_question/reply" || body["uuid"] != "intent" || body["content"] != `{"text":"冻结目录"}` {
			t.Error("reply source/body/UUID changed")
		}
		w.Write([]byte(`{"code":0,"data":{"message_id":"om_reply"}}`))
	}))
	defer s.Close()
	c := NewClient(Config{Enabled: true, BaseURL: s.URL, AppID: "app", AppSecret: "secret"})
	for i := 0; i < 2; i++ {
		id, e := c.ReplyMessageWithUUID(context.Background(), "om_question", "text", `{"text":"冻结目录"}`, "intent")
		if e != nil || id != "om_reply" {
			t.Fatal(e)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	if _, e := c.ReplyMessageWithUUID(context.Background(), "om_question", "text", "{}", ""); e == nil || calls != 2 {
		t.Fatal("empty intent reached network")
	}
}

func TestReplyCardWithUUIDUsesInteractiveThread(t *testing.T) {
	var body map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			w.Write([]byte(`{"code":0,"tenant_access_token":"test","expire":7200}`))
			return
		}
		if r.URL.Path != "/open-apis/im/v1/messages/om_root/reply" {
			t.Error(r.URL.Path)
		}
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
			t.Fatal(e)
		}
		w.Write([]byte(`{"code":0,"data":{"message_id":"om_detail"}}`))
	}))
	defer s.Close()
	c := NewClient(Config{Enabled: true, BaseURL: s.URL, AppID: "app", AppSecret: "secret"})
	id, e := c.ReplyCardWithUUID(context.Background(), "om_root", `{"elements":[]}`, "stable")
	if e != nil || id != "om_detail" || body["reply_in_thread"] != true || body["msg_type"] != "interactive" || body["uuid"] != "stable" {
		t.Fatal(id, e, body)
	}
}

func TestReplyCardRateLimitPreservesRetryAfter(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			w.Write([]byte(`{"code":0,"tenant_access_token":"test","expire":7200}`))
			return
		}
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
		w.Write([]byte(`{"code":99991400}`))
	}))
	defer s.Close()
	c := NewClient(Config{Enabled: true, BaseURL: s.URL, AppID: "app", AppSecret: "secret"})
	_, e := c.ReplyCardWithUUID(context.Background(), "om_root", `{}`, "stable")
	limited, ok := e.(*MessageRateLimitError)
	if !ok || limited.RetryAfterSeconds != 120 {
		t.Fatal(e)
	}
}
