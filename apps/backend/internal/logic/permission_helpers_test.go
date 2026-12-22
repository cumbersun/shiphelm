package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// ---------------------------------------------------------------------------
// Fake RequirementsModel
// ---------------------------------------------------------------------------

type fakeRequirementsModel struct {
	model.RequirementsModel // embed exported interface

	store map[string]*model.Requirements
	// findByNoCalls 记录按需求编号查询的次数，用于断言 UUID 入参不会退化成一次多余的编号查询。
	findByNoCalls int
}

type fakeBugsModel struct {
	model.BugsModel
	store map[string]*model.Bugs
}

type fakeWorkItemsModel struct {
	model.WorkItemsModel
	store map[string]*model.WorkItems
}

func (m *fakeWorkItemsModel) FindOne(_ context.Context, id string) (*model.WorkItems, error) {
	if item, ok := m.store[id]; ok {
		return item, nil
	}
	return nil, model.ErrNotFound
}

type fakeProjectsModel struct {
	model.ProjectsModel
	store map[string]*model.Projects
}

func (m *fakeProjectsModel) FindOne(_ context.Context, id string) (*model.Projects, error) {
	if project, ok := m.store[id]; ok {
		return project, nil
	}
	return nil, model.ErrNotFound
}

func newFakeBugsModel() *fakeBugsModel {
	return &fakeBugsModel{store: make(map[string]*model.Bugs)}
}

func TestHasTaskBusinessAccessAllowsDirectAssignee(t *testing.T) {
	items := &fakeWorkItemsModel{store: map[string]*model.WorkItems{
		"task-1": {Id: "task-1", RequirementId: "req-1", AssigneeUserId: sql.NullString{String: "user-1", Valid: true}},
	}}
	allowed, err := HasTaskBusinessAccess(ctxWithUser("user-1"), &svc.ServiceContext{ModelStores: svc.ModelStores{WorkItemsModel: items}}, "task-1")
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
}

func TestHasProjectBusinessAccessAllowsOwner(t *testing.T) {
	projects := &fakeProjectsModel{store: map[string]*model.Projects{
		"project-1": {Id: "project-1", OwnerUserId: sql.NullString{String: "user-1", Valid: true}},
	}}
	allowed, err := HasProjectBusinessAccess(ctxWithUser("user-1"), &svc.ServiceContext{ModelStores: svc.ModelStores{ProjectsModel: projects}}, "project-1")
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
}

func (m *fakeBugsModel) FindOne(_ context.Context, id string) (*model.Bugs, error) {
	if bug, ok := m.store[id]; ok {
		return bug, nil
	}
	return nil, model.ErrNotFound
}

func newFakeRequirementsModel() *fakeRequirementsModel {
	return &fakeRequirementsModel{store: make(map[string]*model.Requirements)}
}

func (m *fakeRequirementsModel) seed(r *model.Requirements) {
	m.store[r.Id] = r
}

func (m *fakeRequirementsModel) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	if r, ok := m.store[id]; ok {
		return r, nil
	}
	return nil, errors.New("not found")
}

// Stubs — not used by permission helpers but required to satisfy the interface.
func (m *fakeRequirementsModel) Insert(_ context.Context, _ *model.Requirements) (sql.Result, error) {
	panic("not implemented")
}
func (m *fakeRequirementsModel) FindOneByRequirementNo(_ context.Context, requirementNo string) (*model.Requirements, error) {
	m.findByNoCalls++
	for _, r := range m.store {
		if r.RequirementNo == requirementNo {
			return r, nil
		}
	}
	return nil, model.ErrNotFound
}
func (m *fakeRequirementsModel) Update(_ context.Context, _ *model.Requirements) error {
	panic("not implemented")
}
func (m *fakeRequirementsModel) Delete(_ context.Context, _ string) error {
	panic("not implemented")
}
func (m *fakeRequirementsModel) withSession(_ sqlx.Session) model.RequirementsModel {
	panic("not implemented")
}
func (m *fakeRequirementsModel) FindList(_ context.Context, _ model.RequirementsFilter, _, _ int) ([]*model.Requirements, error) {
	panic("not implemented")
}
func (m *fakeRequirementsModel) Count(_ context.Context, _ model.RequirementsFilter) (int64, error) {
	panic("not implemented")
}
func (m *fakeRequirementsModel) GetSpaceIDByRequirementID(_ context.Context, _ string) (string, error) {
	panic("not implemented")
}
func (m *fakeRequirementsModel) GetSpaceIDByCardID(_ context.Context, _ string) (string, error) {
	panic("not implemented")
}

