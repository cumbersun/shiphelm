package topology

import (
	"path/filepath"
	"testing"
)

func TestArtifactUploadRoutesUseTheirActualStorageResource(t *testing.T) {
	t.Parallel()
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(repository configs) error = %v", err)
	}

	tests := []struct {
		name           string
		method         string
		path           string
		resource       string
		event          string
		payloadProfile string
	}{
		{name: "agent internal upload", method: "POST", path: "/internal/v1/tasks/task-1/artifacts", resource: "artifact"},
		{name: "agent internal update", method: "PATCH", path: "/internal/v1/tasks/task-1/artifacts/artifact-1", resource: "artifact"},
		{name: "agent proxy upload", method: "POST", path: "/tasks/task-1/artifacts", resource: "artifact"},
		{name: "agent proxy update", method: "PATCH", path: "/tasks/task-1/artifacts/artifact-1", resource: "artifact"},
		// REQ-3560：Agent 直传的 complete 请求就是"物料已创建"的时刻，必须产生 artifact.created，
		// 否则新建的 Artifact 进不了 Nexus/Webhook 链路。
		{name: "agent artifact upload complete", method: "POST", path: "/api/agent/artifact-uploads/upload-1:complete", resource: "artifact"},
		{name: "manual requirement upload", method: "POST", path: "/api/requirements/requirement-1/artifacts", resource: "artifact"},
		{name: "manual requirement link", method: "POST", path: "/api/requirements/requirement-1/artifacts/links", resource: "artifact"},
		{name: "manual requirement patch", method: "PATCH", path: "/api/requirements/requirement-1/artifacts/artifact-1", resource: "artifact"},
		{name: "manual requirement finalization", method: "POST", path: "/api/requirements/requirement-1/artifacts/artifact-1/finalization", resource: "artifact", event: "updated"},
		{name: "manual requirement delete", method: "DELETE", path: "/api/requirements/requirement-1/artifacts/artifact-1", resource: "artifact", event: "deleted", payloadProfile: "deleted"},
		{name: "standalone project material", method: "POST", path: "/api/projects/materials", resource: "projectMaterialArtifact"},
		{name: "project material", method: "POST", path: "/api/projects/project-1/materials", resource: "projectMaterialArtifact"},
	}

	for _, tt := range tests {
		testCase := tt
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			match := loaded.MatchRoute(testCase.method, testCase.path)
			if match == nil || match.RouteCfg == nil {
				t.Fatalf("MatchRoute(%s, %s) returned no match", testCase.method, testCase.path)
			}
			if match.Resource != testCase.resource {
				t.Fatalf("resource = %q, want %q", match.Resource, testCase.resource)
			}
			if testCase.event != "" && match.RouteCfg.Event != testCase.event {
				t.Fatalf("event = %q, want %q", match.RouteCfg.Event, testCase.event)
			}
			if testCase.payloadProfile != "" && match.RouteCfg.PayloadProfile != testCase.payloadProfile {
				t.Fatalf("payloadProfile = %q, want %q", match.RouteCfg.PayloadProfile, testCase.payloadProfile)
			}
		})
	}

}
