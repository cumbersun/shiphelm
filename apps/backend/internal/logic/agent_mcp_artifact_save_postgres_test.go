package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"sync"
	"testing"
	"time"
)

type v2DocumentStorage struct {
	storage.Client
	mu     sync.Mutex
	bodies map[string][]byte
}

func (s *v2DocumentStorage) Put(_ context.Context, in storage.PutObjectInput) (storage.ObjectInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bodies[in.Key] = append([]byte{}, in.Body...)
	return storage.ObjectInfo{Provider: "s3", Bucket: "test", Key: in.Key, ContentType: in.ContentType, SizeBytes: int64(len(in.Body))}, nil
}
func (s *v2DocumentStorage) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bodies[key]
	if !ok {
		return nil, storage.ErrObjectNotFound
	}
	return append([]byte{}, b...), nil
}
func (s *v2DocumentStorage) SignDownloadURL(context.Context, string, int, string, string) (string, error) {
	return "https://storage.example.test/download", nil
}
func (s *v2DocumentStorage) SignURL(context.Context, string, int) (string, error) {
	return "https://storage.example.test/download", nil
}
func (s *v2DocumentStorage) PresignPut(_ context.Context, in storage.PresignPutInput) (storage.PreparedUpload, error) {
	return storage.PreparedUpload{Method: "PUT", URL: "https://storage.example.test/put", Provider: "s3", Bucket: "test", Key: in.Key, Headers: map[string]string{}, ExpiresAt: time.Now().Add(time.Minute)}, nil
}
func (s *v2DocumentStorage) StatObject(ctx context.Context, key string) (storage.ObjectStat, error) {
	b, e := s.Get(ctx, key)
	return storage.ObjectStat{SizeBytes: int64(len(b)), ContentType: "text/markdown"}, e
}
func TestV2ArtifactSavePostgresAtomicVersionAndAudit(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated req6943_test PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(8)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var name string
	must(db.Raw("SELECT current_database()").Scan(&name).Error)
	if name != "req6943_test" {
		t.Fatal("dedicated database required")
	}
	must(db.AutoMigrate(&model.Mission{}, &model.MissionBusiness{}, &model.MissionMember{}, &model.ArtifactOwnerBinding{}, &model.TaskOwnerBinding{}))
	must(db.Exec(`CREATE TABLE IF NOT EXISTS storage_objects(id uuid PRIMARY KEY,provider text,bucket text DEFAULT '',object_key text,region text,content_type text,size_bytes bigint,checksum text,status text,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),created_by text,updated_by text,deleted_at timestamptz,extra jsonb DEFAULT '{}');
 ALTER TABLE storage_objects ALTER COLUMN id TYPE uuid USING id::uuid;
 CREATE UNIQUE INDEX IF NOT EXISTS req6943_storage_bucket_key ON storage_objects(bucket,object_key);
 CREATE TABLE IF NOT EXISTS task_artifacts(id text PRIMARY KEY);
 ALTER TABLE task_artifacts ADD COLUMN IF NOT EXISTS requirement_id uuid, ADD COLUMN IF NOT EXISTS task_id text, ADD COLUMN IF NOT EXISTS requirement_node_id uuid, ADD COLUMN IF NOT EXISTS storage_object_id uuid, ADD COLUMN IF NOT EXISTS format text, ADD COLUMN IF NOT EXISTS mime_type text, ADD COLUMN IF NOT EXISTS file_name text, ADD COLUMN IF NOT EXISTS title text, ADD COLUMN IF NOT EXISTS size_bytes bigint, ADD COLUMN IF NOT EXISTS checksum_sha256 text, ADD COLUMN IF NOT EXISTS status text, ADD COLUMN IF NOT EXISTS created_at timestamptz DEFAULT now(), ADD COLUMN IF NOT EXISTS updated_at timestamptz DEFAULT now(), ADD COLUMN IF NOT EXISTS created_by text, ADD COLUMN IF NOT EXISTS updated_by text, ADD COLUMN IF NOT EXISTS deleted_at timestamptz, ADD COLUMN IF NOT EXISTS extra jsonb DEFAULT '{}', ADD COLUMN IF NOT EXISTS work_item_id uuid, ADD COLUMN IF NOT EXISTS artifact_type text, ADD COLUMN IF NOT EXISTS artifact_kind text, ADD COLUMN IF NOT EXISTS source_url text;
 CREATE TABLE IF NOT EXISTS users(id text PRIMARY KEY,user_key text DEFAULT '',username text DEFAULT '',avatar_url text,department text,status text DEFAULT 'ACTIVE',last_login_at timestamptz,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),created_by text,updated_by text,deleted_at timestamptz,extra jsonb DEFAULT '{}');
 CREATE TABLE IF NOT EXISTS audit_logs(id uuid DEFAULT gen_random_uuid() PRIMARY KEY,resource_type text,resource_id text,action_type text,actor_id text,actor_name text,actor_ip text,prev_state jsonb,context jsonb,created_at timestamptz DEFAULT now());`).Error)
	actor, owner, space := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Create(&model.Mission{ID: owner, SpaceID: space, MissionNo: "MIS-9912345", Title: "document test", Priority: "P2", Status: "pending", Extra: "{}", CreatedBy: sql.NullString{String: actor, Valid: true}, UpdatedAt: time.Now()}).Error)
	defer db.Exec("DELETE FROM missions WHERE id=?", owner)
	store := &v2DocumentStorage{bodies: map[string][]byte{}}
	service := &svc.ServiceContext{DefaultDB: db, StorageClient: store}
	conn := sqladapter.ModelConn(sqlx.NewSqlConnFromDB(sqlDB))
	service.ModelStores = svc.NewModelStores(conn, db)
	service.TaskArtifactRepo = repo.NewModelTaskArtifactRepository(conn, service.StorageObjectsModel, service.TaskArtifactsModel)
	enabled := repo.WebhookPublishEnabled()
	repo.SetWebhookPublishEnabled(false)
	defer repo.SetWebhookPublishEnabled(enabled)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	l := NewAgentMCPLogic(ctx, service)
	target := types.AgentArtifactTarget{Type: "mission", ID: owner}
	req := func(args map[string]any, key string) *types.AgentWriteRequest {
		args["target"] = target
		b, _ := json.Marshal(args)
		return &types.AgentWriteRequest{Arguments: b, MCPContext: types.AgentMCPContext{ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), MCPTool: "codrive.artifact.save", SourceApp: "agent-mcp", RequestID: uuid.NewString(), IdempotencyKey: key}}
	}
	createArgs := map[string]any{"title": "one", "artifact_info": "old body", "format": "markdown", "artifact_type": "WORK_ITEM_INPUT"}
	first, err := l.WriteArtifactSave(target, "", "create_text", req(createArgs, "create-"+owner))
	must(err)
	result := first.Result.(map[string]any)
	id := result["artifact_id"].(string)
	defer db.Exec("DELETE FROM task_artifacts WHERE id=?", id)
	record, err := service.TaskArtifactRepo.Find(ctx, id)
	must(err)
	oldObject, oldKey := record.StorageObjectID, record.ObjectKey
	replay, err := l.WriteArtifactSave(target, "", "create_text", req(createArgs, "create-"+owner))
	must(err)
	if replay.Result.(map[string]any)["artifact_id"] != id {
		t.Fatal("duplicate document on retry")
	}
	update := func(version, body string) (*types.AgentActionResponse, error) {
		return l.WriteArtifactSave(target, id, "update", req(map[string]any{"artifact_id": id, "expected_version": version, "patch": map[string]any{"artifact_info": body}}, ""))
	}
	_, err = update("stale", "new body")
	if !errors.Is(err, ErrObjectVersionConflict) {
		t.Fatalf("stale version accepted: %v", err)
	}
	must(db.Exec(`ALTER TABLE audit_logs ADD CONSTRAINT req6943_deny_document_update CHECK(action_type <> 'AGENT_MISSION_ARTIFACT_UPDATE') NOT VALID`).Error)
	defer db.Exec("ALTER TABLE audit_logs DROP CONSTRAINT IF EXISTS req6943_deny_document_update")
	_, err = update(agentArtifactVersion(record), "must roll back")
	if err == nil {
		t.Fatal("audit failure did not fail write")
	}
	after, err := service.TaskArtifactRepo.Find(ctx, id)
	must(err)
	if after.StorageObjectID != oldObject {
		t.Fatal("reference changed despite audit rollback")
	}
	b, err := store.Get(ctx, oldKey)
	must(err)
	if string(b) != "old body" {
		t.Fatal("old bytes overwritten")
	}
	must(db.Exec("ALTER TABLE audit_logs DROP CONSTRAINT req6943_deny_document_update").Error)
	updated, err := update(agentArtifactVersion(record), "new body")
	must(err)
	after, err = service.TaskArtifactRepo.Find(ctx, id)
	must(err)
	if after.StorageObjectID == oldObject || updated.Result.(map[string]any)["version"] != agentArtifactVersion(after) {
		t.Fatal("new version receipt inconsistent")
	}
	b, err = store.Get(ctx, after.ObjectKey)
	must(err)
	if string(b) != "new body" {
		t.Fatal("new body not stored")
	}
	_, err = update(agentArtifactVersion(record), "stale repeat")
	if !errors.Is(err, ErrObjectVersionConflict) {
		t.Fatalf("same-second stale version accepted: %v", err)
	}

	must(db.Exec("UPDATE task_artifacts SET deleted_at=now() WHERE id=?", id).Error)
	_, err = update(agentArtifactVersion(after), "deleted")
	if !errors.Is(err, ErrAgentArtifactNotFound) {
		t.Fatalf("deleted artifact denial must be OBJECT_NOT_FOUND: %v", err)
	}
	must(db.Exec("UPDATE task_artifacts SET deleted_at=NULL WHERE id=?", id).Error)
	// MIS prepare/complete exercises real registration and owner authorization.
	prepared, e := l.PrepareArtifactTargetUpload(target, types.AgentArtifactUploadPrepareRequest{FileName: "upload.md", ContentType: "text/markdown", SizeBytes: 6})
	must(e)
	draft, e := service.StorageObjectsModel.FindOne(ctx, prepared.UploadID)
	must(e)
	_, e = store.Put(ctx, storage.PutObjectInput{Key: draft.ObjectKey, Body: []byte("upload"), ContentType: "text/markdown"})
	must(e)
	completeReq := req(map[string]any{"upload_id": prepared.UploadID}, "upload-"+owner)
	completeReq.MCPContext.MCPTool = "codrive.artifact.upload.complete"
	complete, e := l.CompleteArtifactUpload(prepared.UploadID, completeReq, target)
	must(e)
	uploaded := complete.Result.(types.AgentArtifactUploadCompleteResponse)
	if uploaded.Target == nil || uploaded.Target.ID != owner || uploaded.ArtifactID == "" {
		t.Fatal("typed mission receipt missing")
	}
	// Native persistence is distinct from ART and shares the transaction boundary.
	// This deliberately tests the persistence adapter; route-level Bug/project scope needs the native fixtures too.
	must(db.AutoMigrate(&bugDocumentRecord{}))
	var bugsExisted bool
	must(db.Raw("SELECT to_regclass('public.bugs') IS NOT NULL").Scan(&bugsExisted).Error)
	if !bugsExisted {
		must(db.Exec("CREATE TABLE bugs(id uuid PRIMARY KEY,requirement_id uuid,deleted_at timestamptz)").Error)
		defer db.Exec("DROP TABLE bugs")
	}

	for _, kind := range []string{"bug", "project"} {
		b := agentArtifactUploadBinding{Version: 2, TargetType: kind, TargetID: uuid.NewString(), SpaceID: space}
		prep, e := l.prepareAgentArtifactBinding(b, types.AgentArtifactUploadPrepareRequest{FileName: "native.md", ContentType: "text/markdown", SizeBytes: 6})
		must(e)
		object, e := service.StorageObjectsModel.FindOne(ctx, prep.UploadID)
		must(e)
		binding, ok := parseAgentArtifactUploadBinding(object.Extra)
		if !ok {
			t.Fatal("binding missing")
		}
		_, e = store.Put(ctx, storage.PutObjectInput{Key: object.ObjectKey, Body: []byte("native"), ContentType: "text/markdown"})
		must(e)
		action := fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString())
		meta := AgentAuditMeta{ActionID: action, Tool: "codrive.artifact.upload.complete", ActionType: artifactUploadAuditType(kind), ResourceType: kind, ResourceID: b.TargetID, SourceApp: "agent-mcp"}
		native, e := l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
			return tx.completeNativeArtifactUpload(object, binding, actor, action)
		})
		must(e)
		receipt := native.Result.(map[string]any)
		if receipt["artifact_id"] != nil || receipt["document_kind"] != map[string]string{"bug": "bug_document", "project": "project_material"}[kind] {
			t.Fatal("native document mislabeled ART", receipt)
		}
		var count int64
		must(db.Table("task_artifacts").Where("storage_object_id=?", prep.UploadID).Count(&count).Error)
		if count != 0 {
			t.Fatal("native document was written as ART")
		}
		active, e := service.StorageObjectsModel.FindOne(ctx, prep.UploadID)
		must(e)
		if active.Status != "ACTIVE" {
			t.Fatal("native object not activated")
		}
	}
	must(db.Model(&model.Mission{}).Where("id=?", owner).Update("created_by", uuid.NewString()).Error)
	_, err = l.WriteArtifactSave(target, "", "create_text", req(createArgs, "create-"+owner))
	if err == nil {
		t.Fatal("permission loss bypassed via replay")
	}
	t.Log("verified: real model transaction, audit rollback, immutable old bytes, idempotency, same-second version and permission-loss rejection")
}
