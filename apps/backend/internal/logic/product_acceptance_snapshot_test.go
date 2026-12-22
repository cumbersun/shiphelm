package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

type frozenAttachmentStorage struct {
	storage.Client
	calls int
	key   string
	body  []byte
}

func (s *frozenAttachmentStorage) Get(_ context.Context, key string) ([]byte, error) {
	s.calls++
	s.key = key
	return s.body, nil
}
func TestAcceptanceSnapshotAttachmentReadsFrozenBytes(t *testing.T) {
	body := []byte("frozen bytes")
	sum := sha256.Sum256(body)
	fake := &frozenAttachmentStorage{body: body}
	service := &svc.ServiceContext{Config: config.Config{ObjectStorage: config.ObjectStorageConf{Bucket: "private-bucket"}}, StorageClient: fake}
	asset := productacceptance.SnapshotAttachment{Kind: "storage", Bucket: "private-bucket", ObjectKey: "frozen/key", FileName: "proof.png", ContentType: "image/png", SizeBytes: int64(len(body)), Checksum: hex.EncodeToString(sum[:])}
	got, err := readAcceptanceSnapshotAttachment(context.Background(), service, asset)
	if err != nil || string(got.Body) != string(body) || fake.key != "frozen/key" || !got.Restricted {
		t.Fatalf("read %+v %v", got, err)
	}
	fake.body = []byte("overwritten bytes")
	if _, err := readAcceptanceSnapshotAttachment(context.Background(), service, asset); err == nil {
		t.Fatal("mutable object replaced frozen evidence")
	}
	asset.Bucket = "other-bucket"
	if _, err := readAcceptanceSnapshotAttachment(context.Background(), service, asset); err == nil || fake.calls != 2 {
		t.Fatal("read arbitrary bucket through current storage client")
	}
}
