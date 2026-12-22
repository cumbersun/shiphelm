package contextconsumer_test

import (
	"os"
	"path/filepath"
	"testing"

	contextconsumer "gateai_aicp/apps/data-platform/internal/consumer/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

func TestDecodeProcessRequest(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "..", "packages", "data-platform-contract", "testdata", "context", "file_dirty_v1.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	request, err := contextconsumer.DecodeProcessRequest(data)
	if err != nil {
		t.Fatalf("DecodeProcessRequest() error = %v", err)
	}
	if request.Trigger != domain.TriggerRealtime || request.Ref.ObjectID != "artifact-001" {
		t.Fatalf("unexpected request: %+v", request)
	}
}

func TestDecodeProcessRequestRestoresActivityAttachmentTaskArtifactAlias(t *testing.T) {
	data := []byte(`{
		"event_id":"10000000-0000-4000-8000-000000000009",
		"module":"context",
		"event_type":"sync_file",
		"namespace_id":"default",
		"occurred_at":"2026-09-01T08:00:00Z",
		"schema_version":1,
		"payload":{"sync_mode":"OBJECT_DIRTY","object_type":"task_artifact","object_id":"activity_attachment:attachment-1"}
	}`)
	request, err := contextconsumer.DecodeProcessRequest(data)
	if err != nil {
		t.Fatal(err)
	}
	if request.Ref.ObjectType != contextv1.ObjectActivityAttachment || request.Ref.ObjectID != "attachment-1" {
		t.Fatalf("unexpected normalized request: %+v", request)
	}
}

func TestDecodeProcessRequestRejectsEmptyActivityAttachmentAlias(t *testing.T) {
	data := []byte(`{
		"event_id":"10000000-0000-4000-8000-000000000009",
		"module":"context",
		"event_type":"sync_file",
		"namespace_id":"default",
		"occurred_at":"2026-09-01T08:00:00Z",
		"schema_version":1,
		"payload":{"sync_mode":"OBJECT_DIRTY","object_type":"task_artifact","object_id":"activity_attachment:"}
	}`)
	if _, err := contextconsumer.DecodeProcessRequest(data); err == nil {
		t.Fatal("empty activity attachment alias must be rejected")
	}
}
