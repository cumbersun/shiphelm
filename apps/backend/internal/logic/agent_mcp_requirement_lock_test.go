package logic

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAgentRequirementCreateBusinessLockUsesSpaceBusinessRelation(t *testing.T) {
	if strings.Contains(agentRequirementCreateBusinessLockQuery, "b.space_id") {
		t.Fatal("business table has no space_id; resolve the relation through space_business")
	}
	if !strings.Contains(agentRequirementCreateSpaceBusinessLockQuery, "from space_business") {
		t.Fatal("business space lock must use the canonical space_business relation")
	}
}

func TestLockAgentRequirementCreateDependenciesUsesCompleteLockSetWithoutStatusRestrictions(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	logic := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{DefaultDB: gormDB})
	arguments := types.AgentRequirementCreateArguments{
		ProjectID: "project-1", TemplateID: "template-1", OwnerUserID: "owner-1", SpaceID: "space-project",
		BusinessID: "business-explicit",
		Members: []types.AgentRequirementMember{
			{RoleKey: "QC", MemberType: "PARTICIPANT", Users: []string{"member-2"}},
			{RoleKey: "PM", MemberType: "OWNER", Users: []string{"member-1"}},
		},
	}

	mock.ExpectQuery(`(?s)select .* from projects .* for share`).WithArgs("project-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "space_id", "business_id"}).AddRow("project-1", "ARCHIVED", "space-project", "business-project"))
	mock.ExpectQuery(`(?s)select .* from requirement_templates .* for share`).WithArgs("template-1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("template-1"))
	mock.ExpectQuery(`(?i)select id, status from spaces where id in \(\$1\).*for share`).
		WithArgs("space-project").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("space-project", "INACTIVE"))
	mock.ExpectQuery(`(?i)with recursive .*b.id in \(\$1,\$2\).*order by b.id for share`).
		WithArgs("business-explicit", "business-project").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "parent_id"}).
			AddRow("business-explicit", "INACTIVE", "business-parent").
			AddRow("business-parent", "INACTIVE", "").
			AddRow("business-project", "INACTIVE", "business-parent"))
	mock.ExpectQuery(`(?is)select id, business_id, space_id from space_business where business_id in \(\$1,\$2,\$3\).*for share`).
		WithArgs("business-explicit", "business-parent", "business-project").
		WillReturnRows(sqlmock.NewRows([]string{"id", "business_id", "space_id"}).
			AddRow("sb-explicit", "business-explicit", "space-project").
			AddRow("sb-parent", "business-parent", "space-project").
			AddRow("sb-project", "business-project", "space-project"))
	mock.ExpectQuery(`(?i)select id, status from users where id in \(\$1,\$2,\$3,\$4\).*for share`).
		WithArgs("actor-1", "member-1", "member-2", "owner-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("actor-1", "INACTIVE").AddRow("member-1", "INACTIVE").AddRow("member-2", "INACTIVE").AddRow("owner-1", "INACTIVE"))
	mock.ExpectQuery(`(?i)select id, role_key, status from roles where role_key in \(\$1,\$2\).*for share`).
		WithArgs("PM", "QC").WillReturnRows(sqlmock.NewRows([]string{"id", "role_key", "status"}).AddRow("role-pm", "PM", "INACTIVE").AddRow("role-qc", "QC", "INACTIVE"))
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	logic.ctx = ctx
	if err := logic.lockAgentRequirementCreateDependencies(arguments); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareAgentRequirementCreateReturnsDependencyLockFailure(t *testing.T) {
	lockErr := errors.New("project lock failed")
	logic := &AgentMCPLogic{
		requirementCreateDependencyLocker: func(types.AgentRequirementCreateArguments) error { return lockErr },
	}
	err := logic.prepareAgentRequirementCreateExecution(types.AgentRequirementCreateArguments{})
	if !errors.Is(err, lockErr) {
		t.Fatalf("err=%v", err)
	}
}

func TestPrepareAgentRequirementCreatePropagatesLockedDependencyFailure(t *testing.T) {
	inactiveErr := errors.Join(ErrAgentValidation, errors.New("dependency disappeared"))
	logic := &AgentMCPLogic{
		requirementCreateDependencyLocker: func(types.AgentRequirementCreateArguments) error { return inactiveErr },
	}
	err := logic.prepareAgentRequirementCreateExecution(types.AgentRequirementCreateArguments{})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
}

func TestValidateAgentRequirementCreateBusinessScope(t *testing.T) {
	project := agentRequirementCreateProjectLock{SpaceID: "space-1", BusinessID: "business-project"}
	businesses := map[string]agentRequirementCreateDependencyLock{
		"business-project": {ID: "business-project", SpaceID: "space-1", ParentID: "business-parent"},
		"business-parent":  {ID: "business-parent", SpaceID: "space-1"},
		"business-sibling": {ID: "business-sibling", SpaceID: "space-1", ParentID: "business-parent"},
		"business-child":   {ID: "business-child", SpaceID: "space-1", ParentID: "business-project"},
		"business-other":   {ID: "business-other", SpaceID: "space-2"},
	}
	for _, businessID := range []string{"", "business-project", "business-parent", "business-sibling", "business-child"} {
		if err := validateAgentRequirementCreateBusinessScope(businessID, project, businesses); err != nil {
			t.Fatalf("business_id=%q err=%v", businessID, err)
		}
	}
	if err := validateAgentRequirementCreateBusinessScope("business-other", project, businesses); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("cross-space business err=%v", err)
	}
}

