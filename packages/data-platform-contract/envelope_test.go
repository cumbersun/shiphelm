package contract_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	contract "gateai_aicp/packages/data-platform-contract"
)

func TestDecodeGoldenEnvelope(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "context", "file_dirty_v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := contract.Decode(data)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if envelope.Module != "context" || envelope.SchemaVersion != 1 {
		t.Fatalf("unexpected envelope: %+v", envelope)
	}
}

func TestDecodeRejectsMissingEventID(t *testing.T) {
	_, err := contract.Decode([]byte(`{
		"module":"context",
		"event_type":"sync_file",
		"namespace_id":"default",
		"occurred_at":"2026-08-17T12:00:00Z",
		"schema_version":1,
		"payload":{}
	}`))
	if !errors.Is(err, contract.ErrInvalidEnvelope) {
		t.Fatalf("Decode() error = %v, want ErrInvalidEnvelope", err)
	}
}
