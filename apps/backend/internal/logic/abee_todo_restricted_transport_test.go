package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoRestrictedTransportCarriesOnlyPlatformModelCredential(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("X-Limen-Codrive-Token") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Limen-Codrive-Space-Id") != "" || r.Header.Get("X-Limen-Token") != "disposable-platform-token" || !strings.HasPrefix(r.Header.Get("X-Gate-User-Id"), "codrive-abee-lark-todo-") {
			t.Error("restricted transport credential/owner contract violated")
		}
		if strings.HasSuffix(r.URL.Path, "/threads") {
			fmt.Fprint(w, `{"thread_id":"one-shot"}`)
			return
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid run request")
		}
		config := body["config"].(map[string]any)["configurable"].(map[string]any)
		if experts, ok := config["expert_mode"].([]any); !ok || len(experts) != 1 || experts[0] != "restricted-planner" {
			t.Error("wrong expert")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"{\\\"schema_version\\\":\\\"1\\\",\\\"action\\\":\\\"read\\\",\\\"view\\\":\\\"mine\\\",\\\"status\\\":\\\"all\\\"}\"}]}\n\n")
	}))
	defer server.Close()
	conf := config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "test-assistant", Token: "disposable-platform-token", LarkDebugToken: "must-not-fallback"}}
	client, err := newAbeeTodoLimenClient(conf, "restricted-planner")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now, MsgType: "text", Content: `{"text":"我的待办"}`}, mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 1}}, members: map[string][]string{"oc_here": {"ou_me"}}}
	_, err = runAbeeTodoRestrictedQuery(context.Background(), client, f, f, f, &todoQueryRowsFake{}, &todoQueryRemoteFake{}, "test", "app", "om_one", "oc_here", "ou_me", []byte("local-disposable-test-key"), time.Minute)
	if err != nil || requests != 2 {
		t.Fatalf("contract failed: requests=%d err=%v", requests, err)
	}
}
