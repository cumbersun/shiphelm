package consumer

import (
	"path/filepath"
	"testing"
	"time"

	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
)

func TestBugStoredSpaceReachesPayloadScopeAndMetadata(t *testing.T) {
	loaded, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}
	match := loaded.MatchRoute("POST", "/api/bugs")
	if match == nil {
		t.Fatal("bug create route is missing")
	}

	payload := map[string]any{
		"id":      "bug-1",
		"bugId":   "bug-1",
		"spaceId": "space-direct",
	}
	ApplyFinalPayloadConfig(payload, match.ResourceCfg, match.RouteCfg)

	metadata, ok := payload["metadata"].(map[string]any)
	if !ok || metadata["codriveSpaceId"] != "space-direct" {
		t.Fatalf("metadata = %#v, want codriveSpaceId=space-direct", payload["metadata"])
	}

	envelope := buildEnvelope(
		"event-1", "bug.created", "bug", "bug-1", "bug", "bug-1", 1,
		time.Unix(1, 0), "test", payload, match.ResourceCfg, model.RequestEvent{},
	)
	if envelope.Payload["spaceId"] != "space-direct" || envelope.Scope["spaceId"] != "space-direct" {
		t.Fatalf("space not propagated: payload=%#v scope=%#v", envelope.Payload, envelope.Scope)
	}
}
