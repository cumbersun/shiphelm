package logic

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type timestampBetween struct {
	min time.Time
	max time.Time
}

func (m timestampBetween) Match(value driver.Value) bool {
	timestamp, ok := value.(time.Time)
	return ok && !timestamp.Before(m.min) && !timestamp.After(m.max)
}

type fakeMulticaClient struct {
	workspaces    []multica.Resource
	workspacesErr error
	projects      []multica.Resource
	agents        []multica.Resource
	codriveToken  string
	codriveEnv    string
}

type captureSQLLogger struct {
	statements []string
}

func (l *captureSQLLogger) LogMode(logger.LogLevel) logger.Interface      { return l }
func (l *captureSQLLogger) Info(context.Context, string, ...interface{})  {}
func (l *captureSQLLogger) Warn(context.Context, string, ...interface{})  {}
func (l *captureSQLLogger) Error(context.Context, string, ...interface{}) {}
func (l *captureSQLLogger) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sqlText, _ := fc()
	l.statements = append(l.statements, sqlText)
}

type multicaWorkItemsModel struct {
	model.WorkItemsModel
	items map[string]*model.WorkItems
}

func (m *multicaWorkItemsModel) FindOne(_ context.Context, id string) (*model.WorkItems, error) {
	if item, ok := m.items[id]; ok {
		return item, nil
	}
	return nil, model.ErrNotFound
}

func (f *fakeMulticaClient) Workspaces(context.Context, string) ([]multica.Resource, error) {
	return f.workspaces, f.workspacesErr
}

func (f *fakeMulticaClient) Projects(context.Context, string, string) ([]multica.Resource, error) {
	return f.projects, nil
}

func (f *fakeMulticaClient) Agents(context.Context, string, string) ([]multica.Resource, error) {
	return f.agents, nil
}

func (f *fakeMulticaClient) CreateIssue(_ context.Context, _, codriveToken, codriveEnv, _ string, _ multica.IssueRequest) (multica.Issue, *http.Response, error) {
	f.codriveToken = codriveToken
	f.codriveEnv = codriveEnv
	return multica.Issue{}, nil, nil
}

func TestCreateRemoteIssuePassesConfiguredCodriveEnv(t *testing.T) {
	client := &fakeMulticaClient{}
	service := &MulticaService{
		client: client,
		cfg:    config.MulticaConf{CodriveEnv: "https://codrive.test/agent-mcp/mcp"},
	}

	_, _, err := service.createRemoteIssue(
		context.Background(),
		"multica-token",
		multicaMCPCredential{Secret: "codrive-token"},
		"request-1",
		multica.IssueRequest{},
	)
	if err != nil {
		t.Fatalf("createRemoteIssue: %v", err)
	}
	if client.codriveToken != "codrive-token" || client.codriveEnv != "https://codrive.test/agent-mcp/mcp" {
		t.Fatalf("codrive token=%q env=%q", client.codriveToken, client.codriveEnv)
	}
}

