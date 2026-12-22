package logic

import (
	"testing"
	"time"

	"gorm.io/gorm"
)

// Exercise native UUID Bug-WI relations, including unrelated assignees, under
// the real non-admin visibility graph and a three-second database budget.
func testWorkloadBugLinkedVolume(t *testing.T, tx *gorm.DB, l *AgentMCPLogic, actor, other, space, business string, now time.Time) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tx.Exec(`CREATE INDEX IF NOT EXISTS req6943_bug_wi_native ON bug_work_items(work_item_id,bug_id);
 CREATE INDEX IF NOT EXISTS req6943_workload_assignee ON work_items(assignee_user_id) WHERE deleted_at IS NULL;`).Error)
	must(tx.Exec(`INSERT INTO bugs(id,bug_no,title,space_id,primary_business_id,created_by,assignee_user_id,created_at,updated_at)
 SELECT md5(?||'bug-scale-'||i)::uuid,'BUG-scale-'||i,'统计回归',?::uuid,?,?,?,?::timestamptz,?::timestamptz
 FROM generate_series(1,3000)i`, actor, space, business, actor, other, now, now).Error)
	must(tx.Exec(`INSERT INTO work_items(id,work_item_no,work_item_type,title,status,assignee_user_id,created_by,created_at,updated_at,planned_end_at,estimate_days)
 SELECT md5(?||'wi-scale-'||i)::uuid,'WI-scale-'||i,'bug','统计回归','pending',CASE WHEN i<=10 THEN ? ELSE ? END,?,?::timestamptz,?::timestamptz,?::timestamptz,0.5
 FROM generate_series(1,3000)i`, actor, actor, other, actor, now, now, now).Error)
	must(tx.Exec(`INSERT INTO bug_work_items(bug_id,work_item_id)
 SELECT md5(?||'bug-scale-'||i)::uuid,md5(?||'wi-scale-'||i)::uuid FROM generate_series(1,3000)i`, actor, actor).Error)
	// Multiple visible Bugs attached to one WI must not multiply its count.
	must(tx.Exec(`INSERT INTO bug_work_items(bug_id,work_item_id)
 VALUES(md5(?||'bug-scale-2')::uuid,md5(?||'wi-scale-1')::uuid)`, actor, actor).Error)
	// Preserve ORDER BY Bug ID / LIMIT 1 semantics: deleted parents are
	// ignored, but NULL metadata on the first live parent is not replaced by
	// a later parent's non-NULL value.
	must(tx.Exec(`INSERT INTO bugs(id,bug_no,title,space_id,created_by,deleted_at)
 VALUES('00000000-0000-0000-0000-000000000001','BUG-scale-deleted','删除归属',?::uuid,?,?::timestamptz),
 ('00000000-0000-0000-0000-000000000002','BUG-scale-null','空归属',?::uuid,?,NULL)`, other, actor, now, space, actor).Error)
	must(tx.Exec(`INSERT INTO bug_work_items(bug_id,work_item_id)
 VALUES('00000000-0000-0000-0000-000000000001',md5(?||'wi-scale-1')::uuid),
 ('00000000-0000-0000-0000-000000000002',md5(?||'wi-scale-1')::uuid)`, actor, actor).Error)
	var nullParentWI string
	must(tx.Raw("SELECT md5(?||'wi-scale-1')::uuid::text", actor).Scan(&nullParentWI).Error)
	must(tx.Exec("ANALYZE bugs; ANALYZE bug_work_items; ANALYZE work_items; SET LOCAL statement_timeout='3s'").Error)

	t.Log("native Bug-WI fixture ready; validating assignee-scoped summary")
	started := time.Now()
	filtered, err := l.QueryWorkload(&AgentWorkloadRequest{ResourceTypes: []string{"work_item"}, AssigneeUserID: actor, GroupBy: []string{"entity_type", "status"}})
	must(err)
	if got := missionCount(filtered["summary"].(map[string]any)["total"]); got != 3163 {
		t.Fatalf("assignee/visibility/duplicate Bug link count: got %d, want 3163", got)
	}
	t.Logf("3000 Bug-WI links / assignee-scoped WI summary / elapsed=%s", time.Since(started))

	started = time.Now()
	combined, err := l.QueryWorkload(&AgentWorkloadRequest{GroupBy: []string{"entity_type", "status"}})
	must(err)
	summary := combined["summary"].(map[string]any)
	if missionCount(summary["total"]) != 6166 || missionCount(summary["work_item_count"]) != 6153 || missionCount(summary["mission_count"]) != 13 {
		t.Fatalf("mixed totals changed with Bug links: %v", summary)
	}
	var groupTotal int64
	for _, group := range combined["groups"].([]map[string]any) {
		groupTotal += missionCount(group["total"])
	}
	if groupTotal != 6166 {
		t.Fatalf("mixed grouped total: got %d, want 6166", groupTotal)
	}
	t.Logf("3000 Bug-WI links / mixed summary / elapsed=%s", time.Since(started))

	request := AgentWorkloadRequest{ResourceTypes: []string{"work_item"}, AssigneeUserID: actor, Keyword: "统计回归", Mode: "detail", Limit: 3}
	seen := map[string]bool{}
	for pageNumber := 0; pageNumber < 5; pageNumber++ {
		page, err := l.QueryWorkload(&request)
		must(err)
		if missionCount(page["total"]) != 10 {
			t.Fatalf("Bug WI drill total: %v", page["total"])
		}
		for _, row := range page["items"].([]map[string]any) {
			id := row["id"].(string)
			if seen[id] || row["space_id"] != space {
				t.Fatalf("Bug WI identity/parent metadata changed: %v", row)
			}
			if id == nullParentWI {
				if row["lead_business_id"] != nil || row["iteration_id"] != nil {
					t.Fatalf("first live Bug NULL metadata was replaced: %v", row)
				}
			} else if row["lead_business_id"] != business {
				t.Fatalf("Bug WI business changed: %v", row)
			}
			seen[id] = true
		}
		if page["has_more"] != true {
			break
		}
		request.Cursor = page["next_cursor"].(string)
	}
	if len(seen) != 10 {
		t.Fatalf("Bug WI drill lost rows: got %d, want 10", len(seen))
	}
	missing, err := l.QueryWorkload(&AgentWorkloadRequest{ResourceTypes: []string{"work_item"}, AssigneeUserID: actor, Keyword: "统计回归", GroupFilters: map[string]*string{"lead_business": nil}, GroupBy: []string{"lead_business"}})
	must(err)
	if got := missionCount(missing["summary"].(map[string]any)["total"]); got != 1 {
		t.Fatalf("NULL parent group: got %d, want 1", got)
	}
}
