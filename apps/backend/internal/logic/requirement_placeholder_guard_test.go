package logic

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/model"
)

// 本文件在 T32 时写的是"比对 Nacos 配置里的占位 ID"那一版守卫。T37 把判定改成了
// 查 project_key + 反查占位业务线，配置类型 config.RequirementPlaceholderConf 随之删除，
// 这份测试却没跟着改，导致 internal/logic 整包测试从 T37 起编译不过（T34/T32/T37 的单测
// 因此一直没人真跑过）。这里按现在的实现重写，保住原有的三条行为约束：
// 未配置/查不到不拦、真实归属放行、命中占位必须拦且错误消息说清缺什么。

func placeholderTestRow(projectID, leadBusinessID, businessID string) *model.Requirements {
	return &model.Requirements{
		ProjectId:      sql.NullString{String: projectID, Valid: projectID != ""},
		LeadBusinessId: sql.NullString{String: leadBusinessID, Valid: leadBusinessID != ""},
		BusinessId:     sql.NullString{String: businessID, Valid: businessID != ""},
	}
}

func newPlaceholderGuardDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return gormDB, mock, func() { _ = db.Close() }
}

func expectPlaceholderProjectLookup(mock sqlmock.Sqlmock, projectID, projectKey, spaceID string) {
	mock.ExpectQuery(`(?is)SELECT project_key, COALESCE\(space_id::text, ''\) AS space_id FROM "projects" WHERE id = \$1 AND deleted_at IS NULL.*`).
		WithArgs(projectID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"project_key", "space_id"}).AddRow(projectKey, spaceID))
}

// 没有 DB 句柄时守卫必须整体关闭——校验不了就别拦，否则一上线会挡住所有存量需求的流转。
func TestEnsureRequirementOwnershipResolvedIsOffWithoutDB(t *testing.T) {
	t.Parallel()

	if err := ensureRequirementOwnershipResolved(context.Background(), nil, placeholderTestRow("proj-1", "biz-1", "biz-1")); err != nil {
		t.Fatalf("no-db guard must pass, got %v", err)
	}
	// 需求压根没填项目时同样不拦（判定无从下手，交给别的校验管）。
	gormDB, _, closeDB := newPlaceholderGuardDB(t)
	defer closeDB()
	if err := ensureRequirementOwnershipResolved(context.Background(), gormDB, placeholderTestRow("", "", "")); err != nil {
		t.Fatalf("empty ownership must pass, got %v", err)
	}
}

// 归属已补成真实值的需求照常放行。
func TestEnsureRequirementOwnershipResolvedAllowsRealOwnership(t *testing.T) {
	t.Parallel()

	gormDB, mock, closeDB := newPlaceholderGuardDB(t)
	defer closeDB()

	expectPlaceholderProjectLookup(mock, "real-proj", "AICP-DEMO", "space-1")
	// F19：不再有"查业务线是不是挂在占位项目下"的第二次查询——
	// 新判据只看 row 上的业务线字段是否为空，省掉一次 DB 往返。
	if err := ensureRequirementOwnershipResolved(context.Background(), gormDB, placeholderTestRow("real-proj", "real-biz", "real-biz")); err != nil {
		t.Fatalf("real ownership must pass, got %v", err)
	}
}

// 命中占位项目就要拦，且错误消息必须说清缺什么、去哪补——它会被 Abee 原样转述给用户。
func TestEnsureRequirementOwnershipResolvedBlocksPlaceholderProject(t *testing.T) {
	t.Parallel()

	gormDB, mock, closeDB := newPlaceholderGuardDB(t)
	defer closeDB()

	expectPlaceholderProjectLookup(mock, "ph-proj", placeholderProjectKeyForSpace("space-1"), "space-1")

	// F19：项目占位、但业务线已经填了真实值——只该报「所属项目」这一项。
	//
	// 旧代码在项目占位时直接把业务线也标成占位，两个字段一起报。F18 之后占位项目
	// 不再绑定业务线，那个前提不成立：沿用会让用户补完业务线仍被拦，
	// 而提示还在让他补一个已经补过的字段。
	err := ensureRequirementOwnershipResolved(context.Background(), gormDB, placeholderTestRow("ph-proj", "real-biz", "real-biz"))
	if err == nil {
		t.Fatal("placeholder ownership must be blocked")
	}
	if !errors.Is(err, ErrAgentBusinessRule) {
		t.Fatalf("guard must report a business-rule error, got %T %v", err, err)
	}
	if !strings.Contains(err.Error(), "所属项目") || !strings.Contains(err.Error(), "需求详情页") {
		t.Fatalf("error must name the missing project and where to fix it, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "主导业务线") {
		t.Fatalf("业务线已填真实值，不该被报成缺失，got %q", err.Error())
	}
}

// TestEnsureRequirementOwnershipResolvedBlocksEmptyBusiness 覆盖 F19 的新判据：
// 项目已是真实的，但业务线为空——同样不许推进，且只报「主导业务线」。
//
// 这一格在旧判据下是**漏的**：旧判据比对「业务线==占位业务线」，占位业务线已被删除，
// 恒为 false，业务线为空的需求可以一路推进到上线，归属再也补不回来。
func TestEnsureRequirementOwnershipResolvedBlocksEmptyBusiness(t *testing.T) {
	t.Parallel()

	gormDB, mock, closeDB := newPlaceholderGuardDB(t)
	defer closeDB()

	expectPlaceholderProjectLookup(mock, "real-proj", "AICP-DEMO", "space-1")

	err := ensureRequirementOwnershipResolved(context.Background(), gormDB, placeholderTestRow("real-proj", "", ""))
	if err == nil {
		t.Fatal("业务线为空必须被拦住——否则归属再也补不回来")
	}
	if !errors.Is(err, ErrAgentBusinessRule) {
		t.Fatalf("guard must report a business-rule error, got %T %v", err, err)
	}
	if !strings.Contains(err.Error(), "主导业务线") {
		t.Fatalf("error must name the missing business line, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "所属项目") {
		t.Fatalf("项目是真实的，不该被报成缺失，got %q", err.Error())
	}
}

// 查询出错一律阻断本次流转：校验不了就不放行，不能在数据库抖动的窗口里让占位需求溜过去。
func TestEnsureRequirementOwnershipResolvedBlocksOnQueryError(t *testing.T) {
	t.Parallel()

	gormDB, mock, closeDB := newPlaceholderGuardDB(t)
	defer closeDB()

	mock.ExpectQuery(`(?is)SELECT project_key.*FROM "projects".*`).
		WillReturnError(errors.New("db is flaky"))

	if err := ensureRequirementOwnershipResolved(context.Background(), gormDB, placeholderTestRow("proj-1", "biz-1", "biz-1")); err == nil {
		t.Fatal("query error must block the transition instead of silently passing")
	}
}
