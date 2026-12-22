package userprofile

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkuserdetail"
)

type recordingUserRolesModel struct {
	model.UserRolesModel
	userID string
	roleID string
	calls  int
}

func (m *recordingUserRolesModel) ReplaceActiveRoleByUserID(_ context.Context, userID, roleID string) error {
	m.userID, m.roleID = userID, roleID
	m.calls++
	return nil
}

func TestSyncUserRolesReplacesWithLastResolvedRole(t *testing.T) {
	roles := &recordingUserRolesModel{}
	provider := &Provider{st: &Stores{UserRolesModel: roles}}
	if err := provider.syncUserRolesFromDesiredList(context.Background(), "user-1", []string{"role-fe", "role-qc"}); err != nil {
		t.Fatal(err)
	}
	if roles.calls != 1 || roles.userID != "user-1" || roles.roleID != "role-qc" {
		t.Fatalf("role replacement = calls:%d user:%q role:%q, want one call replacing user-1 with role-qc", roles.calls, roles.userID, roles.roleID)
	}
}

func TestSyncUserRolesClearsWhenLarkHasNoResolvedRole(t *testing.T) {
	roles := &recordingUserRolesModel{}
	provider := &Provider{st: &Stores{UserRolesModel: roles}}
	if err := provider.syncUserRolesFromDesiredList(context.Background(), "user-1", nil); err != nil {
		t.Fatal(err)
	}
	if roles.calls != 1 || roles.roleID != "" {
		t.Fatalf("role clear = calls:%d role:%q, want one clear call", roles.calls, roles.roleID)
	}
}

func TestMergeLarkProfileExtra_preservesOtherKeys(t *testing.T) {
	raw := `{"foo":1,"lark_profile":{"sync_status":"pending"}}`
	out, err := mergeLarkProfileExtra(raw, LarkProfileExtra{SyncStatus: "ok", Message: "done"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"foo":1`) || !strings.Contains(out, `"sync_status":"ok"`) {
		t.Fatalf("unexpected merge: %s", out)
	}
}

func TestFlattenPrimaryDeptPath(t *testing.T) {
	data := &larkuserdetail.UserData{
		DeptPaths: [][]larkuserdetail.DeptNode{
			{
				{Name: "A", Level: 1},
				{Name: "B", Level: 2},
			},
		},
	}
	got := flattenPrimaryDeptPath(data)
	if got != "A / B" {
		t.Fatalf("got %q", got)
	}
}

func TestTruncateRunes(t *testing.T) {
	if truncateRunes("ab你好", 3) != "ab你" {
		t.Fatalf("truncate failed")
	}
}
