package larkopenapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestNotificationTargetRequiresInternalGroupAndExistingBotMembership(t *testing.T) {
	for _, tc := range []struct {
		name, metadata, member string
		allowed                bool
		dependencyError        bool
	}{
		{"internal group", `"external":false,"chat_mode":"group","chat_status":"normal"`, `true`, true, false},
		{"topic group", `"external":false,"chat_mode":"topic","chat_status":"normal"`, `true`, true, false},
		{"bot not a member", `"external":false,"chat_mode":"group","chat_status":"normal"`, `false`, false, false},
		{"external group", `"external":true,"chat_mode":"group","chat_status":"normal"`, `true`, false, false},
		{"direct message", `"external":false,"chat_mode":"p2p","chat_status":"normal"`, `true`, false, false},
		{"dissolved", `"external":false,"chat_mode":"group","chat_status":"dissolved"`, `true`, false, false},
		{"tenant metadata irrelevant", `"external":false,"chat_mode":"group","chat_status":"normal","tenant_key":"other"`, `true`, true, false},
		{"missing metadata", `"chat_mode":"group","chat_status":"normal"`, `true`, false, false},
		{"API scope error", `"external":false,"chat_mode":"group","chat_status":"normal"`, `error`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/open-apis/im/v1/chats/oc_test") {
					t.Fatal(r.Method, r.URL.Path)
				}
				if strings.HasSuffix(r.URL.Path, "/members/is_in_chat") {
					if tc.member == "error" {
						fmt.Fprint(w, `{"code":99991672}`)
						return
					}
					fmt.Fprintf(w, `{"code":0,"data":{"is_in_chat":%s}}`, tc.member)
				} else {
					fmt.Fprintf(w, `{"code":0,"data":{%s}}`, tc.metadata)
				}
			})
			allowed, err := client.CanNotifyChat(context.Background(), "oc_test")
			if allowed != tc.allowed || (err != nil) != tc.dependencyError {
				t.Fatal(allowed, err)
			}
		})
	}
}