// ---------------------------------------------------------------------------
// Fake RequirementNodesModel
// ---------------------------------------------------------------------------

type fakeRequirementNodesModel struct {
	model.RequirementNodesModel // embed exported interface

	store map[string]*model.RequirementNodes
}

func newFakeRequirementNodesModel() *fakeRequirementNodesModel {
	return &fakeRequirementNodesModel{store: make(map[string]*model.RequirementNodes)}
}

func (m *fakeRequirementNodesModel) seed(n *model.RequirementNodes) {
	m.store[n.Id] = n
}

func (m *fakeRequirementNodesModel) FindOne(_ context.Context, id string) (*model.RequirementNodes, error) {
	if n, ok := m.store[id]; ok {
		return n, nil
	}
	return nil, errors.New("not found")
}

// Stubs
func (m *fakeRequirementNodesModel) Insert(_ context.Context, _ *model.RequirementNodes) (sql.Result, error) {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) FindOneByRequirementPhaseIdNodeCode(_ context.Context, _, _ string) (*model.RequirementNodes, error) {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) FindOneByRequirementPhaseIdSortOrder(_ context.Context, _ string, _ int64) (*model.RequirementNodes, error) {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) Update(_ context.Context, _ *model.RequirementNodes) error {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) Delete(_ context.Context, _ string) error {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) withSession(_ sqlx.Session) model.RequirementNodesModel {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) FindByPhase(_ context.Context, _ string) ([]*model.RequirementNodes, error) {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) FindByPhases(_ context.Context, _ []string) ([]*model.RequirementNodes, error) {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) UpdateRuntimeFields(_ context.Context, _ *model.RequirementNodes) error {
	panic("not implemented")
}
func (m *fakeRequirementNodesModel) UpdateRollbackMark(_ context.Context, _ string, _ sql.NullString) error {
	panic("not implemented")
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func ctxWithUser(userID string) context.Context {
	return context.WithValue(context.Background(), ctxkey.UserIDKey, userID)
}

func ctxWithPermission(data map[string]interface{}) context.Context {
	return context.WithValue(context.Background(), ctxkey.PermissionDataKey, data)
}

func ctxWithUserAndPermission(userID string, perm map[string]interface{}) context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, userID)
	return context.WithValue(ctx, ctxkey.PermissionDataKey, perm)
}

// ===========================================================================
// Tests: IsAdminFromCtx
// ===========================================================================

func TestIsAdminFromCtx(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{
			name: "system admin",
			ctx:  ctxWithPermission(map[string]interface{}{"is_system_admin": true}),
			want: true,
		},
		{
			// IsAdminFromCtx only recognizes system admins (see IsSpaceAdminFromCtx
			// for space-admin checks); commit 2ed1d9c narrowed this intentionally.
			name: "space admin alone is not admin",
			ctx:  ctxWithPermission(map[string]interface{}{"is_space_admin": true}),
			want: false,
		},
		{
			name: "both admin",
			ctx:  ctxWithPermission(map[string]interface{}{"is_system_admin": true, "is_space_admin": true}),
			want: true,
		},
		{
			name: "regular user",
			ctx:  ctxWithPermission(map[string]interface{}{"is_system_admin": false, "is_space_admin": false}),
			want: false,
		},
		{
			name: "no permission data in context",
			ctx:  context.Background(),
			want: false,
		},
		{
			name: "empty permission data",
			ctx:  ctxWithPermission(map[string]interface{}{}),
			want: false,
		},
		{
			name: "nil permission data",
			ctx:  context.WithValue(context.Background(), ctxkey.PermissionDataKey, nil),
			want: false,
		},
		{
			name: "wrong type for admin flag (string instead of bool)",
			ctx:  ctxWithPermission(map[string]interface{}{"is_system_admin": "true"}),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := IsAdminFromCtx(tt.ctx)
			if got != tt.want {
				t.Fatalf("IsAdminFromCtx() = %v, want %v", got, tt.want)
			}
		})
	}
}

// ===========================================================================
// Tests: GetUserIDFromCtx
// ===========================================================================

