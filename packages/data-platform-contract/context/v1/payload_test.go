package contextv1_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	contract "gateai_aicp/packages/data-platform-contract"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

func TestPayloadGoldenContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "context", "file_dirty_v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := contract.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := contract.DecodePayload[contextv1.Payload](envelope)
	if err != nil {
		t.Fatal(err)
	}
	if err := payload.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if payload.ObjectType != contextv1.ObjectTaskArtifact {
		t.Fatalf("object_type = %q", payload.ObjectType)
	}
}

func TestPayloadRejectsUnknownObjectType(t *testing.T) {
	payload := contextv1.Payload{
		SyncMode:   contextv1.SyncModeObjectDirty,
		ObjectType: contextv1.ObjectType("unknown"),
		ObjectID:   "id-1",
	}
	if err := payload.Validate(); !errors.Is(err, contract.ErrInvalidPayload) {
		t.Fatalf("Validate() error = %v, want ErrInvalidPayload", err)
	}
}

func TestPayloadJSONUsesStableFieldNames(t *testing.T) {
	data, err := json.Marshal(contextv1.Payload{
		SyncMode:   contextv1.SyncModeObjectDirty,
		ObjectType: contextv1.ObjectTaskArtifact,
		ObjectID:   "artifact-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"sync_mode":"OBJECT_DIRTY","object_type":"task_artifact","object_id":"artifact-1"}`
	if string(data) != want {
		t.Fatalf("Marshal() = %s, want %s", data, want)
	}
}
