package productacceptance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"testing"
	"time"
)

func testSnapshotAssetFreeze(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	if err := db.Exec(`CREATE TABLE storage_objects(id uuid PRIMARY KEY,object_key text,bucket text,checksum text,content_type text,created_by uuid,size_bytes bigint,created_at timestamptz,updated_at timestamptz,extra jsonb,status text,deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	req, task, report, actor, obj := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	submitted := time.Date(2026, 11, 5, 8, 0, 0, 0, time.UTC)
	completed := submitted.Add(time.Minute)
	digest := sha256.Sum256([]byte("original"))
	checksum := hex.EncodeToString(digest[:])
	if err := db.Exec(`INSERT INTO storage_objects(id,object_key,bucket,checksum,content_type,created_by,size_bytes,created_at,updated_at,extra,status) VALUES (?,'uploads/proof.png','proof-bucket',?,'image/png',?,8,?,?,'{"fileName":"proof.png"}','ACTIVE')`, obj, "sha256:"+checksum, actor, submitted.Add(-time.Minute), submitted.Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	content := `{"resultHtml":"<p>proof<img src=\"https://media.test/uploads/proof.png?signature=old\"></p>"}`
	if err := db.Exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test',?::jsonb,1,1,?,?::jsonb,?,?)`, report, task, req, content, submitted, content, actor, submitted).Error; err != nil {
		t.Fatal(err)
	}
	sources := []AssetSource{{Kind: "storage", Bucket: "proof-bucket", PublicURLTemplate: "https://media.test/{key}"}}
	var id string
	if err := store.Transaction(ctx, func(tx *Store) error {
		var err error
		id, err = tx.captureReportSnapshot(ctx, req, task, completed, completed.Add(time.Minute), sources)
		return err
	}); err != nil || id == "" {
		t.Fatalf("freeze %s %v", id, err)
	}
	var row Snapshot
	if err := db.Where("id=?", id).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	var assets []SnapshotAttachment
	if err := json.Unmarshal(row.Attachments, &assets); err != nil || len(assets) != 1 || assets[0].Checksum != checksum || assets[0].ObjectKey != "uploads/proof.png" {
		t.Fatalf("frozen attachment %+v %v", assets, err)
	}
	// Another PD cannot freeze somebody else's object merely by pasting its URL.
	if _, err := store.freezeReportAssets(ctx, []byte(content), uuid.NewString(), completed, sources); err != ErrSnapshotEvidenceUnavailable {
		t.Fatalf("foreign uploader object accepted: %v", err)
	}
	original := string(row.Attachments)
	if err := db.Exec(`UPDATE storage_objects SET checksum='sha256:changed',updated_at=? WHERE id=?`, completed.Add(time.Hour), obj).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Transaction(ctx, func(tx *Store) error {
		same, err := tx.captureReportSnapshot(ctx, req, task, completed, completed.Add(time.Hour), sources)
		if err == nil && same != id {
			t.Fatal("replaced frozen attachment")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var again Snapshot
	if err := db.Where("id=?", id).Take(&again).Error; err != nil || string(again.Attachments) != original {
		t.Fatal("mutable storage metadata changed frozen manifest")
	}
}