func TestGetUserIDFromCtx(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ctx     context.Context
		wantID  string
		wantErr bool
	}{
		{
			name:    "valid user ID",
			ctx:     ctxWithUser("user-123"),
			wantID:  "user-123",
			wantErr: false,
		},
		{
			name:    "empty user ID",
			ctx:     context.WithValue(context.Background(), ctxkey.UserIDKey, ""),
			wantID:  "",
			wantErr: true,
		},
		{
			name:    "no user ID in context",
			ctx:     context.Background(),
			wantID:  "",
			wantErr: true,
		},
		{
			name:    "wrong type (int instead of string)",
			ctx:     context.WithValue(context.Background(), ctxkey.UserIDKey, 42),
			wantID:  "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := GetUserIDFromCtx(tt.ctx)
			if (err != nil) != tt.wantErr {
				t.Fatalf("GetUserIDFromCtx() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.wantID {
				t.Fatalf("GetUserIDFromCtx() = %q, want %q", got, tt.wantID)
			}
		})
	}
}

// ===========================================================================
// Tests: IsRequirementRelatedParty
// ===========================================================================

func TestIsRequirementRelatedParty(t *testing.T) {
	t.Parallel()

	t.Run("nil svcCtx returns error", func(t *testing.T) {
		t.Parallel()
		_, err := IsRequirementRelatedParty(context.Background(), nil, "req-1", "user-1")
		if err == nil {
			t.Fatal("expected error for nil svcCtx")
		}
	})

	t.Run("nil RequirementsModel returns error", func(t *testing.T) {
		t.Parallel()
		svcCtx := &svc.ServiceContext{}
		_, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-1")
		if err == nil {
			t.Fatal("expected error for nil RequirementsModel")
		}
	})

	t.Run("requirement not found returns error", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		_, err := IsRequirementRelatedParty(context.Background(), svcCtx, "nonexistent", "user-1")
		if err == nil {
			t.Fatal("expected error for missing requirement")
		}
	})

	t.Run("creator is related party", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id:        "req-1",
			CreatedBy: sql.NullString{String: "user-creator", Valid: true},
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-creator")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got {
			t.Fatal("expected creator to be related party")
		}
	})

	t.Run("PM is related party", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id:        "req-1",
			CreatedBy: sql.NullString{String: "user-creator", Valid: true},
			PmUserId:  sql.NullString{String: "user-pm", Valid: true},
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-pm")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got {
			t.Fatal("expected PM to be related party")
		}
	})

	t.Run("proposer (PD) is related party", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id:             "req-1",
			CreatedBy:      sql.NullString{String: "user-creator", Valid: true},
			ProposerUserId: sql.NullString{String: "user-pd", Valid: true},
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-pd")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got {
			t.Fatal("expected proposer to be related party")
		}
	})

	t.Run("member in extra->lifecycle->members is related party", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		extra := `{"lifecycle":{"members":[{"role":"dev","users":["user-dev-1","user-dev-2"]},{"role":"qa","users":["user-qa-1"]}]}}`
		fm.seed(&model.Requirements{
			Id:        "req-1",
			CreatedBy: sql.NullString{String: "user-creator", Valid: true},
			Extra:     extra,
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-qa-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got {
			t.Fatal("expected lifecycle member to be related party")
		}
	})

	t.Run("non-related user returns false", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id:             "req-1",
			CreatedBy:      sql.NullString{String: "user-creator", Valid: true},
			PmUserId:       sql.NullString{String: "user-pm", Valid: true},
			ProposerUserId: sql.NullString{String: "user-pd", Valid: true},
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-stranger")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected stranger to NOT be related party")
		}
	})

	t.Run("invalid extra JSON does not crash", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id:        "req-1",
			CreatedBy: sql.NullString{String: "user-creator", Valid: true},
			Extra:     `{broken json`,
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-stranger")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false for broken JSON extra")
		}
	})

	t.Run("extra without lifecycle key does not match", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id:        "req-1",
			CreatedBy: sql.NullString{String: "user-creator", Valid: true},
			Extra:     `{"other":{"members":[{"users":["user-x"]}]}}`,
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-x")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false when lifecycle key is missing")
		}
	})

	t.Run("all fields null — no related party", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id: "req-1",
			// all NullString fields are Valid=false by default
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := IsRequirementRelatedParty(context.Background(), svcCtx, "req-1", "user-anyone")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false when all fields are null")
		}
	})
}

// ===========================================================================
// Tests: IsNodeMember
// ===========================================================================

