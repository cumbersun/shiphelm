package logic

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math/rand"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestDecodeAgentBugScreenshotAttachmentOnly(t *testing.T) {
	_, err := decodeAgentBugUpdateArguments([]byte(`{"bug_id":"BUG-28553","patch":{"attachment_upload_ids":["11111111-1111-4111-8111-111111111111"]}}`))
	if err != nil {
		t.Fatalf("attachment-only patch must be accepted: %v", err)
	}
}

func TestAgentBugScreenshotUploadAndReadback(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "uploader")
	store := storage.NewLocalClient(t.TempDir(), "attachments")
	objects := &screenshotStorageObjects{}
	attachments := &screenshotAttachments{}
	service := &svc.ServiceContext{
		Config: config.Config{ObjectStorage: config.ObjectStorageConf{
			Bucket: "attachments", Region: "test-region", S3BaseUrl: "https://images.example.test/{key}",
		}},
		StorageClient: store,
	}
	service.StorageObjectsModel = objects
	service.AttachmentsModel = attachments
	service.BugsModel = &projectMaterialBugsModel{bug: &model.Bugs{Id: "bug-1"}}
	logic := NewAgentMCPLogic(ctx, service)
	afterCommit := make([]func(*LifecycleAPILogic), 0)
	logic.lifecycle.afterCommit = &afterCommit

	body := tinyPNG(t)
	uploaded, err := logic.UploadImage(uploadImageRequest("复现截图.png", "image/png", body))
	if err != nil {
		t.Fatal(err)
	}
	if uploaded.UploadID == "" {
		t.Fatal("missing attachable upload ID")
	}
	object := objects.inserted[0]
	binary, err := store.Get(ctx, object.ObjectKey)
	if err != nil || !bytes.Equal(binary, body) {
		t.Fatalf("stored screenshot changed: %v", err)
	}

	if _, err := logic.attachAgentBugScreenshots("bug-1", "other-user", []string{uploaded.UploadID}); !errors.Is(err, ErrAgentArtifactNotFound) {
		t.Fatalf("foreign upload must be hidden, got %v", err)
	}
	if len(attachments.rows) != 0 {
		t.Fatal("unexpected attachment for foreign user")
	}

	first, err := logic.attachAgentBugScreenshots("bug-1", "uploader", []string{uploaded.UploadID})
	if err != nil || len(first) != 1 {
		t.Fatalf("attach = %v, %v", first, err)
	}
	read, total, err := attachments.FindByEntity(ctx, "bug", "bug-1", 0, 100)
	if err != nil || total != 1 || read[0].Id != first[0].ID || read[0].FileUrl != uploaded.URL || read[0].FileName != "复现截图.png" {
		t.Fatalf("wrong attachment readback: %v, %d, %v", read, total, err)
	}
	retry, err := logic.attachAgentBugScreenshots("bug-1", "uploader", []string{uploaded.UploadID})
	if err != nil || len(retry) != 1 || retry[0] != first[0] || len(attachments.rows) != 1 || len(afterCommit) != 1 {
		t.Fatalf("retry should return the same attachment without duplicate writes, got %v, %v", retry, err)
	}
}

func TestAgentBugLocalScreenshotPrepareUsesCodrive(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "uploader")
	objects := &screenshotStorageObjects{}
	service := &svc.ServiceContext{
		Config: config.Config{
			AgentMCP:      config.AgentMCPConf{PublicBaseURL: "https://codrive.example.test"},
			ObjectStorage: config.ObjectStorageConf{Bucket: "attachments"},
		},
		StorageClient: storage.NewLocalClient(t.TempDir(), "attachments"),
	}
	service.StorageObjectsModel = objects
	logic := NewAgentMCPLogic(ctx, service)
	response, err := logic.prepareAgentArtifactBinding(
		agentArtifactUploadBinding{Version: 2, TargetType: "bug", TargetID: "bug-1", SpaceID: "space-1"},
		types.AgentArtifactUploadPrepareRequest{FileName: "原始截图.JPG", SizeBytes: AgentImageUploadMaxBytes + 1},
	)
	if err != nil {
		t.Fatalf("prepare a local JPG larger than the inline limit: %v", err)
	}
	address, err := url.Parse(response.UploadRequest.URL)
	if err != nil || address.Host != "codrive.example.test" || address.Path != AgentBugAttachmentUploadPath+response.UploadID {
		t.Fatal("the local file must be uploaded through Codrive")
	}
	if response.Destination != "bug_attachment" || response.UploadRequest.Headers["Content-Type"] != "image/jpeg" {
		t.Fatal("the JPG extension must select the canonical JPEG type")
	}
	draft := objects.inserted[0]
	if draft.Status != "DRAFT" || strings.Contains(draft.Extra, response.UploadRequest.Headers[AgentBugAttachmentUploadHeader]) {
		t.Fatal("prepare must store a draft and only a digest of the upload signature")
	}
}

