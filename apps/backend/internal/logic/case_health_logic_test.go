package logic

import (
	"testing"

	"github.com/google/uuid"
)

// 自检的 EDIT⊃VIEW 检查：持写类 CASE 键却没有 CASE_VIEW 的权限组要被点名，两者都持有的不算。
// 本地库需有平台权限表（permission_items / permission_group_items，列与共享库同形）。
func TestCaseHealthEditImpliesView(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	for _, key := range caseSeedKeys {
		if err := db.Exec(`insert into permission_items (item_key, name, operation_type) values (?, ?, 'operation')
			on conflict (item_key) do nothing`, key, key).Error; err != nil {
			t.Fatalf("seed %s: %v", key, err)
		}
	}
	withView, editOnly := uuid.NewString(), uuid.NewString()
	grant := func(group, key string) {
		t.Helper()
		if err := db.Exec(`insert into permission_group_items (group_id, permission_item_id)
			select ?, id from permission_items where item_key = ?`, group, key).Error; err != nil {
			t.Fatalf("grant %s: %v", key, err)
		}
	}
	grant(withView, "CASE_EDIT")
	grant(withView, "CASE_VIEW")
	grant(editOnly, "CASE_EDIT")
	t.Cleanup(func() {
		db.Exec(`delete from permission_group_items where group_id in (?, ?)`, withView, editOnly)
	})

	resp := CaseHealth(f.ctx, f.svcCtx)
	if resp.Error != "" {
		t.Fatalf("case health error: %s", resp.Error)
	}
	if len(resp.SeedKeysMissing) != 0 || resp.EditImpliesViewOK {
		t.Fatalf("resp = %+v, want all seed keys present and EDIT⊃VIEW violated", resp)
	}
	missing := map[string]bool{}
	for _, id := range resp.EditGroupsMissingView {
		missing[id] = true
	}
	if !missing[editOnly] || missing[withView] {
		t.Fatalf("groups missing view = %v, want %s only (not %s)", resp.EditGroupsMissingView, editOnly, withView)
	}
}