func TestIsNodeMember(t *testing.T) {
	t.Parallel()

	t.Run("nil svcCtx returns error", func(t *testing.T) {
		t.Parallel()
		_, err := IsNodeMember(context.Background(), nil, "node-1", "user-1")
		if err == nil {
			t.Fatal("expected error for nil svcCtx")
		}
	})

	t.Run("nil RequirementNodesModel returns error", func(t *testing.T) {
		t.Parallel()
		svcCtx := &svc.ServiceContext{}
		_, err := IsNodeMember(context.Background(), svcCtx, "node-1", "user-1")
		if err == nil {
			t.Fatal("expected error for nil RequirementNodesModel")
		}
	})

	t.Run("node not found returns error", func(t *testing.T) {
		t.Parallel()
		fn := newFakeRequirementNodesModel()
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementNodesModel = fn

		_, err := IsNodeMember(context.Background(), svcCtx, "nonexistent", "user-1")
		if err == nil {
			t.Fatal("expected error for missing node")
		}
	})

	t.Run("assignee is node member", func(t *testing.T) {
		t.Parallel()
		fn := newFakeRequirementNodesModel()
		fn.seed(&model.RequirementNodes{
			Id:             "node-1",
			AssigneeUserId: sql.NullString{String: "user-assignee", Valid: true},
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementNodesModel = fn

		got, err := IsNodeMember(context.Background(), svcCtx, "node-1", "user-assignee")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got {
			t.Fatal("expected assignee to be node member")
		}
	})

	t.Run("assignee in extra->lifecycle->schedules is node member", func(t *testing.T) {
		t.Parallel()
		fn := newFakeRequirementNodesModel()
		extra := `{"lifecycle":{"schedules":[{"assigneeUserId":"user-sched-1"},{"assigneeUserId":"user-sched-2"}]}}`
		fn.seed(&model.RequirementNodes{
			Id:    "node-1",
			Extra: extra,
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementNodesModel = fn

		got, err := IsNodeMember(context.Background(), svcCtx, "node-1", "user-sched-2")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got {
			t.Fatal("expected schedule assignee to be node member")
		}
	})

	t.Run("non-member returns false", func(t *testing.T) {
		t.Parallel()
		fn := newFakeRequirementNodesModel()
		fn.seed(&model.RequirementNodes{
			Id:             "node-1",
			AssigneeUserId: sql.NullString{String: "user-assignee", Valid: true},
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementNodesModel = fn

		got, err := IsNodeMember(context.Background(), svcCtx, "node-1", "user-stranger")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected stranger to NOT be node member")
		}
	})

	t.Run("invalid extra JSON does not crash", func(t *testing.T) {
		t.Parallel()
		fn := newFakeRequirementNodesModel()
		fn.seed(&model.RequirementNodes{
			Id:    "node-1",
			Extra: `{broken`,
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementNodesModel = fn

		got, err := IsNodeMember(context.Background(), svcCtx, "node-1", "user-anyone")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false for broken JSON extra")
		}
	})

	t.Run("extra without lifecycle key does not match", func(t *testing.T) {
		t.Parallel()
		fn := newFakeRequirementNodesModel()
		fn.seed(&model.RequirementNodes{
			Id:    "node-1",
			Extra: `{"other":{"schedules":[{"assigneeUserId":"user-x"}]}}`,
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementNodesModel = fn

		got, err := IsNodeMember(context.Background(), svcCtx, "node-1", "user-x")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false when lifecycle key is missing")
		}
	})

	t.Run("all fields null — no member", func(t *testing.T) {
		t.Parallel()
		fn := newFakeRequirementNodesModel()
		fn.seed(&model.RequirementNodes{
			Id: "node-1",
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementNodesModel = fn

		got, err := IsNodeMember(context.Background(), svcCtx, "node-1", "user-anyone")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false when all fields are null")
		}
	})
}

// ===========================================================================
// Tests: IsTaskRelated (boundary cases — no DB available)
// ===========================================================================

func TestIsTaskRelated_NoDB(t *testing.T) {
	t.Parallel()

	t.Run("nil svcCtx returns error", func(t *testing.T) {
		t.Parallel()
		_, err := IsTaskRelated(context.Background(), nil, "task-1", "user-1")
		if err == nil {
			t.Fatal("expected error for nil svcCtx")
		}
	})

	t.Run("nil DefaultDB returns error", func(t *testing.T) {
		t.Parallel()
		svcCtx := &svc.ServiceContext{}
		_, err := IsTaskRelated(context.Background(), svcCtx, "task-1", "user-1")
		if err == nil {
			t.Fatal("expected error for nil DefaultDB")
		}
	})
}

// ===========================================================================
// Tests: HasRequirementBusinessAccess (boundary cases — no DB for space check)
// ===========================================================================

func TestHasRequirementBusinessAccess(t *testing.T) {
	t.Parallel()

	t.Run("nil svcCtx returns error", func(t *testing.T) {
		t.Parallel()
		_, err := HasRequirementBusinessAccess(context.Background(), nil, "req-1")
		if err == nil {
			t.Fatal("expected error for nil svcCtx")
		}
	})

	t.Run("no scope in context returns false", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		got, err := HasRequirementBusinessAccess(context.Background(), svcCtx, "req-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false for no scope in context")
		}
	})

	t.Run("business_id match returns true", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id:         "req-1",
			BusinessId: sql.NullString{String: "biz-123", Valid: true},
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		ctx := ctxWithPermission(map[string]interface{}{
			"authorized_business_ids": []string{"biz-123", "biz-456"},
		})
		got, err := HasRequirementBusinessAccess(ctx, svcCtx, "req-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got {
			t.Fatal("expected true for matching business_id")
		}
	})

	t.Run("business_id no match returns false", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id:         "req-1",
			BusinessId: sql.NullString{String: "biz-999", Valid: true},
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		ctx := ctxWithPermission(map[string]interface{}{
			"authorized_business_ids": []string{"biz-123"},
		})
		got, err := HasRequirementBusinessAccess(ctx, svcCtx, "req-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false for non-matching business_id")
		}
	})

	t.Run("null business_id and no space scope returns false", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		fm.seed(&model.Requirements{
			Id: "req-1",
			// BusinessId Valid=false
		})
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		ctx := ctxWithPermission(map[string]interface{}{
			"authorized_business_ids": []string{"biz-123"},
		})
		got, err := HasRequirementBusinessAccess(ctx, svcCtx, "req-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false for null business_id")
		}
	})

	t.Run("requirement not found returns error", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		ctx := ctxWithPermission(map[string]interface{}{
			"authorized_business_ids": []string{"biz-123"},
		})
		_, err := HasRequirementBusinessAccess(ctx, svcCtx, "nonexistent")
		if err == nil {
			t.Fatal("expected error for missing requirement")
		}
	})

	t.Run("empty scope returns false without DB query", func(t *testing.T) {
		t.Parallel()
		fm := newFakeRequirementsModel()
		svcCtx := &svc.ServiceContext{}
		svcCtx.RequirementsModel = fm

		// Empty permission data → GetListScope returns ok=false
		ctx := ctxWithPermission(map[string]interface{}{})
		got, err := HasRequirementBusinessAccess(ctx, svcCtx, "req-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got {
			t.Fatal("expected false for empty scope")
		}
	})
}

