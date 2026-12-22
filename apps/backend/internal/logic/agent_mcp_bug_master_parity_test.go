package logic

import (
	"context"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// Run against both the branch and the master SearchBugs implementation. The
// storage fake captures the authorization filter actually used by the query.
func TestOrdinaryBugSearchMasterScopeParity(t *testing.T) {
	for _, tc := range []struct {
		name        string
		permissions map[string]interface{}
		businesses  []string
		actor       string
	}{
		{"member", map[string]interface{}{"authorized_business_ids": []string{"own"}, "authorized_space_ids": []string{"space-own"}}, []string{"own"}, "actor-1"},
		{"empty business scope", map[string]interface{}{"authorized_business_ids": []string{}}, []string{}, "actor-1"},
		{"nil business scope", map[string]interface{}{"authorized_business_ids": []string(nil)}, nil, "actor-1"},
		{"space scope only", map[string]interface{}{"authorized_space_ids": []string{"space-own"}}, nil, "actor-1"},
		{"system admin", map[string]interface{}{"is_system_admin": true}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, paged := range []bool{false, true} {
				l, _, cleanup := newAgentNodeSQLTestLogic(t)
				defer cleanup()
				l.ctx = context.WithValue(l.ctx, ctxkey.PermissionDataKey, tc.permissions)
				l.ctx = context.WithValue(l.ctx, ctxkey.AgentMCPAuthKey, ctxkey.AgentMCPAuth{AuthMode: "api_credential", Scopes: []string{"codrive:read", "codrive:write"}})
				m := &bugReadPageModel{}
				l.svcCtx.BugsModel = m
				req := &types.AgentBugSearchRequest{SummaryOnly: true, Keyword: "needle", OpenOnly: true}
				if paged {
					req.Page, req.PageSize = 1, 50
				}
				result, err := l.SearchBugs(req)
				if err != nil {
					t.Fatal(err)
				}
				if result.Total != 125 || len(m.filters) != 1 {
					t.Fatalf("unexpected query/result: %+v / %+v", m.filters, result)
				}
				want := model.BugsFilter{BusinessIDs: tc.businesses, CurrentUserID: tc.actor, Keyword: "needle", NotInStatus: types.BugStatusClosed, SortBy: "updated_at", SortOrder: "desc"}
				got := m.filters[0]
				// Stable ordering is new pagination behavior, not a visibility change.
				got.StableOrder = false
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("paged=%v filter=%+v want=%+v", paged, got, want)
				}
				if ctxkey.AgentBugReadAll(l.ctx) {
					t.Fatal("ordinary credential gained all-BUG capability")
				}
			}
		})
	}
}
