package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Only the ordinary requirement repository is a boundary fake. The shared
// business-read policy and all snapshot authorization SQL execute unchanged.
type snapshotReadableRequirement struct {
	model.RequirementsModel
	id, business string
}

func (m snapshotReadableRequirement) FindOne(context.Context, string) (*model.Requirements, error) {
	return &model.Requirements{Id: m.id, LeadBusinessId: sql.NullString{String: m.business, Valid: true}}, nil
}

type snapshotHTTPStorage struct {
	storage.Client
	body  []byte
	calls int
}

func (s *snapshotHTTPStorage) Get(context.Context, string) ([]byte, error) {
	s.calls++
	return s.body, nil
}
func TestAcceptanceSnapshotHTTPAuthorizationPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture marker missing")
	}
	tx := db.Begin()
	defer tx.Rollback()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	var snapshot productacceptance.Snapshot
	if err := tx.Where("jsonb_array_length(attachments)>0").Take(&snapshot).Error; err != nil {
		t.Fatal(err)
	}
	var assets []productacceptance.SnapshotAttachment
	if err := json.Unmarshal(snapshot.Attachments, &assets); err != nil || len(assets) != 1 {
		t.Fatal("asset fixture missing")
	}
	reviewer, mission, selection := uuid.NewString(), uuid.NewString(), uuid.NewString()
	facts, _ := json.Marshal(productacceptance.FrozenFacts{RequirementID: snapshot.RequirementID, RequirementNo: "REQ-SNAPSHOT", Title: "frozen source", SpaceID: uuid.NewString()})
	ids, _ := json.Marshal([]string{snapshot.ID})
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO missions(id,task_type,status,title) VALUES (?,'acceptance','pending','snapshot review')`, []any{mission}},
		{`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, []any{snapshot.RequirementID}},
		{`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,mission_id) VALUES (?,?,1,'owner','manual',?::jsonb,'{}',?)`, []any{selection, snapshot.RequirementID, string(facts), mission}},
		{`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned',?::jsonb)`, []any{mission, selection, snapshot.RequirementID, reviewer, snapshot.SubmittedBy, string(ids)}},
	} {
		if err := tx.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	fake := &snapshotHTTPStorage{body: []byte("original")}
	service := &svc.ServiceContext{Config: config.Config{ObjectStorage: config.ObjectStorageConf{Bucket: "proof-bucket"}}, DefaultDB: tx, StorageClient: fake}
	request := func(handler http.HandlerFunc, user string, permissionOverride ...map[string]interface{}) *httptest.ResponseRecorder {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, user)
		permissions := map[string]interface{}{"authorized_space_ids": []string{}, "authorized_business_ids": []string{}}
		if len(permissionOverride) > 0 {
			permissions = permissionOverride[0]
		}
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permissions)
		r := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/api/snapshot", nil).WithContext(ctx), map[string]string{"id": snapshot.RequirementID, "snapshotId": snapshot.ID, "attachmentId": assets[0].ID})
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	document := request(GetAcceptanceSnapshotHandler(service), reviewer)
	if document.Code != 200 || !strings.Contains(document.Body.String(), "/attachments/") || strings.Contains(document.Body.String(), "media.test") || strings.Contains(document.Body.String(), "objectKey") || strings.Contains(document.Body.String(), "proof-bucket") {
		t.Fatalf("unsafe frozen document %d %s", document.Code, document.Body.String())
	}
	limited := request(GetAcceptanceReviewContextHandler(service), reviewer)
	if limited.Code != 200 || !strings.Contains(limited.Body.String(), `"readOnly":true`) || !strings.Contains(limited.Body.String(), "frozen source") {
		t.Fatalf("limited context %d %s", limited.Code, limited.Body.String())
	}
	content := request(GetAcceptanceSnapshotAttachmentHandler(service), reviewer)
	if content.Code != 200 || content.Body.String() != "original" || content.Header().Get("Cache-Control") != "private, no-store" || content.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("content %d %s", content.Code, content.Body.String())
	}
	calls := fake.calls
	outsider := request(GetAcceptanceSnapshotAttachmentHandler(service), uuid.NewString())
	if outsider.Code != 403 || fake.calls != calls {
		t.Fatal("ordinary requirement permission read private bytes")
	}
	ordinary, business := uuid.NewString(), uuid.NewString()
	service.RequirementsModel = snapshotReadableRequirement{id: snapshot.RequirementID, business: business}
	ordinaryPermissions := map[string]interface{}{"authorized_business_ids": []string{business}, "authorized_space_ids": []string{}, "is_system_admin": false}
	ordinaryCtx := context.WithValue(context.WithValue(context.Background(), ctxkey.UserIDKey, ordinary), ctxkey.PermissionDataKey, ordinaryPermissions)
	if allowed, err := logic.HasRequirementBusinessAccess(ordinaryCtx, service, snapshot.RequirementID); err != nil || !allowed {
		t.Fatal("ordinary reader has no actual business-read policy grant", allowed, err)
	}
	for _, endpoint := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"context", GetAcceptanceReviewContextHandler(service)},
		{"list", ListAcceptanceSnapshotsHandler(service)},
		{"document", GetAcceptanceSnapshotHandler(service)},
		{"attachment", GetAcceptanceSnapshotAttachmentHandler(service)},
	} {
		t.Run("ordinary requirement reader denied "+endpoint.name, func(t *testing.T) {
			before := fake.calls
			denied := request(endpoint.handler, ordinary, ordinaryPermissions)
			if denied.Code != http.StatusForbidden || fake.calls != before || strings.Contains(denied.Body.String(), "frozen source") || strings.Contains(denied.Body.String(), "proof-bucket") {
				t.Fatal("ordinary grant bypassed frozen report scope", denied.Code, denied.Body.String(), fake.calls, before)
			}
		})
		t.Run("admin authorized "+endpoint.name, func(t *testing.T) {
			granted := request(endpoint.handler, ordinary, map[string]interface{}{"is_system_admin": true})
			if granted.Code != http.StatusOK || granted.Header().Get("Cache-Control") != "private, no-store" || granted.Header().Get("Vary") != "Cookie, Authorization" {
				t.Fatal("admin frozen report read", granted.Code, granted.Body.String())
			}
		})
	}
	fake.body = []byte("replaced")
	if changed := request(GetAcceptanceSnapshotAttachmentHandler(service), reviewer); changed.Code != 422 {
		t.Fatalf("changed object exposed %d", changed.Code)
	}
	replacement := uuid.NewString()
	if err := tx.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, replacement, mission).Error; err != nil {
		t.Fatal(err)
	}
	if previous := request(GetAcceptanceSnapshotHandler(service), reviewer); previous.Code != 403 {
		t.Fatalf("former reviewer retained access %d", previous.Code)
	}
	service.Config.ProductAcceptanceReview.PMOUserID = reviewer
	if manager := request(GetAcceptanceSnapshotHandler(service), reviewer); manager.Code != 200 {
		t.Fatalf("designated PMO cannot read %d %s", manager.Code, manager.Body.String())
	}
	fake.body = []byte("original")
	if manager := request(GetAcceptanceSnapshotAttachmentHandler(service), reviewer); manager.Code != http.StatusOK || manager.Body.String() != "original" {
		t.Fatal("designated PMO attachment read", manager.Code, manager.Body.String())
	}

}