func TestAgentRequirementCreateLockQueriesUsePostgresShareLocks(t *testing.T) {
	for name, query := range agentRequirementCreateLockQueries() {
		if !regexp.MustCompile(`(?i)\bfor\s+share\b`).MatchString(query) {
			t.Fatalf("%s query does not hold a PostgreSQL share lock: %s", name, query)
		}
	}
}

func TestAgentRequirementCreateDoesNotTreatProjectMembershipAsDependency(t *testing.T) {
	if _, exists := agentRequirementCreateLockQueries()["project_members"]; exists {
		t.Fatal("requirement creation must follow the lifecycle API and not require project membership")
	}
}

// T66 修 T65 回归：template_id 留空时**不得**再去锁模板。此前无条件执行 `where id = ?`，
// 把 "" 绑进 uuid 列，PostgreSQL 抛 22P02 `invalid input syntax for type uuid: ""`，
// 表现为 Abee 建需求稳定失败而手动创建正常（手动不走这把 agent 专属的依赖锁）。
// sqlmock 未注册模板查询：一旦哪天有人把守卫去掉，这条会因"多出一次未预期的查询"而失败。
func TestLockAgentRequirementCreateDependenciesSkipsTemplateLockWhenTemplateIDOmitted(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	logic := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{DefaultDB: gormDB})
	// 复刻线上真实形状：模型省略 template_id，members 也留空（由服务端补默认角色组）。
	arguments := types.AgentRequirementCreateArguments{
		ProjectID: "project-1", SpaceID: "space-project", BusinessID: "business-explicit",
	}

	mock.ExpectQuery(`(?s)select .* from projects .* for share`).WithArgs("project-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "space_id", "business_id"}).AddRow("project-1", "ACTIVE", "space-project", "business-explicit"))
	// 注意：这里没有 requirement_templates 的 ExpectQuery——模板锁必须被跳过。
	mock.ExpectQuery(`(?i)select id, status from spaces where id in \(\$1\).*for share`).
		WithArgs("space-project").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("space-project", "ACTIVE"))
	mock.ExpectQuery(`(?i)with recursive .*order by b.id for share`).
		WithArgs("business-explicit").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "parent_id"}).AddRow("business-explicit", "ACTIVE", ""))
	mock.ExpectQuery(`(?is)select id, business_id, space_id from space_business where business_id in \(\$1\).*for share`).
		WithArgs("business-explicit").
		WillReturnRows(sqlmock.NewRows([]string{"id", "business_id", "space_id"}).AddRow("sb-1", "business-explicit", "space-project"))
	mock.ExpectQuery(`(?i)select id, status from users where id in \(\$1\).*for share`).
		WithArgs("actor-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("actor-1", "ACTIVE"))

	logic.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	if err := logic.lockAgentRequirementCreateDependencies(arguments); err != nil {
		t.Fatalf("omitted template_id must not blow up the dependency lock, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
