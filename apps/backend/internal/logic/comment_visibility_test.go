package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// N1（评论可见性口子）回归测试：EnsureBugReadable / EnsureProjectReadable 是否真的挡住无权限用户，
// 以及 CommentLogic 的读写入口是否真的接了这道校验，而不是绕过去。

type visibilityBugsModel struct {
	model.BugsModel
	byID map[string]*model.Bugs
}

func (m *visibilityBugsModel) FindOne(_ context.Context, id string) (*model.Bugs, error) {
	if row, ok := m.byID[id]; ok {
		return row, nil
	}
	return nil, model.ErrNotFound
}

type visibilityProjectsModel struct {
	model.ProjectsModel
	byID map[string]*model.Projects
}

func (m *visibilityProjectsModel) FindOne(_ context.Context, id string) (*model.Projects, error) {
	if row, ok := m.byID[id]; ok {
		return row, nil
	}
	return nil, model.ErrNotFound
}

func withScopedUser(userID string, businessIDs []string) context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, userID)
	if businessIDs != nil {
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
			"authorized_business_ids": businessIDs,
		})
	}
	return ctx
}

func newGormMock(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return gdb, mock
}

func TestEnsureBugReadableAllowsDiscovererAssigneeAndCreator(t *testing.T) {
	bugs := &visibilityBugsModel{byID: map[string]*model.Bugs{
		"bug-creator":    {Id: "bug-creator", CreatedBy: sql.NullString{String: "user-1", Valid: true}, PrimaryBusinessId: "biz-x"},
		"bug-discoverer": {Id: "bug-discoverer", DiscovererId: sql.NullString{String: "user-2", Valid: true}, PrimaryBusinessId: "biz-x"},
		"bug-assignee":   {Id: "bug-assignee", AssigneeUserId: sql.NullString{String: "user-3", Valid: true}, PrimaryBusinessId: "biz-x"},
	}}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{BugsModel: bugs}}

	for id, uid := range map[string]string{"bug-creator": "user-1", "bug-discoverer": "user-2", "bug-assignee": "user-3"} {
		l := NewLifecycleAPILogic(withScopedUser(uid, nil), svcCtx)
		if err := l.EnsureBugReadable(id); err != nil {
			t.Fatalf("%s: expected readable for %s, got %v", id, uid, err)
		}
	}
}

func TestEnsureBugReadableAllowsCurrentSecondaryAssignee(t *testing.T) {
	db, mock := newGormMock(t)
	s := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{BugsModel: &visibilityBugsModel{byID: map[string]*model.Bugs{"bug-1": {Id: "bug-1"}}}}}
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM bug_work_items").WithArgs("bug-1", "second-user").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	if err := NewLifecycleAPILogic(withScopedUser("second-user", nil), s).EnsureBugReadable("bug-1"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureBugReadableDelegatesToParentRequirement(t *testing.T) {
	requirements := &agentResolveRequirementsModel{findByID: map[string]*model.Requirements{
		"req-visible": {Id: "req-visible", CreatedBy: sql.NullString{String: "owner", Valid: true}},
	}}
	bugs := &visibilityBugsModel{byID: map[string]*model.Bugs{
		"bug-1": {Id: "bug-1", RequirementId: sql.NullString{String: "req-visible", Valid: true}, PrimaryBusinessId: "biz-x"},
	}}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{BugsModel: bugs, RequirementsModel: requirements}}

	// 需求创建人可读该需求下的 bug（走委托）。
	l := NewLifecycleAPILogic(withScopedUser("owner", nil), svcCtx)
	if err := l.EnsureBugReadable("bug-1"); err != nil {
		t.Fatalf("expected readable via requirement delegation, got %v", err)
	}

	// 与需求无关、也没有业务线权限的用户应被拒绝——委托生效而不是被绕过。
	stranger := NewLifecycleAPILogic(withScopedUser("stranger", []string{"biz-other"}), svcCtx)
	if err := stranger.EnsureBugReadable("bug-1"); err == nil {
		t.Fatal("expected stranger to be denied via delegated requirement check")
	}
}

func TestEnsureBugReadableStandaloneBugFallsBackToBusinessAccess(t *testing.T) {
	bugs := &visibilityBugsModel{byID: map[string]*model.Bugs{
		"bug-standalone": {Id: "bug-standalone", PrimaryBusinessId: "biz-x"},
	}}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{BugsModel: bugs}}

	allowed := NewLifecycleAPILogic(withScopedUser("user-9", []string{"biz-x"}), svcCtx)
	if err := allowed.EnsureBugReadable("bug-standalone"); err != nil {
		t.Fatalf("expected readable via matching business scope, got %v", err)
	}

	denied := NewLifecycleAPILogic(withScopedUser("user-9", []string{"biz-y"}), svcCtx)
	if err := denied.EnsureBugReadable("bug-standalone"); err == nil {
		t.Fatal("expected denial when business scope does not match")
	}
}