func TestAgentBugScreenshotUpdatePostgres(t *testing.T) {
	logic, bugID := newAgentBugAttachmentPostgresFixture(t)
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewGray(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	uploaded, err := logic.UploadImage(uploadImageRequest("screen.jpg", "image/jpeg", jpegBytes.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	update := func(uploadIDs ...string) (*types.AgentActionResponse, error) {
		args, err := json.Marshal(types.AgentBugUpdateArguments{BugID: bugID, Patch: types.AgentBugUpdatePatch{AttachmentUploadIDs: uploadIDs}})
		if err != nil {
			t.Fatal(err)
		}
		return logic.UpdateBug(bugID, &types.AgentWriteRequest{Arguments: args, MCPContext: types.AgentMCPContext{
			ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), MCPTool: "codrive.bug.update",
			SourceApp: "agent-mcp", RequestID: uuid.NewString(),
		}})
	}
	_, err = update(uploaded.UploadID, "ffffffff-ffff-4fff-8fff-ffffffffffff")
	if !errors.Is(err, ErrAgentArtifactNotFound) {
		t.Fatalf("unknown second upload must abort the entire update, got %v", err)
	}
	count, err := logic.svcCtx.AttachmentsModel.CountByEntity(logic.ctx, "bug", bugID)
	if err != nil || count != 0 {
		t.Fatalf("partial attachment leaked after failure: %d, %v", count, err)
	}
	result, err := update(uploaded.UploadID)
	if err != nil {
		t.Fatal(err)
	}
	attached := result.Result.(map[string]any)["attachments"].([]types.AgentBugAttachment)
	detail, err := logic.GetBugDetail(bugID)
	if err != nil {
		t.Fatal(err)
	}
	web, err := NewBugLogic(logic.ctx, logic.svcCtx).Get(bugID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attached) != 1 || len(detail.Attachments) != 1 || detail.Attachments[0] != attached[0] ||
		len(web.Attachments) != 1 || web.Attachments[0].Id != attached[0].ID || web.Attachments[0].FileUrl != uploaded.URL {
		t.Fatalf("attachments differ between save, MCP read, and web read: %#v %#v %#v", attached, detail.Attachments, web.Attachments)
	}
}

func newAgentBugAttachmentPostgresFixture(t *testing.T) (*AgentMCPLogic, string) {
	t.Helper()
	dsn := os.Getenv("AGENT_BUG_ATTACHMENT_TEST_DSN")
	if dsn == "" {
		t.Skip("requires the disposable bug_attachment_test PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var name string
	must(db.Raw("SELECT current_database()").Scan(&name).Error)
	if name != "bug_attachment_test" {
		t.Fatal("dedicated database required")
	}
	must(db.AutoMigrate(&model.Bugs{}))
	must(db.AutoMigrate(&bugDocumentRecord{}))
	must(db.Exec(`
		CREATE TABLE IF NOT EXISTS storage_objects(id uuid PRIMARY KEY,provider text,bucket text,object_key text,region text,content_type text,size_bytes bigint,checksum text,status text,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),created_by uuid,updated_by uuid,deleted_at timestamptz,extra jsonb,UNIQUE(bucket,object_key));
		CREATE TABLE IF NOT EXISTS attachments(id uuid PRIMARY KEY,entity_type text,entity_id text,file_url text,file_name text,created_at timestamptz);
		CREATE TABLE IF NOT EXISTS audit_logs(id uuid DEFAULT gen_random_uuid() PRIMARY KEY,resource_type text,resource_id uuid,action_type text,actor_id uuid,actor_name text,actor_ip text,prev_state jsonb,context jsonb,created_at timestamptz);
		CREATE TABLE IF NOT EXISTS bug_work_items(bug_id text,work_item_id text);
		CREATE TABLE IF NOT EXISTS work_items(id text,assignee_user_id text,deleted_at timestamptz);
		CREATE TABLE IF NOT EXISTS bug_business(bug_id text,business_id text);
	`).Error)
	actor, bugID, space := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Create(&model.Bugs{
		Id: bugID, Title: "Screenshot test", Status: "new", Severity: "major",
		SpaceId: sql.NullString{String: space, Valid: true}, CreatedBy: sql.NullString{String: actor, Valid: true},
	}).Error)
	t.Cleanup(func() {
		db.Exec("DELETE FROM bug_documents WHERE bug_id = ?", bugID)
		db.Exec("DELETE FROM attachments WHERE entity_id = ?", bugID)
		db.Exec("DELETE FROM audit_logs WHERE resource_id = ?", bugID)
		db.Exec("DELETE FROM storage_objects WHERE created_by = ?", actor)
		db.Exec("DELETE FROM bugs WHERE id = ?", bugID)
	})
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	service := &svc.ServiceContext{
		DefaultDB: db, StorageClient: storage.NewLocalClient(t.TempDir(), "attachments"),
		Config: config.Config{
			AgentMCP: config.AgentMCPConf{PublicBaseURL: "https://codrive.example.test"},
			ObjectStorage: config.ObjectStorageConf{
				Bucket: "attachments", Region: "test-region", S3BaseUrl: "https://images.example.test/{key}",
			},
		},
	}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(sqlDB)), db)
	return NewAgentMCPLogic(ctx, service), bugID
}

func TestAgentBugLocalScreenshotUploadPostgres(t *testing.T) {
	logic, bugID := newAgentBugAttachmentPostgresFixture(t)
	ctx, service := logic.ctx, logic.svcCtx
	target := types.AgentArtifactTarget{Type: "bug", ID: bugID}
	store := &v2DocumentStorage{bodies: map[string][]byte{}}
	service.StorageClient = store
	start := time.Now().UTC()
	logic.now = func() time.Time { return start }
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	complete := func(caller *AgentMCPLogic, uploadID string) (*types.AgentActionResponse, error) {
		args, err := json.Marshal(map[string]any{"upload_id": uploadID, "target": target})
		must(t, err)
		return caller.CompleteArtifactUpload(uploadID, &types.AgentWriteRequest{Arguments: args, MCPContext: types.AgentMCPContext{
			ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), MCPTool: "codrive.artifact.upload.complete",
			SourceApp: "agent-mcp", RequestID: uuid.NewString(),
		}}, target)
	}
	img := image.NewGray(image.Rect(0, 0, 1080, 1080))
	_, err := rand.New(rand.NewSource(28553)).Read(img.Pix)
	must(t, err)
	var jpg, pngBytes bytes.Buffer
	must(t, jpeg.Encode(&jpg, img, &jpeg.Options{Quality: 95}))
	must(t, png.Encode(&pngBytes, img))

	attachmentIDs := map[string]bool{}
	for _, sample := range []struct {
		name, mime string
		data       []byte
	}{
		{"复现 截图.JPG", "image/jpeg", jpg.Bytes()},
		{"screenshot.png", "image/png", pngBytes.Bytes()},
	} {
		t.Run(sample.name, func(t *testing.T) {
			size := int64(len(sample.data))
			if size <= AgentImageUploadMaxBytes {
				t.Fatalf("fixture must exceed the inline size, got %d bytes", size)
			}
			prepared, err := logic.PrepareArtifactTargetUpload(target, types.AgentArtifactUploadPrepareRequest{
				FileName: sample.name, SizeBytes: size, ContentType: sample.mime, ChecksumSHA256: attachmentUploadSHA256(sample.data),
			})
			must(t, err)
			if prepared.Destination != "bug_attachment" || prepared.Target.ID != bugID {
				t.Fatal("photo must be bound to the Bug description")
			}
			id := prepared.UploadID
			signature := prepared.UploadRequest.Headers[AgentBugAttachmentUploadHeader]
			_, err = complete(logic, id)
			if !errors.Is(err, ErrAgentUploadNotFound) {
				t.Fatalf("cannot attach before bytes arrive, got %v", err)
			}
			if err = logic.ReceiveAgentBugAttachment(id, strings.Repeat("0", 64), sample.mime, size, bytes.NewReader(sample.data)); !errors.Is(err, ErrAgentArtifactNotFound) {
				t.Fatalf("wrong signature accepted: %v", err)
			}
			start = start.Add(6 * time.Minute)
			if err = logic.ReceiveAgentBugAttachment(id, signature, sample.mime, size, bytes.NewReader(sample.data)); !errors.Is(err, ErrAgentArtifactNotFound) {
				t.Fatalf("expired signature accepted: %v", err)
			}
			start = start.Add(-6 * time.Minute)
			if err = logic.ReceiveAgentBugAttachment(id, signature, sample.mime, size-1, bytes.NewReader(sample.data)); !errors.Is(err, ErrAgentUploadIntegrityFailed) {
				t.Fatalf("wrong byte length accepted: %v", err)
			}
			if err = logic.ReceiveAgentBugAttachment(id, signature, sample.mime, size, bytes.NewReader(make([]byte, size))); !errors.Is(err, ErrAgentUploadIntegrityFailed) {
				t.Fatalf("non-image bytes accepted: %v", err)
			}
			changed := append([]byte(nil), sample.data...)
			changed[len(changed)-1] ^= 1
			if err = logic.ReceiveAgentBugAttachment(id, signature, sample.mime, size, bytes.NewReader(changed)); !errors.Is(err, ErrAgentUploadIntegrityFailed) {
				t.Fatalf("file changed after prepare: %v", err)
			}
			must(t, logic.ReceiveAgentBugAttachment(id, signature, sample.mime, size, bytes.NewReader(sample.data)))
			must(t, logic.ReceiveAgentBugAttachment(id, signature, sample.mime, size, bytes.NewReader(sample.data)))
			count, err := service.AttachmentsModel.CountByEntity(ctx, "bug", bugID)
			must(t, err)
			if count != int64(len(attachmentIDs)) {
				t.Fatal("PUT made the screenshot visible before complete")
			}
			foreign := NewAgentMCPLogic(context.WithValue(ctx, ctxkey.UserIDKey, uuid.NewString()), service)
			if _, err = complete(foreign, id); !errors.Is(err, ErrAgentArtifactNotFound) {
				t.Fatalf("foreign actor could complete the upload: %v", err)
			}
			first, err := complete(logic, id)
			must(t, err)
			replay, err := complete(logic, id)
			must(t, err)
			result := first.Result.(map[string]any)
			attachmentID := result["attachment_id"].(string)
			if result["destination"] != "bug_attachment" || result["file_name"] != sample.name ||
				attachmentID == "" || replay.Result.(map[string]any)["attachment_id"] != attachmentID {
				t.Fatal("an upload must resolve to one stable Bug attachment")
			}
			attachmentIDs[attachmentID] = true
			row, err := service.StorageObjectsModel.FindOne(ctx, id)
			must(t, err)
			binary, err := store.Get(ctx, row.ObjectKey)
			must(t, err)
			if row.Status != "ACTIVE" || !bytes.Equal(binary, sample.data) {
				t.Fatal("the registered attachment must contain the original bytes")
			}
		})
	}
	var documentCount int64
	must(t, service.DefaultDB.Table("bug_documents").Where("bug_id = ?", bugID).Count(&documentCount).Error)
	if documentCount != 0 {
		t.Fatal("screenshots leaked into Bug Documents")
	}
	doc := []byte("# Repro steps")
	prepared, err := logic.PrepareArtifactTargetUpload(target, types.AgentArtifactUploadPrepareRequest{
		FileName: "steps.md", SizeBytes: int64(len(doc)), ContentType: "text/markdown",
	})
	must(t, err)
	if prepared.Destination != "bug_document" || prepared.UploadRequest.URL != "https://storage.example.test/put" {
		t.Fatal("Markdown should retain the document route")
	}
	draft, err := service.StorageObjectsModel.FindOne(ctx, prepared.UploadID)
	must(t, err)
	_, err = store.Put(ctx, storage.PutObjectInput{Key: draft.ObjectKey, ContentType: "text/markdown", Body: doc})
	must(t, err)
	written, err := complete(logic, prepared.UploadID)
	must(t, err)
	if written.Result.(map[string]any)["document_kind"] != "bug_document" {
		t.Fatal("Markdown must still complete as a Bug document")
	}
	must(t, service.DefaultDB.Table("bug_documents").Where("bug_id = ?", bugID).Count(&documentCount).Error)
	web, err := NewBugLogic(ctx, service).Get(bugID)
	must(t, err)
	read, err := logic.GetBugDetail(bugID)
	must(t, err)
	if documentCount != 1 || len(web.Attachments) != 2 || len(read.Attachments) != 2 {
		t.Fatalf("expected two description attachments and one document, got web=%d MCP=%d docs=%d", len(web.Attachments), len(read.Attachments), documentCount)
	}
	for _, attachment := range web.Attachments {
		if !attachmentIDs[attachment.Id] || agentBugScreenshotContentType(attachment.FileName) == "" || !strings.HasPrefix(attachment.FileUrl, "https://images.example.test/") {
			t.Fatalf("unexpected web attachment: %+v", attachment)
		}
	}
}

type screenshotStorageObjects struct{ artifactUploadStorageObjects }

func (m *screenshotStorageObjects) FindOne(_ context.Context, id string) (*model.StorageObject, error) {
	for _, object := range m.inserted {
		if object.Id == id {
			return object, nil
		}
	}
	return nil, model.ErrNotFound
}

type screenshotAttachments struct {
	model.AttachmentsModel
	rows []*model.Attachments
}

func (m *screenshotAttachments) Insert(_ context.Context, row *model.Attachments) (sql.Result, error) {
	m.rows = append(m.rows, row)
	return nil, nil
}

func (m *screenshotAttachments) FindByEntity(_ context.Context, entityType, entityID string, _, _ int) ([]*model.Attachments, int64, error) {
	var matching []*model.Attachments
	for _, row := range m.rows {
		if row.EntityType == entityType && row.EntityId == entityID {
			matching = append(matching, row)
		}
	}
	return matching, int64(len(matching)), nil
}

func (m *screenshotAttachments) CountByEntity(ctx context.Context, entityType, entityID string) (int64, error) {
	_, count, err := m.FindByEntity(ctx, entityType, entityID, 0, 100)
	return count, err
}
