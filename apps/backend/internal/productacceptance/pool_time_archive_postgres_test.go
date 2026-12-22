package productacceptance

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPoolTimeArchiveWithoutReportColumnsPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) { t.Helper(); compactExec(t, tx, q, args...) }
	store := NewStore(tx)
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return at }
	req, pd := seedManagementCandidate(t, tx, store)
	var source struct {
		ID, WorkItemID  string
		LastSubmittedAt time.Time
	}
	if err := tx.Table("work_item_acceptance_reports").Where("requirement_id=?", req).Take(&source).Error; err != nil {
		t.Fatal(err)
	}
	exec(`DELETE FROM product_acceptance_snapshots WHERE requirement_id=?`, req)
	exec(`ALTER TABLE work_item_acceptance_reports DROP COLUMN IF EXISTS last_submitted_version,DROP COLUMN IF EXISTS last_submitted_bug_ids`)
	exec(`CREATE TABLE storage_objects(id uuid PRIMARY KEY,object_key text,bucket text,checksum text,content_type text,created_by uuid,size_bytes bigint,created_at timestamptz,updated_at timestamptz,extra jsonb,status text,deleted_at timestamptz)`)
	exec(`INSERT INTO storage_objects(id,object_key,bucket,checksum,content_type,created_by,size_bytes,created_at,updated_at,extra,status) VALUES (?,'uploads/pool-proof.png','proof',?,'image/png',?,8,?,?,'{}','ACTIVE')`, uuid.NewString(), "sha256:"+strings.Repeat("a", 64), pd, at.Add(-30*time.Minute), at.Add(-30*time.Minute))
	current := `{"resultHtml":"<p>pool-time-v3<img src=\"https://archive.test/uploads/pool-proof.png\"></p>"}`
	exec(`UPDATE work_item_acceptance_reports SET content=?::jsonb,version=3,updated_at=? WHERE id=?`, current, at.Add(-10*time.Minute), source.ID)
	bug := uuid.NewString()
	exec(`INSERT INTO work_item_acceptance_report_bugs(report_id,bug_id,sort_order) VALUES (?,?,1)`, source.ID, bug)
	sourceJSON := func() string {
		t.Helper()
		var body string
		if err := tx.Raw(`SELECT to_jsonb(r)::text FROM work_item_acceptance_reports r WHERE id=?`, source.ID).Scan(&body).Error; err != nil {
			t.Fatal(err)
		}
		return body
	}
	opts := SourceOptions{Schedule: "17:00", AssetSources: []AssetSource{{Kind: "storage", Bucket: "proof", PublicURLTemplate: "https://archive.test/{key}"}}}
	for _, guard := range []struct {
		name, query string
		args        []any
	}{
		{"foreign uploader", `UPDATE storage_objects SET created_by=?`, []any{uuid.NewString()}},
		{"future object mutation", `UPDATE storage_objects SET updated_at=?`, []any{at.Add(time.Hour)}},
		{"invalid checksum", `UPDATE storage_objects SET checksum='invalid'`, nil},
	} {
		t.Run(guard.name, func(t *testing.T) {
			exec(guard.query, guard.args...)
			facts, err := store.RefreshRequirement(context.Background(), req, at, opts)
			if err != nil || facts == nil || facts.State != "quarantined" {
				t.Fatal("unproven attachment accepted", facts, err)
			}
			var n int64
			if err := tx.Table("product_acceptance_snapshots").Where("requirement_id=?", req).Count(&n).Error; err != nil || n != 0 {
				t.Fatal("invalid attachment left an archive", n, err)
			}
			exec(`UPDATE storage_objects SET created_by=?,updated_at=?,checksum=?`, pd, at.Add(-30*time.Minute), "sha256:"+strings.Repeat("a", 64))
		})
	}
	before := sourceJSON()
	facts, err := store.RefreshRequirement(context.Background(), req, at, opts)
	if err != nil || facts == nil || facts.State != "eligible" || len(facts.SnapshotIDs) != 1 {
		t.Fatal("pool archive failed without new columns", facts, err)
	}
	if before != sourceJSON() {
		t.Fatal("archiving modified the source report")
	}
	var snapshot Snapshot
	if err := tx.Where("id=?", facts.SnapshotIDs[0]).Take(&snapshot).Error; err != nil {
		t.Fatal(err)
	}
	var body struct {
		Report struct {
			ResultHTML string `json:"resultHtml"`
		} `json:"report"`
		BugIDs []string `json:"bugIds"`
	}
	if err := json.Unmarshal(snapshot.Content, &body); err != nil || snapshot.ReportVersion != 3 || !strings.Contains(body.Report.ResultHTML, "pool-time-v3") || len(body.BugIDs) != 1 || body.BugIDs[0] != bug {
		t.Fatal("not the report and bugs seen at pool time", snapshot, body, err)
	}
	var assets []SnapshotAttachment
	if err := json.Unmarshal(snapshot.Attachments, &assets); err != nil || len(assets) != 1 || assets[0].ObjectKey != "uploads/pool-proof.png" {
		t.Fatal("post-submission attachment not archived", assets, err)
	}
	frozen, _ := json.Marshal(snapshot)
	exec(`UPDATE work_item_acceptance_reports SET content='{"resultHtml":"later-v4"}',version=4 WHERE id=?`, source.ID)
	exec(`DELETE FROM work_item_acceptance_report_bugs WHERE report_id=?`, source.ID)
	again, err := store.RefreshRequirement(context.Background(), req, at.Add(time.Minute), SourceOptions{Schedule: "17:00"})
	if err != nil || again == nil || len(again.SnapshotIDs) != 1 || again.SnapshotIDs[0] != snapshot.ID {
		t.Fatal("existing archive was not reused", again, err)
	}
	var retained Snapshot
	if err := tx.Where("id=?", snapshot.ID).Take(&retained).Error; err != nil {
		t.Fatal(err)
	}
	retainedJSON, _ := json.Marshal(retained)
	if string(retainedJSON) != string(frozen) {
		t.Fatal("later edits replaced the archive")
	}
}