func TestHasBugBusinessAccess(t *testing.T) {
	t.Parallel()

	t.Run("primary business match returns true", func(t *testing.T) {
		t.Parallel()
		bugs := newFakeBugsModel()
		bugs.store["bug-1"] = &model.Bugs{Id: "bug-1", PrimaryBusinessId: "biz-1"}
		svcCtx := &svc.ServiceContext{}
		svcCtx.BugsModel = bugs
		ctx := ctxWithPermission(map[string]interface{}{"authorized_business_ids": []string{"biz-1"}})

		allowed, err := HasBugBusinessAccess(ctx, svcCtx, "bug-1")
		if err != nil || !allowed {
			t.Fatalf("allowed=%v err=%v", allowed, err)
		}
	})

	t.Run("missing bug is not visible", func(t *testing.T) {
		t.Parallel()
		svcCtx := &svc.ServiceContext{}
		svcCtx.BugsModel = newFakeBugsModel()
		ctx := ctxWithPermission(map[string]interface{}{"authorized_business_ids": []string{"biz-1"}})

		if _, err := HasBugBusinessAccess(ctx, svcCtx, "missing"); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("expected not found, got %v", err)
		}
	})
}

// ===========================================================================
// Tests: ctxkey.GetListScope (used by user_group_handler)
// ===========================================================================

