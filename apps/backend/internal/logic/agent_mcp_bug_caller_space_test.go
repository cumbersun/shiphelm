package logic

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

type bugCallerSpaceRepo struct {
	repo.BusinessScopeRepo
	ids    []string
	err    error
	spaces [][]string
}

func (r *bugCallerSpaceRepo) GetBusinessIDsBySpaceIDs(_ context.Context, spaces []string) ([]string, error) {
	r.spaces = append(r.spaces, append([]string(nil), spaces...))
	return r.ids, r.err
}

func TestBugSearchCallerSpaceKeepsOriginalScopeAndPagination(t *testing.T) {
	const space = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name, caller, wantSpace string
		businesses              []string
		allBugs                 bool
	}{
		{name: "page space", caller: space, wantSpace: space, businesses: []string{"business-page"}},
		{name: "space without business still matches owned bugs", caller: space, wantSpace: space},
		{name: "Lark without space keeps all authorized spaces"},
		{name: "untrusted space preserves existing read guard", caller: "other-space"},
		{name: "bug credential may narrow but does not gain normal scope", caller: space, wantSpace: space, allBugs: true},
	} {
		for _, mode := range []string{"page", "summary", "legacy-unpaged"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				l, _, closeDB := newAgentNodeSQLTestLogic(t)
				defer closeDB()
				l.ctx = context.WithValue(l.ctx, ctxkey.PermissionDataKey, map[string]interface{}{
					"authorized_space_ids": []string{space}, "authorized_business_ids": []string{"business-own"},
				})
				l.ctx = context.WithValue(l.ctx, ctxkey.CallerSpaceIDKey, tc.caller)
				if tc.allBugs {
					l.ctx = ctxkey.WithAgentBugReadAll(l.ctx)
				}
				store := &bugReadPageModel{}
				l.svcCtx.BugsModel = store
				spaces := &bugCallerSpaceRepo{ids: tc.businesses}
				l.svcCtx.BusinessScopeRepo = spaces
				req := &types.AgentBugSearchRequest{AssigneeID: "actor-1", OpenOnly: true, OrderBy: "created_at_asc"}
				if mode == "page" {
					req.Page, req.PageSize = 2, 3
				}
				req.SummaryOnly = mode == "summary"
				result, err := l.SearchBugs(req)
				if err != nil {
					t.Fatal(err)
				}
				wantScope := types.AgentBugSearchScope{Kind: "credential_visible"}
				if tc.wantSpace != "" {
					wantScope = types.AgentBugSearchScope{Kind: "current_space", SpaceID: tc.wantSpace}
				}
				if result.AppliedScope == nil || *result.AppliedScope != wantScope {
					t.Fatalf("reported scope = %+v, want %+v", result.AppliedScope, wantScope)
				}
				if len(store.filters) == 0 {
					t.Fatal("query never reached repository")
				}
				for _, f := range store.filters {
					if f.SpaceID != tc.wantSpace || f.SpaceFilterEnabled != (tc.wantSpace != "") {
						t.Fatalf("caller space lost: %+v", f)
					}
					if tc.wantSpace != "" && !reflect.DeepEqual(f.SpaceBusinessIDs, append([]string{}, tc.businesses...)) {
						t.Fatalf("legacy space-business fallback lost: %+v", f)
					}
					if tc.wantSpace == "" && (f.SpaceBusinessIDs != nil || len(spaces.spaces) != 0) {
						t.Fatal("no-space read was narrowed or resolved a fabricated default")
					}
					if !tc.allBugs && (!reflect.DeepEqual(f.BusinessIDs, []string{"business-own"}) || f.CurrentUserID != "actor-1") {
						t.Fatalf("ordinary permissions changed: %+v", f)
					}
					if tc.allBugs && (f.BusinessIDs != nil || f.CurrentUserID != "") {
						t.Fatalf("BUG credential semantics changed: %+v", f)
					}
					if f.UnassignedSpaceVisible != (tc.wantSpace != "" && !tc.allBugs) {
						t.Fatalf("native unassigned-space permissions changed: %+v", f)
					}
					if f.AssigneeId != "actor-1" || f.NotInStatus != "closed" || f.SortBy != "created_at" || f.SortOrder != "asc" {
						t.Fatalf("original filters changed: %+v", f)
					}
				}
				if tc.wantSpace != "" && !reflect.DeepEqual(spaces.spaces, [][]string{{space}}) {
					t.Fatalf("resolve space once per request: %+v", spaces.spaces)
				}
				if mode == "page" && (store.offset != 3 || store.limit != 3 || len(store.filters) != 2) {
					t.Fatalf("page and total must share filter: %+v", store)
				}
			})
		}
	}
}

func TestBugSearchCallerSpaceResolutionFailureDoesNotRunGlobalQuery(t *testing.T) {
	l, _, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	l.ctx = context.WithValue(l.ctx, ctxkey.CallerSpaceIDKey, "11111111-1111-4111-8111-111111111111")
	want := errors.New("space lookup unavailable")
	l.svcCtx.BusinessScopeRepo = &bugCallerSpaceRepo{err: want}
	store := &bugReadPageModel{}
	l.svcCtx.BugsModel = store
	_, err := l.SearchBugs(&types.AgentBugSearchRequest{Page: 1, PageSize: 3})
	if !errors.Is(err, want) || len(store.filters) != 0 {
		t.Fatalf("must not fall back to global query: err=%v filters=%+v", err, store.filters)
	}
}