func TestPoolTimeArchiveMigrationPostgres(t *testing.T) {
	tx := compactTestTransaction(t)
	compactExec(t, tx, compactSQL(t, "testdata/legacy_eight_tables.sql"))
	snapshot, req := uuid.NewString(), uuid.NewString()
	compactExec(t, tx, `ALTER TABLE work_item_acceptance_reports ADD COLUMN content jsonb,ADD COLUMN version bigint,ADD COLUMN last_submitted_content jsonb`)
	compactExec(t, tx, `INSERT INTO work_item_acceptance_reports(id,content,version,last_submitted_content,last_submitted_version,last_submitted_bug_ids) VALUES (?,'{"text":"current-v3"}',3,'{"text":"submitted-v2"}',2,'[]')`, req)
	var originalReport string
	if err := tx.Raw(`SELECT (to_jsonb(r)-'last_submitted_version'-'last_submitted_bug_ids')::text FROM work_item_acceptance_reports r WHERE id=?`, req).Scan(&originalReport).Error; err != nil {
		t.Fatal(err)
	}
	compactExec(t, tx, `INSERT INTO product_acceptance_snapshots(id,requirement_id,work_item_id,report_id,report_version,submitted_by,submitted_at,completed_at,content) VALUES (?,?,?,?,2,?,now(),now(),'{"report":{"text":"old-archive"},"bugIds":[]}')`, snapshot, req, uuid.NewString(), req, uuid.NewString())
	var before, after string
	if err := tx.Raw(`SELECT to_jsonb(s)::text FROM product_acceptance_snapshots s WHERE id=?`, snapshot).Scan(&before).Error; err != nil {
		t.Fatal(err)
	}
	migration := compactSQL(t, "../../sql/migrations/20261106_product_acceptance_pool_time_archive.sql")
	compactExec(t, tx, `CREATE VIEW report_provenance_dependency AS SELECT last_submitted_version FROM work_item_acceptance_reports; SAVEPOINT dependency_probe`)
	if err := tx.Exec(migration).Error; err == nil {
		t.Fatal("unexpected dependency was cascaded")
	}
	compactExec(t, tx, `ROLLBACK TO SAVEPOINT dependency_probe; DROP VIEW report_provenance_dependency`)
	compactExec(t, tx, migration)
	compactExec(t, tx, migration)
	var n int64
	if err := tx.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='work_item_acceptance_reports' AND column_name IN ('last_submitted_version','last_submitted_bug_ids')`).Scan(&n).Error; err != nil || n != 0 {
		t.Fatal("retired report columns remain", n, err)
	}
	var retainedReport string
	if err := tx.Raw(`SELECT to_jsonb(r)::text FROM work_item_acceptance_reports r WHERE id=?`, req).Scan(&retainedReport).Error; err != nil || originalReport != retainedReport {
		t.Fatal("original report fields changed", err)
	}
	if err := tx.Raw(`SELECT to_jsonb(s)::text FROM product_acceptance_snapshots s WHERE id=?`, snapshot).Scan(&after).Error; err != nil || before != after {
		t.Fatal("old archive changed", err)
	}
}
