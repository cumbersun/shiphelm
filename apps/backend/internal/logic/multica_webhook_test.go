package logic

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
)

type fakeMulticaMCPCredentialStore struct {
	credential multicaMCPCredential
	identity   multicaMCPIdentity
	getErr     error
	authErr    error
	gotUserID  string
	gotSecret  string
}

func (f *fakeMulticaMCPCredentialStore) GetOrCreate(_ context.Context, userID string) (multicaMCPCredential, error) {
	f.gotUserID = userID
	return f.credential, f.getErr
}

func (f *fakeMulticaMCPCredentialStore) Authenticate(_ context.Context, secret string) (multicaMCPIdentity, error) {
	f.gotSecret = secret
	return f.identity, f.authErr
}

type fakeMulticaWebhookBindingStore struct {
	binding multicaWebhookBinding
	err     error
	got     []string
}

func (f *fakeMulticaWebhookBindingStore) FindBound(_ context.Context, endpointProfile, workspaceID, identifier string) (multicaWebhookBinding, error) {
	f.got = []string{endpointProfile, workspaceID, identifier}
	return f.binding, f.err
}

type fakeMulticaStatusUpdater struct {
	changed bool
	err     error
	calls   int
	userID  string
	itemID  string
	status  string
}

func (f *fakeMulticaStatusUpdater) UpdateStatus(_ context.Context, userID, workItemID, status string) (bool, error) {
	f.calls++
	f.userID = userID
	f.itemID = workItemID
	f.status = status
	return f.changed, f.err
}

type captureMulticaCreateClient struct {
	callbackToken string
}

func (f *captureMulticaCreateClient) Workspaces(context.Context, string) ([]multica.Resource, error) {
	return nil, nil
}

func (f *captureMulticaCreateClient) Projects(context.Context, string, string) ([]multica.Resource, error) {
	return nil, nil
}

func (f *captureMulticaCreateClient) Agents(context.Context, string, string) ([]multica.Resource, error) {
	return nil, nil
}

func (f *captureMulticaCreateClient) CreateIssue(_ context.Context, _, callbackToken, _, _ string, _ multica.IssueRequest) (multica.Issue, *http.Response, error) {
	f.callbackToken = callbackToken
	return multica.Issue{ID: "issue-1", Identifier: "MUL-1"}, nil, nil
}

func TestMulticaWebhookStatusMapping(t *testing.T) {
	tests := []struct {
		input      string
		wantStatus string
		wantUpdate bool
		wantErr    bool
	}{
		{input: "backlog", wantStatus: "pending", wantUpdate: true},
		{input: "todo", wantStatus: "pending", wantUpdate: true},
		{input: "in_progress", wantStatus: "in_progress", wantUpdate: true},
		{input: "review", wantStatus: "in_progress", wantUpdate: true},
		{input: "in_review", wantStatus: "in_progress", wantUpdate: true},
		{input: "blocked", wantStatus: "in_progress", wantUpdate: true},
		{input: "done", wantStatus: "completed", wantUpdate: true},
		{input: "cancelled", wantUpdate: false},
		{input: "unknown", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			status, update, err := mapMulticaWebhookStatus(test.input)
			if (err != nil) != test.wantErr || status != test.wantStatus || update != test.wantUpdate {
				t.Fatalf("mapMulticaWebhookStatus(%q)=(%q,%v,%v), want (%q,%v,err=%v)", test.input, status, update, err, test.wantStatus, test.wantUpdate, test.wantErr)
			}
		})
	}
}

func TestMulticaStatusWebhookAuthenticatesBindingAndUpdatesAsCredentialUser(t *testing.T) {
	credentials := &fakeMulticaMCPCredentialStore{identity: multicaMCPIdentity{CredentialID: "credential-1", UserID: "user-1"}}
	bindings := &fakeMulticaWebhookBindingStore{binding: multicaWebhookBinding{
		WorkItemID:       "work-item-1",
		CredentialID:     "credential-1",
		CredentialUserID: "user-1",
	}}
	updater := &fakeMulticaStatusUpdater{changed: true}
	service := &MulticaService{
		cfg:             config.MulticaConf{Enabled: true, EndpointProfile: "zading-dev"},
		mcpCredentials:  credentials,
		webhookBindings: bindings,
		statusUpdater:   updater,
	}

	result, err := service.UpdateStatusFromWebhook(context.Background(), "callback-secret", MulticaStatusWebhookRequest{
		Workspace:  "workspace-1",
		Identifier: "MUL-1583",
		Status:     "done",
	})
	if err != nil {
		t.Fatalf("UpdateStatusFromWebhook: %v", err)
	}
	if credentials.gotSecret != "callback-secret" {
		t.Fatalf("authenticated secret=%q", credentials.gotSecret)
	}
	if len(bindings.got) != 3 || bindings.got[0] != "zading-dev" || bindings.got[1] != "workspace-1" || bindings.got[2] != "MUL-1583" {
		t.Fatalf("binding lookup=%v", bindings.got)
	}
	if updater.calls != 1 || updater.userID != "user-1" || updater.itemID != "work-item-1" || updater.status != "completed" {
		t.Fatalf("updater=%+v", updater)
	}
	if !result.Changed || result.WorkItemID != "work-item-1" || result.Status != "completed" {
		t.Fatalf("result=%+v", result)
	}
}

