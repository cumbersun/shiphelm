package larkopenapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"
)

func TestListChatMemberOpenIDsRequiresCompleteAuthorizedPages(t *testing.T) {
	for _, mode := range []string{"ok", "later_error", "loop", "security_limit", "wrong_type", "missing_more"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/open-apis/im/v1/chats/oc_one/members" || r.URL.Query().Get("member_id_type") != "open_id" || r.Method != "GET" {
					t.Error("invalid membership request")
				}
				if calls == 1 {
					fmt.Fprint(w, `{"code":0,"data":{"items":[{"member_id_type":"open_id","member_id":"ou_a"}],"has_more":true,"page_token":"next"}}`)
					return
				}
				if r.URL.Query().Get("page_token") != "next" {
					t.Error("missing page token")
				}
				switch mode {
				case "ok":
					fmt.Fprint(w, `{"code":0,"data":{"items":[{"member_id_type":"open_id","member_id":"ou_b"}],"has_more":false}}`)
				case "later_error":
					fmt.Fprint(w, `{"code":403,"msg":"denied"}`)
				case "loop":
					fmt.Fprint(w, `{"code":0,"data":{"items":[],"has_more":true,"page_token":"next"}}`)
				case "security_limit":
					fmt.Fprint(w, `{"code":0,"data":{"items":[],"has_more":false,"trigger_security_conf_limit":true}}`)
				case "wrong_type":
					fmt.Fprint(w, `{"code":0,"data":{"items":[{"member_id_type":"user_id","member_id":"a"}],"has_more":false}}`)
				case "missing_more":
					fmt.Fprint(w, `{"code":0,"data":{"items":[]}}`)
				}
			})
			ids, err := c.ListChatMemberOpenIDs(context.Background(), "oc_one")
			if mode == "ok" {
				if err != nil || len(ids) != 2 || ids[0] != "ou_a" || ids[1] != "ou_b" {
					t.Fatalf("ids=%v err=%v", ids, err)
				}
			} else if err == nil || len(ids) != 0 {
				t.Fatalf("partial membership escaped: ids=%v err=%v", ids, err)
			}
		})
	}
}

func TestGetChatModeDoesNotConfusePrivateGroupWithPrivateChat(t *testing.T) {
	for _, mode := range []string{"group", "topic", "p2p", ""} {
		t.Run(mode, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/open-apis/im/v1/chats/oc_one" {
					t.Error("wrong endpoint")
				}
				fmt.Fprintf(w, `{"code":0,"data":{"chat_mode":%q,"chat_type":"private"}}`, mode)
			})
			got, err := c.GetChatMode(context.Background(), "oc_one")
			if mode == "" {
				if err == nil {
					t.Fatal("missing chat mode accepted")
				}
			} else if err != nil || got != mode {
				t.Fatalf("mode=%s err=%v", got, err)
			}
		})
	}
}

func TestIsInChatRequiresPositiveTargetScopedResponse(t *testing.T) {
	for _, tt := range []struct {
		body          string
		joined, known bool
	}{
		{`{"code":0,"data":{"is_in_chat":true}}`, true, true},
		{`{"code":0,"data":{"is_in_chat":false}}`, false, true},
		{`{"code":0,"data":{}}`, false, false},
		{`{"data":{"is_in_chat":true}}`, false, false},
		{`{"code":403,"data":{"is_in_chat":true}}`, false, false},
	} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/open-apis/im/v1/chats/oc_one/members/is_in_chat" {
				t.Error("unexpected membership request")
			}
			fmt.Fprint(w, tt.body)
		})
		got, err := c.IsInChat(context.Background(), "oc_one")
		if got != tt.joined || (err == nil) != tt.known {
			t.Fatalf("membership response %s: %v, %v", tt.body, got, err)
		}
	}
}

func TestIsInChatUsesExistingInventoryOnlyForMissingApplicationScope(t *testing.T) {
	for _, tc := range []struct {
		status, code int
		list         bool
	}{{400, 99991672, true}, {200, 99991672, true}, {403, 232024, false}, {429, 99991400, false}} {
		pages := 0
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/open-apis/im/v1/chats/oc_one/members/is_in_chat":
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"code":%d}`, tc.code)
			case "/open-apis/im/v1/chats":
				pages++
				fmt.Fprint(w, `{"code":0,"data":{"items":[{"chat_id":"oc_one"}],"has_more":false}}`)
			default:
				t.Error("unexpected endpoint")
			}
		})
		joined, err := c.IsInChat(context.Background(), "oc_one")
		if joined != tc.list || (err == nil) != tc.list || (pages == 1) != tc.list {
			t.Fatalf("code=%d pages=%d joined=%v err=%v", tc.code, pages, joined, err)
		}
	}
}
