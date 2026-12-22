package larkopenapi

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestListChatMessagesPageUsesSecondWindowAndKeepsEvidenceMetadata(t *testing.T) {
	var got url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/open-apis/im/v1/messages" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer t-test" {
			t.Error("missing bot token")
		}
		got = r.URL.Query()
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"message_id":"om_1","chat_id":"oc_1","root_id":"om_root","parent_id":"om_parent","msg_type":"text","create_time":"1790524800000","update_time":"1790524801000","updated":true,"deleted":false,"sender":{"id":"ou_author","sender_type":"user"},"body":{"content":"{\"text\":\"hello\"}"}}],"page_token":"next","has_more":true}}`))
	})
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, time.FixedZone("UTC+08", 8*3600))
	page, err := c.ListChatMessagesPage(context.Background(), "oc_1", start, start.Add(24*time.Hour), "previous")
	if err != nil {
		t.Fatal(err)
	}
	if got.Get("container_id_type") != "chat" || got.Get("container_id") != "oc_1" ||
		got.Get("start_time") != "1790524800" || got.Get("end_time") != "1790611200" ||
		got.Get("page_size") != "50" || got.Get("page_token") != "previous" {
		t.Fatalf("wrong query: %v", got)
	}
	if !page.HasMore || page.PageToken != "next" || len(page.Items) != 1 {
		t.Fatalf("page = %+v", page)
	}
	m := page.Items[0]
	if m.MessageID != "om_1" || m.RootID != "om_root" || m.ParentID != "om_parent" ||
		m.CreateTime != "1790524800000" || !m.Updated || m.Deleted ||
		m.Sender.ID != "ou_author" || m.Body.Content == "" {
		t.Fatalf("evidence metadata lost: %+v", m)
	}
}

func TestListChatMessagesPageRejectsIncompletePagination(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[],"has_more":true}}`))
	})
	start := time.Unix(1790524800, 0)
	_, err := c.ListChatMessagesPage(context.Background(), "oc_1", start, start.Add(time.Hour), "")
	if err == nil || !strings.Contains(err.Error(), "page_token") {
		t.Fatalf("expected missing cursor error, got %v", err)
	}
}

func TestListChatMessagesPageRejectsInvalidWindowBeforeRequest(t *testing.T) {
	c := newTestClient(t, func(tw http.ResponseWriter, _ *http.Request) {
		t.Error("invalid window should not call Lark")
	})
	start := time.Unix(1790524800, 0)
	if _, err := c.ListChatMessagesPage(context.Background(), "oc_1", start, start, ""); err == nil {
		t.Fatal("expected invalid window error")
	}
}

func TestListChatMessagesPagePreservesLarkError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":99991672,"msg":"access denied"}`))
	})
	start := time.Unix(1790524800, 0)
	_, err := c.ListChatMessagesPage(context.Background(), "oc_1", start, start.Add(time.Hour), "")
	if err == nil || !strings.Contains(err.Error(), "99991672") {
		t.Fatalf("expected Lark code, got %v", err)
	}
}

func TestListChatMessagesReadsAllPages(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch calls {
		case 1:
			if r.URL.Query().Get("page_token") != "" {
				t.Errorf("first page token = %q", r.URL.Query().Get("page_token"))
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"message_id":"om_1"}],"page_token":"next","has_more":true}}`))
		case 2:
			if r.URL.Query().Get("page_token") != "next" {
				t.Errorf("second page token = %q", r.URL.Query().Get("page_token"))
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"message_id":"om_2"}],"has_more":false}}`))
		default:
			t.Error("unexpected extra page")
		}
	})
	start := time.Unix(1790524800, 0)
	items, err := c.ListChatMessages(context.Background(), "oc_1", start, start.Add(time.Hour))
	if err != nil || calls != 2 || len(items) != 2 || items[0].MessageID != "om_1" || items[1].MessageID != "om_2" {
		t.Fatalf("items=%+v calls=%d err=%v", items, calls, err)
	}
}

func TestListChatMessagesRejectsRepeatedCursor(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[],"page_token":"same","has_more":true}}`))
	})
	start := time.Unix(1790524800, 0)
	items, err := c.ListChatMessages(context.Background(), "oc_1", start, start.Add(time.Hour))
	if err == nil || !strings.Contains(err.Error(), "repeated page_token") || items != nil || calls != 2 {
		t.Fatalf("items=%+v calls=%d err=%v", items, calls, err)
	}
}

func TestListChatMessagesDiscardsPartialPagesOnError(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"message_id":"om_1"}],"page_token":"next","has_more":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":99991672,"msg":"access denied"}`))
	})
	start := time.Unix(1790524800, 0)
	items, err := c.ListChatMessages(context.Background(), "oc_1", start, start.Add(time.Hour))
	if err == nil || !strings.Contains(err.Error(), "99991672") || items != nil || calls != 2 {
		t.Fatalf("items=%+v calls=%d err=%v", items, calls, err)
	}
}

func TestListThreadMessagesPageDoesNotUseTimeFilters(t *testing.T) {
	var got url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		if r.URL.Path != "/open-apis/im/v1/messages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[],"has_more":false}}`))
	})
	page, err := c.ListThreadMessagesPage(context.Background(), "omt_thread", "next")
	if err != nil {
		t.Fatal(err)
	}
	if got.Get("container_id_type") != "thread" || got.Get("container_id") != "omt_thread" ||
		got.Get("page_token") != "next" || got.Get("start_time") != "" || got.Get("end_time") != "" ||
		got.Get("page_size") != "50" || page.HasMore {
		t.Fatalf("query=%v page=%+v", got, page)
	}
}

func TestListThreadMessagesReadsAllPages(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("container_id_type") != "thread" {
			t.Errorf("container_id_type = %q", r.URL.Query().Get("container_id_type"))
		}
		if calls == 1 {
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"message_id":"om_reply_1","create_time":"1790524800000"}],"page_token":"next","has_more":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"message_id":"om_reply_2","create_time":"1790614800000"}],"has_more":false}}`))
	})
	items, err := c.ListThreadMessages(context.Background(), "omt_thread")
	if err != nil || calls != 2 || len(items) != 2 || items[0].MessageID != "om_reply_1" || items[1].MessageID != "om_reply_2" {
		t.Fatalf("items=%+v calls=%d err=%v", items, calls, err)
	}
}

func TestGetMessageContentsRetainsForwardChildren(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/open-apis/im/v1/messages/om_forward" {
			t.Errorf("path=%s", r.URL.Path)
		}
		w.Write([]byte(`{"code":0,"data":{"items":[{"message_id":"om_forward","chat_id":"oc_local","msg_type":"merge_forward"},{"message_id":"om_child","upper_message_id":"om_forward","chat_id":"oc_source","msg_type":"text","body":{"content":"old topic"}}]}}`))
	})
	items, err := c.GetMessageContents(context.Background(), "om_forward")
	if err != nil || len(items) != 2 || items[1].UpperMessageID != "om_forward" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}