func TestMulticaWebhookBindingLoadsCredentialFromUserIntegrationBinding(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	mock.ExpectQuery(`(?is)SELECT .*c.aicp_mcp_credential_id.* FROM work_item_multica_bindings AS b JOIN user_integration_credentials AS c .* WHERE .*endpoint_profile.*workspace_id.*remote_identifier.*state.*LIMIT`).
		WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "credential_id", "credential_user_id"}).
			AddRow("work-item-1", "credential-1", "user-1"))

	binding, err := (&dbMulticaWebhookBindingStore{db: db}).FindBound(context.Background(), "zading-dev", "workspace-1", "MUL-1")
	if err != nil {
		t.Fatalf("FindBound: %v", err)
	}
	if binding.WorkItemID != "work-item-1" || binding.CredentialID != "credential-1" || binding.CredentialUserID != "user-1" {
		t.Fatalf("binding=%+v", binding)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMulticaStatusWebhookRejectsCredentialNotStoredOnBinding(t *testing.T) {
	service := &MulticaService{
		cfg:            config.MulticaConf{Enabled: true, EndpointProfile: "zading-dev"},
		mcpCredentials: &fakeMulticaMCPCredentialStore{identity: multicaMCPIdentity{CredentialID: "credential-other", UserID: "user-1"}},
		webhookBindings: &fakeMulticaWebhookBindingStore{binding: multicaWebhookBinding{
			WorkItemID:       "work-item-1",
			CredentialID:     "credential-1",
			CredentialUserID: "user-1",
		}},
		statusUpdater: &fakeMulticaStatusUpdater{},
	}

	_, err := service.UpdateStatusFromWebhook(context.Background(), "callback-secret", MulticaStatusWebhookRequest{Workspace: "workspace-1", Identifier: "MUL-1", Status: "done"})
	if !errors.Is(err, ErrMulticaWebhookForbidden) {
		t.Fatalf("error=%v, want ErrMulticaWebhookForbidden", err)
	}
}

func TestMulticaStatusWebhookAcceptsCancelledWithoutMutatingWorkItem(t *testing.T) {
	updater := &fakeMulticaStatusUpdater{}
	service := &MulticaService{
		cfg:             config.MulticaConf{Enabled: true, EndpointProfile: "zading-dev"},
		mcpCredentials:  &fakeMulticaMCPCredentialStore{identity: multicaMCPIdentity{CredentialID: "credential-1", UserID: "user-1"}},
		webhookBindings: &fakeMulticaWebhookBindingStore{binding: multicaWebhookBinding{WorkItemID: "work-item-1", CredentialID: "credential-1", CredentialUserID: "user-1"}},
		statusUpdater:   updater,
	}

	result, err := service.UpdateStatusFromWebhook(context.Background(), "callback-secret", MulticaStatusWebhookRequest{Workspace: "workspace-1", Identifier: "MUL-1", Status: "cancelled"})
	if err != nil {
		t.Fatalf("UpdateStatusFromWebhook: %v", err)
	}
	if updater.calls != 0 || result.Changed || result.Status != "cancelled" {
		t.Fatalf("updater calls=%d result=%+v", updater.calls, result)
	}
}

func TestMulticaStatusUpdaterDoesNotRegressCompletedWorkItem(t *testing.T) {
	updater := &workItemMulticaStatusUpdater{ctx: &svc.ServiceContext{ModelStores: svc.ModelStores{
		WorkItemsModel: &multicaWorkItemsModel{items: map[string]*model.WorkItems{
			"work-item-1": {Id: "work-item-1", Status: "completed"},
		}},
	}}}
	changed, err := updater.UpdateStatus(context.Background(), "user-1", "work-item-1", "in_progress")
	if err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	if changed {
		t.Fatal("completed work item must not regress")
	}
}

func TestCreateRemoteMulticaIssueUsesManagedMCPToken(t *testing.T) {
	credentials := &fakeMulticaMCPCredentialStore{credential: multicaMCPCredential{CredentialID: "credential-1", UserID: "user-1", Secret: "managed-secret"}}
	client := &captureMulticaCreateClient{}
	service := &MulticaService{mcpCredentials: credentials, client: client}

	credential, err := service.resolveMulticaMCPToken(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("resolveMulticaMCPToken: %v", err)
	}
	_, _, err = service.createRemoteIssue(context.Background(), "multica-token", credential, "request-1", multica.IssueRequest{})
	if err != nil {
		t.Fatalf("createRemoteIssue: %v", err)
	}
	if credentials.gotUserID != "user-1" || credential.CredentialID != "credential-1" || client.callbackToken != "managed-secret" {
		t.Fatalf("credential=%+v gotUser=%q callbackToken=%q", credential, credentials.gotUserID, client.callbackToken)
	}
}