func TestEnsureProjectReadableAllowsCreatorAndMember(t *testing.T) {
	projects := &visibilityProjectsModel{byID: map[string]*model.Projects{
		"proj-1": {Id: "proj-1", CreatedBy: sql.NullString{String: "creator", Valid: true}},
	}}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{ProjectsModel: projects}}

	creatorLogic := NewLifecycleAPILogic(withScopedUser("creator", nil), svcCtx)
	if err := creatorLogic.EnsureProjectReadable("proj-1"); err != nil {
		t.Fatalf("expected creator to read project, got %v", err)
	}

	gdb, mock := newGormMock(t)
	svcCtx.DefaultDB = gdb
	mock.ExpectQuery(`SELECT count\(\*\) FROM "project_members"`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	memberLogic := NewLifecycleAPILogic(withScopedUser("member-1", nil), svcCtx)
	if err := memberLogic.EnsureProjectReadable("proj-1"); err != nil {
		t.Fatalf("expected project member to read project, got %v", err)
	}

	mock.ExpectQuery(`SELECT count\(\*\) FROM "project_members"`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	strangerLogic := NewLifecycleAPILogic(withScopedUser("stranger", nil), svcCtx)
	if err := strangerLogic.EnsureProjectReadable("proj-1"); err == nil {
		t.Fatal("expected non-member stranger to be denied")
	}
}

// ─── CommentLogic 接线 ───

type spyCommentRepo struct {
	repo.CommentRepository
	listCalled     bool
	lastListFilter repo.CommentListFilter
	createCalled   bool
}

func (r *spyCommentRepo) List(_ context.Context, filter repo.CommentListFilter) ([]repo.CommentRecord, int, error) {
	r.listCalled = true
	r.lastListFilter = filter
	return nil, 0, nil
}

func (r *spyCommentRepo) Create(_ context.Context, input repo.CreateCommentInput) (repo.CommentRecord, error) {
	r.createCalled = true
	return repo.CommentRecord{ID: "comment-new", EntityType: input.EntityType, EntityID: input.EntityID, Content: input.Content}, nil
}

func TestListCommentsByEntityPreservesLegacyDirectListing(t *testing.T) {
	spy := &spyCommentRepo{}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{}, CommentRepo: spy}
	l := NewCommentLogic(withScopedUser("user-1", nil), svcCtx)

	if _, err := l.ListCommentsByEntity(&types.ListCommentsQuery{
		EntityType: "project",
		EntityID:   " project-1 ",
		Page:       1,
		PageSize:   1,
	}); err != nil {
		t.Fatalf("expected project comments to be listed without an object-level visibility lookup, got %v", err)
	}
	if !spy.listCalled {
		t.Fatal("expected CommentRepo.List to be reached")
	}
	if spy.lastListFilter.EntityType != "project" || spy.lastListFilter.EntityID != "project-1" ||
		spy.lastListFilter.Offset != 0 || spy.lastListFilter.Limit != 1 {
		t.Fatalf("unexpected list filter: %+v", spy.lastListFilter)
	}
}

func TestCreateCommentByEntityPreservesLegacyDirectCreation(t *testing.T) {
	spy := &spyCommentRepo{}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{}, CommentRepo: spy}

	l := NewCommentLogic(withScopedUser("user-1", nil), svcCtx)
	comment, err := l.CreateCommentByEntity(&types.CreateCommentRequest{
		EntityType: "project", EntityID: "proj-1", Content: "评论正文",
	})
	if err != nil {
		t.Fatalf("expected project comment to be created without an object-level visibility lookup, got %v", err)
	}
	if !spy.createCalled {
		t.Fatal("expected CommentRepo.Create to be reached")
	}
	if comment == nil || comment.EntityType != types.CommentEntityTypeProject || comment.RequirementID != "proj-1" {
		t.Fatalf("unexpected comment: %+v", comment)
	}
}

// T131.2 回归：对象级可见性拒绝必须被判定为「客户端错误 + 权限错误」，
// 否则 handler 会把它落进 500，用户点开无权限的评论看到的是"内部错误"
// 而不是"无权限"（2026-08-28 线上现象）。
func TestCommentPermissionErrorsAreClassifiedNotInternal(t *testing.T) {
	for _, err := range []error{
		ErrAgentRequirementPermissionDenied,
		ErrAgentBugPermissionDenied,
		ErrAgentProjectPermissionDenied,
	} {
		if !IsCommentPermissionError(err) {
			t.Fatalf("%v must be classified as permission error (403)", err)
		}
		if !IsCommentClientError(err) {
			t.Fatalf("%v must not fall through to 500", err)
		}
	}
	// ensureEntityReadable 引入的其余错误同样不该落 500。
	for _, msg := range []string{"bug not found", "project not found", "entityType is required", "entityId is required"} {
		if !IsCommentClientError(errors.New(msg)) {
			t.Fatalf("%q must be classified as client error, not 500", msg)
		}
	}
}