func TestNewMulticaServiceDerivesCodriveEnvFromAgentMCPPublicBaseURL(t *testing.T) {
	service, err := NewMulticaService(&svc.ServiceContext{Config: config.Config{
		Multica: config.MulticaConf{
			Enabled: true,
			BaseURL: "https://multica.test",
		},
		AgentMCP: config.AgentMCPConf{PublicBaseURL: "https://codrive.test/"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if service.cfg.CodriveEnv != "https://codrive.test/agent-mcp/mcp" {
		t.Fatalf("CodriveEnv=%q", service.cfg.CodriveEnv)
	}
}

func TestNewMulticaServiceKeepsExplicitCodriveEnv(t *testing.T) {
	service, err := NewMulticaService(&svc.ServiceContext{Config: config.Config{
		Multica: config.MulticaConf{
			Enabled:    true,
			BaseURL:    "https://multica.test",
			CodriveEnv: "https://override.test/custom-mcp",
		},
		AgentMCP: config.AgentMCPConf{PublicBaseURL: "https://codrive.test"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if service.cfg.CodriveEnv != "https://override.test/custom-mcp" {
		t.Fatalf("CodriveEnv=%q", service.cfg.CodriveEnv)
	}
}

func TestResolveSelectionSnapshotUsesRemoteResourceNames(t *testing.T) {
	service := &MulticaService{client: &fakeMulticaClient{
		workspaces: []multica.Resource{{ID: "workspace-1", Slug: "quality", Name: "质量空间"}},
		projects:   []multica.Resource{{ID: "project-1", Title: "支付重构"}},
		agents:     []multica.Resource{{ID: "agent-1", Name: "回归测试 Agent"}},
	}}
	projectID := "project-1"

	snapshot, err := service.resolveSelectionSnapshot(context.Background(), "token", MulticaCreateIssueRequest{
		WorkspaceID: "workspace-1",
		ProjectID:   &projectID,
		AgentID:     "agent-1",
	})
	if err != nil {
		t.Fatalf("resolve snapshot: %v", err)
	}
	if snapshot.Version != 1 || snapshot.Workspace.Name != "质量空间" || snapshot.Workspace.Slug != "quality" {
		t.Fatalf("unexpected workspace snapshot: %#v", snapshot.Workspace)
	}
	if snapshot.Project == nil || snapshot.Project.Name != "支付重构" {
		t.Fatalf("unexpected project snapshot: %#v", snapshot.Project)
	}
	if snapshot.Agent.Name != "回归测试 Agent" {
		t.Fatalf("unexpected agent snapshot: %#v", snapshot.Agent)
	}
}

func TestResolveSelectionSnapshotKeepsUnselectedProjectNull(t *testing.T) {
	service := &MulticaService{client: &fakeMulticaClient{
		workspaces: []multica.Resource{{ID: "workspace-1", Slug: "quality", Name: "质量空间"}},
		agents:     []multica.Resource{{ID: "agent-1", Name: "回归测试 Agent"}},
	}}
	snapshot, err := service.resolveSelectionSnapshot(context.Background(), "token", MulticaCreateIssueRequest{
		WorkspaceID: "workspace-1",
		AgentID:     "agent-1",
	})
	if err != nil {
		t.Fatalf("resolve snapshot: %v", err)
	}
	if snapshot.Project != nil {
		t.Fatalf("unselected project must remain null: %#v", snapshot.Project)
	}
}

func TestSaveMulticaCredentialEnsuresManagedMCPTokenOnIntegrationBinding(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	credentials := &fakeMulticaMCPCredentialStore{credential: multicaMCPCredential{CredentialID: "credential-1", UserID: "user-1", Secret: "managed-secret"}}
	service := &MulticaService{
		ctx:            &svc.ServiceContext{DefaultDB: gormDB},
		client:         &fakeMulticaClient{workspaces: []multica.Resource{{ID: "workspace-1"}}},
		cfg:            config.MulticaConf{CredentialKey: "test-key", EndpointProfile: "zading-dev"},
		mcpCredentials: credentials,
	}
	mock.ExpectExec(`(?is)INSERT INTO user_integration_credentials`).WillReturnResult(sqlmock.NewResult(0, 1))

	status, err := service.SaveCredential(context.Background(), "user-1", "multica-api-token")
	if err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}
	if !status.Configured || credentials.gotUserID != "user-1" {
		t.Fatalf("status=%+v managed credential user=%q", status, credentials.gotUserID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSaveMulticaCredentialRejectsInvalidReplacementWithoutMutatingCurrentCredential(t *testing.T) {
	sqlDB, _, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	sqlCapture := &captureSQLLogger{}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               sqlCapture,
	})
	if err != nil {
		t.Fatal(err)
	}
	service := &MulticaService{
		ctx: &svc.ServiceContext{DefaultDB: gormDB},
		client: &fakeMulticaClient{workspacesErr: &multica.Error{
			Status:  http.StatusUnauthorized,
			Code:    "TOKEN_INVALID",
			Message: "token is invalid",
		}},
		cfg: config.MulticaConf{EndpointProfile: "zading-dev"},
	}

	_, err = service.SaveCredential(context.Background(), "user-1", "invalid-new-token")
	if !errors.Is(err, ErrCredentialInvalid) {
		t.Fatalf("SaveCredential error=%v, want ErrCredentialInvalid", err)
	}
	var remote *multica.Error
	if !errors.As(err, &remote) {
		t.Fatalf("lost remote error: %v", err)
	}
	for _, statement := range sqlCapture.statements {
		if strings.Contains(strings.ToLower(statement), "user_integration_credentials") {
			t.Fatalf("invalid replacement token must not mutate the current credential: %s", statement)
		}
	}
}

func TestLoadReadableMulticaWorkItemAllowsRequirementParticipant(t *testing.T) {
	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{
		Id:        "requirement-1",
		CreatedBy: sql.NullString{String: "user-1", Valid: true},
	})
	service := &MulticaService{ctx: &svc.ServiceContext{ModelStores: svc.ModelStores{
		WorkItemsModel: &multicaWorkItemsModel{items: map[string]*model.WorkItems{
			"work-item-1": {Id: "work-item-1", RequirementId: "requirement-1"},
		}},
		RequirementsModel: requirements,
	}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": false})

	item, err := service.loadReadableMulticaWorkItem(ctx, "user-1", "work-item-1")
	if err != nil {
		t.Fatalf("load readable work item: %v", err)
	}
	if item == nil || item.Id != "work-item-1" {
		t.Fatalf("work item=%#v", item)
	}
}

func TestBindingReturnsVisibleWorkItemBindingForOrdinaryUser(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{
		Id:        "requirement-1",
		CreatedBy: sql.NullString{String: "user-1", Valid: true},
	})
	service := &MulticaService{ctx: &svc.ServiceContext{
		DefaultDB: gormDB,
		ModelStores: svc.ModelStores{
			WorkItemsModel: &multicaWorkItemsModel{items: map[string]*model.WorkItems{
				"work-item-1": {Id: "work-item-1", RequirementId: "requirement-1"},
			}},
			RequirementsModel: requirements,
		},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": false})
	mock.ExpectQuery(`(?is)SELECT .* FROM "work_item_multica_bindings" WHERE work_item_id=\$1.*LIMIT \$2`).
		WithArgs("work-item-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "work_item_id", "requirement_node_id", "workspace_id", "workspace_slug", "agent_id", "initial_status", "state", "metadata"}).
			AddRow("binding-1", "work-item-1", "node-1", "workspace-1", "quality", "agent-1", "backlog", "bound", `{}`))

	binding, err := service.Binding(ctx, "user-1", "work-item-1")
	if err != nil {
		t.Fatalf("Binding: %v", err)
	}
	if binding == nil || binding.ID != "binding-1" {
		t.Fatalf("binding=%#v", binding)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCreateIssueRetriesStaleCreatingBinding(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	requirements := newFakeRequirementsModel()
	service := &MulticaService{
		ctx: &svc.ServiceContext{
			DefaultDB: gormDB,
			ModelStores: svc.ModelStores{
				WorkItemsModel: &multicaWorkItemsModel{items: map[string]*model.WorkItems{
					"work-item-1": {Id: "work-item-1", RequirementId: "requirement-1", RequirementNodeId: "node-1"},
				}},
				RequirementsModel: requirements,
			},
		},
		cfg: config.MulticaConf{IssueCreateEnabled: true, EndpointProfile: "zading-dev", TimeoutSeconds: 10},
	}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	mock.ExpectQuery(`(?is)SELECT .* FROM "work_item_multica_bindings" WHERE work_item_id=\$1.*LIMIT \$2`).
		WithArgs("work-item-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "work_item_id", "requirement_node_id", "workspace_id", "workspace_slug", "agent_id", "initial_status", "state", "metadata"}).
			AddRow("binding-1", "work-item-1", "node-1", "workspace-1", "quality", "agent-1", "backlog", "creating", `{}`))
	now := time.Now().UTC()
	mock.ExpectExec(`(?is)UPDATE work_item_multica_bindings SET state=\$1,last_error_code=\$2,updated_at=now\(\) WHERE id=\$3 AND state=\$4 AND updated_at < \$5`).
		WithArgs(MulticaBindingFailed, "MULTICA_STALE_CREATING", "binding-1", MulticaBindingCreating, timestampBetween{min: now.Add(-16 * time.Second), max: now.Add(-14 * time.Second)}).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?is)SELECT .*secret_ciphertext.*status.*endpoint_profile.* FROM "user_integration_credentials" WHERE user_id=\$1 AND provider=\$2 AND endpoint_profile=\$3.*LIMIT \$4`).
		WithArgs("user-1", MulticaProvider, "zading-dev", 1).
		WillReturnRows(sqlmock.NewRows([]string{"secret_ciphertext", "status", "endpoint_profile"}))

	_, err = service.CreateIssue(ctx, "user-1", "work-item-1", MulticaCreateIssueRequest{})
	if !errors.Is(err, ErrCredentialMissing) {
		t.Fatalf("CreateIssue error=%v, want ErrCredentialMissing after stale binding recovery", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCreateIssueKeepsFreshCreatingBindingLocked(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	service := &MulticaService{
		ctx: &svc.ServiceContext{
			DefaultDB: gormDB,
			ModelStores: svc.ModelStores{
				WorkItemsModel: &multicaWorkItemsModel{items: map[string]*model.WorkItems{
					"work-item-1": {Id: "work-item-1", RequirementId: "requirement-1", RequirementNodeId: "node-1"},
				}},
				RequirementsModel: newFakeRequirementsModel(),
			},
		},
		cfg: config.MulticaConf{IssueCreateEnabled: true, TimeoutSeconds: 10},
	}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	mock.ExpectQuery(`(?is)SELECT .* FROM "work_item_multica_bindings" WHERE work_item_id=\$1.*LIMIT \$2`).
		WithArgs("work-item-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "work_item_id", "requirement_node_id", "workspace_id", "workspace_slug", "agent_id", "initial_status", "state", "metadata"}).
			AddRow("binding-1", "work-item-1", "node-1", "workspace-1", "quality", "agent-1", "backlog", "creating", `{}`))
	now := time.Now().UTC()
	mock.ExpectExec(`(?is)UPDATE work_item_multica_bindings SET state=\$1,last_error_code=\$2,updated_at=now\(\) WHERE id=\$3 AND state=\$4 AND updated_at < \$5`).
		WithArgs(MulticaBindingFailed, "MULTICA_STALE_CREATING", "binding-1", MulticaBindingCreating, timestampBetween{min: now.Add(-16 * time.Second), max: now.Add(-14 * time.Second)}).
		WillReturnResult(sqlmock.NewResult(0, 0))

	_, err = service.CreateIssue(ctx, "user-1", "work-item-1", MulticaCreateIssueRequest{})
	if !errors.Is(err, ErrBindingCreating) {
		t.Fatalf("CreateIssue error=%v, want ErrBindingCreating for a fresh binding", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMulticaWorkItemOperationsRejectUnrelatedUser(t *testing.T) {
	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{Id: "requirement-1"})
	service := &MulticaService{
		ctx: &svc.ServiceContext{ModelStores: svc.ModelStores{
			WorkItemsModel: &multicaWorkItemsModel{items: map[string]*model.WorkItems{
				"work-item-1": {Id: "work-item-1", RequirementId: "requirement-1", RequirementNodeId: "node-1"},
			}},
			RequirementsModel: requirements,
		}},
		cfg: config.MulticaConf{IssueCreateEnabled: true},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-2")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": false})

	if _, err := service.Binding(ctx, "user-2", "work-item-1"); !errors.Is(err, ErrMulticaWorkItemForbidden) {
		t.Fatalf("Binding error=%v, want ErrMulticaWorkItemForbidden", err)
	}
	if _, err := service.CreateIssue(ctx, "user-2", "work-item-1", MulticaCreateIssueRequest{}); !errors.Is(err, ErrMulticaWorkItemForbidden) {
		t.Fatalf("CreateIssue error=%v, want ErrMulticaWorkItemForbidden", err)
	}
}

func TestMulticaBindingMetadataJSONRoundTrip(t *testing.T) {
	want := MulticaBindingMetadata{
		Version:   1,
		Workspace: MulticaResourceSnapshot{ID: "workspace-1", Slug: "quality", Name: "质量空间"},
		Project:   &MulticaResourceSnapshot{ID: "project-1", Name: "支付重构"},
		Agent:     MulticaResourceSnapshot{ID: "agent-1", Name: "回归测试 Agent"},
	}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got MulticaBindingMetadata
	if err := got.Scan(raw); err != nil {
		t.Fatalf("scan metadata: %v", err)
	}
	if got.Workspace.Name != want.Workspace.Name || got.Project == nil || got.Project.Name != want.Project.Name || got.Agent.Name != want.Agent.Name {
		t.Fatalf("metadata round trip mismatch: %#v", got)
	}
}

func TestMulticaEnumValues(t *testing.T) {
	if MulticaProvider != IntegrationProvider("multica") || MulticaCredentialValid != CredentialStatus("valid") {
		t.Fatal("credential enum values changed")
	}
	if MulticaBindingCreating != BindingState("creating") || MulticaBindingBound != BindingState("bound") || MulticaBindingFailed != BindingState("failed") {
		t.Fatal("binding enum values changed")
	}
	if MulticaIssueBacklog != IssueInitialStatus("backlog") || MulticaIssueTodo != IssueInitialStatus("todo") {
		t.Fatal("issue status enum values changed")
	}
	if MulticaAssigneeAgent != MulticaAssigneeType("agent") || MulticaOriginCodrive != MulticaOriginType("codrive") {
		t.Fatal("issue enum values changed")
	}
}

func TestResolveMulticaCreateIssueResultReusesActiveDuplicate(t *testing.T) {
	existing := multica.Issue{ID: "issue-11", Identifier: "ALL-11"}
	issue, alreadyBound, err := resolveMulticaCreateIssueResult(multica.Issue{}, &multica.Error{
		Status: http.StatusConflict,
		Code:   "active_duplicate_issue",
		Issue:  &existing,
	})
	if err != nil {
		t.Fatalf("resolve duplicate: %v", err)
	}
	if !alreadyBound || issue.ID != existing.ID || issue.Identifier != existing.Identifier {
		t.Fatalf("issue=%+v alreadyBound=%v", issue, alreadyBound)
	}
}

func TestResolveMulticaCreateIssueResultKeepsIncompleteDuplicateAsError(t *testing.T) {
	remoteErr := &multica.Error{Status: http.StatusConflict, Code: "active_duplicate_issue"}
	_, alreadyBound, err := resolveMulticaCreateIssueResult(multica.Issue{}, remoteErr)
	if !errors.Is(err, remoteErr) || alreadyBound {
		t.Fatalf("err=%v alreadyBound=%v", err, alreadyBound)
	}
}

func TestEnsureRemoteIssueBindingAvailableRejectsAnotherBindingAndMarksCurrentFailed(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	service := &MulticaService{
		ctx: &svc.ServiceContext{DefaultDB: gormDB},
		cfg: config.MulticaConf{EndpointProfile: "zading-dev"},
	}

	mock.ExpectQuery(`(?is)SELECT .*id.* FROM "work_item_multica_bindings" WHERE .*endpoint_profile.*remote_issue_id.*id.*LIMIT`).
		WithArgs("zading-dev", "remote-issue-1", "binding-current", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("binding-other"))
	mock.ExpectExec(`(?is)UPDATE work_item_multica_bindings SET state=\$1,last_error_code=\$2,updated_at=now\(\) WHERE id=\$3`).
		WithArgs(MulticaBindingFailed, "MULTICA_REMOTE_ISSUE_ALREADY_BOUND", "binding-current").
		WillReturnResult(sqlmock.NewResult(0, 1))

	err = service.ensureRemoteIssueBindingAvailable(context.Background(), "binding-current", "remote-issue-1")
	if !errors.Is(err, ErrRemoteIssueAlreadyBound) {
		t.Fatalf("error=%v, want ErrRemoteIssueAlreadyBound", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureRemoteIssueBindingAvailableAllowsUnownedIssue(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	service := &MulticaService{
		ctx: &svc.ServiceContext{DefaultDB: gormDB},
		cfg: config.MulticaConf{EndpointProfile: "zading-dev"},
	}

	mock.ExpectQuery(`(?is)SELECT .*id.* FROM "work_item_multica_bindings" WHERE .*endpoint_profile.*remote_issue_id.*id.*LIMIT`).
		WithArgs("zading-dev", "remote-issue-1", "binding-current", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	if err := service.ensureRemoteIssueBindingAvailable(context.Background(), "binding-current", "remote-issue-1"); err != nil {
		t.Fatalf("ensure unowned remote issue: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMulticaMigrationAddsBindingMetadataSnapshot(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_multica_integration.sql")
	if err != nil {
		t.Fatalf("read multica migration: %v", err)
	}
	sqlText := strings.ToLower(string(raw))
	for _, fragment := range []string{
		"metadata jsonb not null default '{}'::jsonb",
		"alter table work_item_multica_bindings",
		"add column if not exists metadata jsonb not null default '{}'::jsonb",
		"alter table user_integration_credentials",
		"aicp_mcp_credential_id uuid",
		"aicp_mcp_credential_name varchar(128)",
		"aicp_mcp_credential_user_id uuid",
		"aicp_mcp_credential text",
		"work_item_multica_bindings_webhook_idx",
		"endpoint_profile, workspace_id, remote_identifier",
	} {
		if !strings.Contains(sqlText, fragment) {
			t.Errorf("multica migration missing %q", fragment)
		}
	}
}
