package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type sitesRequirementStore struct {
	beforeLateLock   func()
	reads            int
	lockReadSequence []int
	model.RequirementsModel
	row         *model.Requirements
	updates     int
	siteUpdates int
	beforeSites func()
	lockReads   int
}

func (s *sitesRequirementStore) FindOne(context.Context, string) (*model.Requirements, error) {
	s.reads++
	copy := *s.row
	return &copy, nil
}
func (s *sitesRequirementStore) FindOneForUpdate(ctx context.Context, id string) (*model.Requirements, error) {
	s.lockReads++
	s.lockReadSequence = append(s.lockReadSequence, s.reads)
	if s.beforeLateLock != nil {
		s.beforeLateLock()
	}
	return s.FindOne(ctx, id)
}

func (s *sitesRequirementStore) Update(_ context.Context, row *model.Requirements) error {
	copy := *row
	copy.InfoReviewSites = s.row.InfoReviewSites
	s.row = &copy
	s.updates++
	return nil
}

func TestRequirementSitesPatchIndependentOfReviewNode(t *testing.T) {
	store := &sitesRequirementStore{row: &model.Requirements{Id: "req", Status: "ACTIVE", Extra: "{}", InfoReviewComplexity: sql.NullString{String: "L1", Valid: true}}}
	sc := &svc.ServiceContext{}
	sc.RequirementsModel = store
	l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
	var req types.LifecyclePatchRequirementRequest
	if err := json.Unmarshal([]byte(`{"infoReviewSites":["MAIN","AU"]}`), &req); err != nil {
		t.Fatal(err)
	}
	out, err := l.patchRequirementInTx("req", &req)
	if err != nil {
		t.Fatal(err)
	}
	body := sidebarJSON(t, out)
	if body["infoReviewComplexity"] != "L1" {
		t.Fatalf("site edit changed existing complexity: %#v", body)
	}
	sites, ok := body["infoReviewSites"].([]any)
	if !ok || len(sites) != 2 || sites[0] != "MAIN" {
		t.Fatalf("sites not returned: %#v", sites)
	}
	if store.lockReads != 1 {
		t.Fatalf("PATCH must read inside requirement lock; lock reads=%d", store.lockReads)
	}
	if store.updates != 0 || store.siteUpdates != 1 || store.row.Status != "ACTIVE" {
		t.Fatalf("edit must not complete requirement: %+v", store)
	}
}

func TestRequirementSitesPatchRejectsInvalidSites(t *testing.T) {
	for _, raw := range []string{
		`{"infoReviewSites":["NONE","AU"]}`,
		`{"infoReviewSites":["UNKNOWN"]}`,
	} {
		t.Run(raw, func(t *testing.T) {
			store := &sitesRequirementStore{row: &model.Requirements{Id: "req", Status: "ACTIVE", Extra: "{}"}}
			sc := &svc.ServiceContext{}
			sc.RequirementsModel = store
			l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
			var req types.LifecyclePatchRequirementRequest
			if err := json.Unmarshal([]byte(raw), &req); err != nil {
				t.Fatal(err)
			}
			if _, err := l.patchRequirementInTx("req", &req); err == nil {
				t.Fatal("invalid fields accepted")
			}
			if store.updates != 0 {
				t.Fatal("invalid edit must not be persisted")
			}
		})
	}
}

func TestRequirementSitesPatchKeepsHistoricalEmptyAndFrozenRules(t *testing.T) {
	for _, status := range []string{"ACTIVE", "DONE", "TERMINATED"} {
		t.Run(status, func(t *testing.T) {
			store := &sitesRequirementStore{row: &model.Requirements{Id: "req", Status: status, Extra: "{}"}}
			sc := &svc.ServiceContext{}
			sc.RequirementsModel = store
			l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
			var req types.LifecyclePatchRequirementRequest
			if err := json.Unmarshal([]byte(`{"infoReviewSites":[]}`), &req); err != nil {
				t.Fatal(err)
			}
			_, err := l.patchRequirementInTx("req", &req)
			if status == "ACTIVE" {
				if err != nil || store.updates != 0 || store.siteUpdates != 1 || len(store.row.InfoReviewSites) != 0 {
					t.Fatalf("historical empty patch error=%v", err)
				}
			} else if err == nil || store.updates != 0 {
				t.Fatalf("frozen requirement accepted patch: %v", err)
			}
		})
	}
}

func TestGeneralRequirementMemberPatchDoesNotPrelockRequirement(t *testing.T) {
	store := &sitesRequirementStore{row: &model.Requirements{Id: "req", Status: "ACTIVE", Extra: "{}"}}
	sc := &svc.ServiceContext{}
	sc.RequirementsModel = store
	l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
	members := []types.CreateLifecycleProjectMemberRoleGroup{}
	if _, err := l.patchRequirementInTx("req", &types.LifecyclePatchRequirementRequest{Members: &members}); err != nil {
		t.Fatal(err)
	}
	if store.lockReads != 0 {
		t.Fatalf("ordinary members PATCH locking must remain unchanged, lock reads=%d sequence=%v", store.lockReads, store.lockReadSequence)
	}
}

func (s *sitesRequirementStore) UpdateInfoReviewSites(_ context.Context, _ string, sites []string) error {
	if s.beforeSites != nil {
		s.beforeSites()
	}
	s.siteUpdates++
	s.row.InfoReviewSites = append([]string{}, sites...)
	return nil
}

func TestMixedSitesPatchRechecksFrozenStateAtLateLock(t *testing.T) {
	store := &sitesRequirementStore{row: &model.Requirements{Id: "req", Status: "ACTIVE", Extra: "{}"}}
	store.beforeLateLock = func() { store.row.Status = "DONE" }
	sc := &svc.ServiceContext{}
	sc.RequirementsModel = store
	l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
	title := "Edit"
	sites := []string{"AU"}
	_, err := l.patchRequirementInTx("req", &types.LifecyclePatchRequirementRequest{Title: &title, InfoReviewSites: &sites})
	if !errors.Is(err, ErrRequirementCompleted) || store.updates != 0 || store.siteUpdates != 0 || store.row.Status != "DONE" {
		t.Fatalf("mixed PATCH resurrected concurrently completed requirement, error=%v store=%+v", err, store)
	}
}
