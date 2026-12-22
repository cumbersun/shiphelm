package logic

import (
	"bytes"
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

type imageBridgeStorage struct {
	storage.Client
	input storage.PutObjectInput
	puts  int
	err   error
}

func (s *imageBridgeStorage) Put(_ context.Context, in storage.PutObjectInput) (storage.ObjectInfo, error) {
	s.input = in
	s.puts++
	return storage.ObjectInfo{Key: in.Key, ContentType: in.ContentType, SizeBytes: int64(len(in.Body))}, s.err
}

type imageBridgeObjects struct {
	model.StorageObjectsModel
	rows []*model.StorageObject
}

func (s *imageBridgeObjects) Insert(_ context.Context, row *model.StorageObject) error {
	s.rows = append(s.rows, row)
	return nil
}
func bridgeTestService() (*svc.ServiceContext, *imageBridgeStorage, *imageBridgeObjects) {
	store := &imageBridgeStorage{}
	rows := &imageBridgeObjects{}
	return &svc.ServiceContext{Config: config.Config{ObjectStorage: config.ObjectStorageConf{BaseURL: "https://images.example", Bucket: "materials"}}, StorageClient: store, ModelStores: svc.ModelStores{StorageObjectsModel: rows}}, store, rows
}
func TestLarkImageBridgePersistsRawBytesAndMappedActor(t *testing.T) {
	service, store, rows := bridgeTestService()
	// Above the base64 MCP limit: the server bridge uses raw multipart bytes.
	data := append(tinyPNG(t), make([]byte, 600*1024)...)
	url, err := NewLarkAbeeImageUploader(service).UploadImage(context.Background(), "mapped-user", larkabee.UploadFile{Name: "screenshot.png", Data: data})
	if err != nil {
		t.Fatal(err)
	}
	if url == "" || !bytes.Equal(store.input.Body, data) || store.input.ContentType != "image/png" {
		t.Fatalf("bad persisted image: url=%q input=%+v", url, store.input)
	}
	if len(rows.rows) != 1 || rows.rows[0].CreatedBy.String != "mapped-user" || rows.rows[0].Status != "ACTIVE" {
		t.Fatalf("bad metadata: %+v", rows.rows)
	}
}
func TestLarkImageBridgeRejectsUnmappedOrNonImage(t *testing.T) {
	for _, tc := range []struct {
		user, name string
		data       []byte
	}{{"", "a.png", tinyPNG(t)}, {"user", "fake.png", []byte("not an image")}, {"user", "payload.svg", []byte("<svg><script>alert(1)</script></svg>")}} {
		service, store, _ := bridgeTestService()
		_, err := NewLarkAbeeImageUploader(service).UploadImage(context.Background(), tc.user, larkabee.UploadFile{Name: tc.name, Data: tc.data})
		if err == nil || store.puts != 0 {
			t.Fatalf("invalid upload accepted: %+v", tc)
		}
	}
}
func TestLarkImageBridgeStorageFailureDoesNotInventURL(t *testing.T) {
	service, store, rows := bridgeTestService()
	store.err = errors.New("offline")
	url, err := NewLarkAbeeImageUploader(service).UploadImage(context.Background(), "user", larkabee.UploadFile{Name: "a.png", Data: tinyPNG(t)})
	if err == nil || url != "" || len(rows.rows) != 0 {
		t.Fatalf("url=%q err=%v rows=%d", url, err, len(rows.rows))
	}
}