func TestGetListScope(t *testing.T) {
	t.Parallel()

	t.Run("no permission data", func(t *testing.T) {
		t.Parallel()
		scope, ok := ctxkey.GetListScope(context.Background())
		if ok {
			t.Fatal("expected ok=false for missing permission data")
		}
		if len(scope.SpaceIDs) != 0 || len(scope.BusinessIDs) != 0 {
			t.Fatal("expected empty scope")
		}
	})

	t.Run("with space IDs", func(t *testing.T) {
		t.Parallel()
		ctx := ctxWithPermission(map[string]interface{}{
			"authorized_space_ids": []string{"space-1", "space-2"},
		})
		scope, ok := ctxkey.GetListScope(ctx)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if len(scope.SpaceIDs) != 2 {
			t.Fatalf("expected 2 space IDs, got %d", len(scope.SpaceIDs))
		}
	})

	t.Run("with business IDs", func(t *testing.T) {
		t.Parallel()
		ctx := ctxWithPermission(map[string]interface{}{
			"authorized_business_ids": []string{"biz-1"},
		})
		scope, ok := ctxkey.GetListScope(ctx)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if len(scope.BusinessIDs) != 1 {
			t.Fatalf("expected 1 business ID, got %d", len(scope.BusinessIDs))
		}
	})

	t.Run("empty permission data returns no scope", func(t *testing.T) {
		t.Parallel()
		ctx := ctxWithPermission(map[string]interface{}{})
		_, ok := ctxkey.GetListScope(ctx)
		if ok {
			t.Fatal("expected ok=false for empty permission data")
		}
	})

	t.Run("wrong type for space IDs (int slice instead of string slice)", func(t *testing.T) {
		t.Parallel()
		ctx := ctxWithPermission(map[string]interface{}{
			"authorized_space_ids": []int{1, 2},
		})
		_, ok := ctxkey.GetListScope(ctx)
		if ok {
			t.Fatal("expected ok=false for wrong type")
		}
	})
}

// ===========================================================================
// Integration-style: admin skips permission check, regular user doesn't
// ===========================================================================

func TestPermissionFlow_AdminSkipsRequirementCheck(t *testing.T) {
	t.Parallel()

	// Simulate the pattern used in lifecycle_api_logic.go:
	//   if !IsAdminFromCtx(l.ctx) { ... check creator ... }

	fm := newFakeRequirementsModel()
	fm.seed(&model.Requirements{
		Id:        "req-1",
		CreatedBy: sql.NullString{String: "user-creator", Valid: true},
	})
	svcCtx := &svc.ServiceContext{}
	svcCtx.RequirementsModel = fm

	tests := []struct {
		name       string
		ctx        context.Context
		wantDenied bool
	}{
		{
			name:       "system admin skips check",
			ctx:        ctxWithUserAndPermission("user-admin", map[string]interface{}{"is_system_admin": true}),
			wantDenied: false,
		},
		{
			// IsAdminFromCtx no longer treats space admins as admins, so a space
			// admin unrelated to the requirement now falls through to the
			// related-party check like any other non-admin user.
			name:       "space admin unrelated to requirement is denied",
			ctx:        ctxWithUserAndPermission("user-space-admin", map[string]interface{}{"is_space_admin": true}),
			wantDenied: true,
		},
		{
			name:       "creator passes check",
			ctx:        ctxWithUserAndPermission("user-creator", map[string]interface{}{}),
			wantDenied: false,
		},
		{
			name:       "stranger is denied",
			ctx:        ctxWithUserAndPermission("user-stranger", map[string]interface{}{}),
			wantDenied: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			denied := false
			if !IsAdminFromCtx(tt.ctx) {
				userID, err := GetUserIDFromCtx(tt.ctx)
				if err != nil {
					t.Fatalf("GetUserIDFromCtx error: %v", err)
				}
				isRelated, err := IsRequirementRelatedParty(tt.ctx, svcCtx, "req-1", userID)
				if err != nil {
					t.Fatalf("IsRequirementRelatedParty error: %v", err)
				}
				if !isRelated {
					denied = true
				}
			}
			if denied != tt.wantDenied {
				t.Fatalf("denied = %v, want %v", denied, tt.wantDenied)
			}
		})
	}
}

