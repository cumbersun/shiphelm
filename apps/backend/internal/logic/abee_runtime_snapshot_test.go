package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"strings"
	"testing"
)

func TestAbeeRuntimeSnapshotIsSafeStableAndDetectsConfigDrift(t *testing.T) {
	c := config.LarkAbeeConf{AppID: "cli_fixture", AppSecret: "synthetic-private-runtime-secret", TodoDebugRunID: "run-a", TodoDebugChatIDs: []string{"oc_fixture"}, DailySummarySendTime: "08:30"}
	raw, hash := abeeRuntimeConfigSnapshot("test", c)
	if strings.Contains(string(raw), c.AppSecret) || strings.Contains(string(raw), "AppSecret") {
		t.Fatal("runtime snapshot exposed secret")
	}
	var got map[string]any
	if json.Unmarshal(raw, &got) != nil || got["TodoDebugRunID"] != "run-a" || got["DailySummarySendTime"] != "08:30" {
		t.Fatal("effective config snapshot missing gates")
	}
	raw2, hash2 := abeeRuntimeConfigSnapshot("test", c)
	if string(raw) != string(raw2) || hash != hash2 {
		t.Fatal("same loaded config has unstable fingerprint")
	}
	c.AppSecret = "another-private-secret"
	_, same := abeeRuntimeConfigSnapshot("test", c)
	if same != hash {
		t.Fatal("credential accidentally entered observable config hash")
	}
	c.TodoDebugRunID = "run-b"
	_, changed := abeeRuntimeConfigSnapshot("test", c)
	if changed == hash {
		t.Fatal("saved-vs-loaded campaign drift cannot be detected")
	}
	c.TodoDebugRunID = "run-a"
	c.DailySummaryEnabled = true
	_, changed = abeeRuntimeConfigSnapshot("test", c)
	if changed == hash {
		t.Fatal("formal scheduling drift cannot be detected")
	}
}