func TestPermissionFlow_AdminSkipsNodeCheck(t *testing.T) {
	t.Parallel()

	fn := newFakeRequirementNodesModel()
	fn.seed(&model.RequirementNodes{
		Id:             "node-1",
		AssigneeUserId: sql.NullString{String: "user-assignee", Valid: true},
	})
	svcCtx := &svc.ServiceContext{}
	svcCtx.RequirementNodesModel = fn

	tests := []struct {
		name       string
		ctx        context.Context
		wantDenied bool
	}{
		{
			name:       "system admin skips check",
			ctx:        ctxWithUserAndPermission("user-admin", map[string]interface{}{"is_system_admin": true}),
			wantDenied: false,
		},
		{
			name:       "assignee passes check",
			ctx:        ctxWithUserAndPermission("user-assignee", map[string]interface{}{}),
			wantDenied: false,
		},
		{
			name:       "stranger is denied",
			ctx:        ctxWithUserAndPermission("user-stranger", map[string]interface{}{}),
			wantDenied: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			denied := false
			if !IsAdminFromCtx(tt.ctx) {
				userID, err := GetUserIDFromCtx(tt.ctx)
				if err != nil {
					t.Fatalf("GetUserIDFromCtx error: %v", err)
				}
				isMember, err := IsNodeMember(tt.ctx, svcCtx, "node-1", userID)
				if err != nil {
					t.Fatalf("IsNodeMember error: %v", err)
				}
				if !isMember {
					denied = true
				}
			}
			if denied != tt.wantDenied {
				t.Fatalf("denied = %v, want %v", denied, tt.wantDenied)
			}
		})
	}
}

// ===========================================================================
// Test: Audit log permission flow (non-admin can only view requirement type)
// ===========================================================================

func TestAuditLogPermissionFlow(t *testing.T) {
	t.Parallel()

	// Simulates the check in audit_log_logic.go:
	//   if !IsAdminFromCtx(l.ctx) { ... must be requirement type + related party }

	fm := newFakeRequirementsModel()
	fm.seed(&model.Requirements{
		Id:        "req-1",
		CreatedBy: sql.NullString{String: "user-creator", Valid: true},
		PmUserId:  sql.NullString{String: "user-pm", Valid: true},
	})
	svcCtx := &svc.ServiceContext{}
	svcCtx.RequirementsModel = fm

	tests := []struct {
		name         string
		ctx          context.Context
		resourceType string
		resourceID   string
		wantDenied   bool
	}{
		{
			name:         "admin can view any audit log",
			ctx:          ctxWithUserAndPermission("user-admin", map[string]interface{}{"is_system_admin": true}),
			resourceType: "agent",
			resourceID:   "",
			wantDenied:   false,
		},
		{
			name:         "related party can view requirement audit log",
			ctx:          ctxWithUserAndPermission("user-creator", map[string]interface{}{}),
			resourceType: "requirement",
			resourceID:   "req-1",
			wantDenied:   false,
		},
		{
			name:         "PM can view requirement audit log",
			ctx:          ctxWithUserAndPermission("user-pm", map[string]interface{}{}),
			resourceType: "requirement",
			resourceID:   "req-1",
			wantDenied:   false,
		},
		{
			name:         "stranger denied for requirement audit log",
			ctx:          ctxWithUserAndPermission("user-stranger", map[string]interface{}{}),
			resourceType: "requirement",
			resourceID:   "req-1",
			wantDenied:   true,
		},
		{
			name:         "non-admin denied for non-requirement type",
			ctx:          ctxWithUserAndPermission("user-creator", map[string]interface{}{}),
			resourceType: "agent",
			resourceID:   "agent-1",
			wantDenied:   true,
		},
		{
			name:         "non-admin denied for empty resourceID",
			ctx:          ctxWithUserAndPermission("user-creator", map[string]interface{}{}),
			resourceType: "requirement",
			resourceID:   "",
			wantDenied:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			denied := false
			if !IsAdminFromCtx(tt.ctx) {
				userID, err := GetUserIDFromCtx(tt.ctx)
				if err != nil {
					t.Fatalf("GetUserIDFromCtx error: %v", err)
				}
				// Same logic as audit_log_logic.go
				if tt.resourceType != "requirement" || tt.resourceID == "" {
					denied = true
				} else {
					isRelated, err := IsRequirementRelatedParty(tt.ctx, svcCtx, tt.resourceID, userID)
					if err != nil {
						t.Fatalf("IsRequirementRelatedParty error: %v", err)
					}
					if !isRelated {
						denied = true
					}
				}
			}
			if denied != tt.wantDenied {
				t.Fatalf("denied = %v, want %v", denied, tt.wantDenied)
			}
		})
	}
}

// ===========================================================================
// Test: Audit log permission flow with business access fallback
// ===========================================================================

func TestAuditLogPermissionFlow_BusinessAccessFallback(t *testing.T) {
	t.Parallel()

	fm := newFakeRequirementsModel()
	fm.seed(&model.Requirements{
		Id:         "req-1",
		CreatedBy:  sql.NullString{String: "user-creator", Valid: true},
		BusinessId: sql.NullString{String: "biz-123", Valid: true},
	})
	svcCtx := &svc.ServiceContext{}
	svcCtx.RequirementsModel = fm

	tests := []struct {
		name         string
		ctx          context.Context
		resourceType string
		resourceID   string
		wantDenied   bool
	}{
		{
			name:         "related party passes",
			ctx:          ctxWithUserAndPermission("user-creator", map[string]interface{}{}),
			resourceType: "requirement",
			resourceID:   "req-1",
			wantDenied:   false,
		},
		{
			name: "business line member passes (fallback)",
			ctx: ctxWithUserAndPermission("user-biz-member", map[string]interface{}{
				"authorized_business_ids": []string{"biz-123"},
			}),
			resourceType: "requirement",
			resourceID:   "req-1",
			wantDenied:   false,
		},
		{
			name: "non-related non-biz member denied",
			ctx: ctxWithUserAndPermission("user-stranger", map[string]interface{}{
				"authorized_business_ids": []string{"biz-999"},
			}),
			resourceType: "requirement",
			resourceID:   "req-1",
			wantDenied:   true,
		},
		{
			name:         "stranger with no scope denied",
			ctx:          ctxWithUserAndPermission("user-stranger", map[string]interface{}{}),
			resourceType: "requirement",
			resourceID:   "req-1",
			wantDenied:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			denied := false
			if !IsAdminFromCtx(tt.ctx) {
				userID, err := GetUserIDFromCtx(tt.ctx)
				if err != nil {
					t.Fatalf("GetUserIDFromCtx error: %v", err)
				}
				if tt.resourceType != "requirement" || tt.resourceID == "" {
					denied = true
				} else {
					isRelated, err := IsRequirementRelatedParty(tt.ctx, svcCtx, tt.resourceID, userID)
					if err != nil {
						t.Fatalf("IsRequirementRelatedParty error: %v", err)
					}
					if !isRelated {
						// Fallback: business access
						hasBizAccess, err := HasRequirementBusinessAccess(tt.ctx, svcCtx, tt.resourceID)
						if err != nil || !hasBizAccess {
							denied = true
						}
					}
				}
			}
			if denied != tt.wantDenied {
				t.Fatalf("denied = %v, want %v", denied, tt.wantDenied)
			}
		})
	}
}

// ===========================================================================
// Test: CreateRequirement anti-spoofing pattern
// ===========================================================================

func TestCreateRequirement_AntiSpoofing(t *testing.T) {
	t.Parallel()

	// Simulates the pattern in lifecycle_api_logic.go CreateRequirement:
	//   if userID, err := GetUserIDFromCtx(l.ctx); err == nil && userID != "" {
	//       req.CreatorID = userID   // force override
	//   }

	tests := []struct {
		name           string
		ctx            context.Context
		frontendUserID string // what frontend sends
		wantCreatorID  string // what should end up in the request
	}{
		{
			name:           "authenticated user overrides frontend value",
			ctx:            ctxWithUser("real-user"),
			frontendUserID: "hacker-user",
			wantCreatorID:  "real-user",
		},
		{
			name:           "no auth context keeps frontend value",
			ctx:            context.Background(),
			frontendUserID: "frontend-user",
			wantCreatorID:  "frontend-user",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Simulate the request struct
			type createReq struct {
				CreatorID string
			}
			req := &createReq{CreatorID: tt.frontendUserID}

			// Apply the anti-spoofing logic
			if userID, err := GetUserIDFromCtx(tt.ctx); err == nil && userID != "" {
				req.CreatorID = userID
			}

			if req.CreatorID != tt.wantCreatorID {
				t.Fatalf("CreatorID = %q, want %q", req.CreatorID, tt.wantCreatorID)
			}
		})
	}
}

// Ensure imports are used
var _ = fmt.Sprintf
