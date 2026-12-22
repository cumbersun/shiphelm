package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrMulticaDisabled          = errors.New("multica integration is disabled")
	ErrCredentialMissing        = errors.New("multica credential is not configured")
	ErrCredentialInvalid        = errors.New("multica credential is invalid")
	ErrBindingCreating          = errors.New("MULTICA_ISSUE_CREATING")
	ErrBindingExists            = errors.New("MULTICA_ISSUE_ALREADY_BOUND")
	ErrRemoteIssueAlreadyBound  = errors.New("MULTICA_REMOTE_ISSUE_ALREADY_BOUND")
	ErrMulticaWorkItemForbidden = errors.New("multica work item access denied")
)

const (
	defaultMulticaTimeout            = 10 * time.Second
	multicaCreatingBindingRetryGrace = 5 * time.Second
	multicaStaleCreatingErrorCode    = "MULTICA_STALE_CREATING"
	multicaRemoteIssueBoundErrorCode = "MULTICA_REMOTE_ISSUE_ALREADY_BOUND"
)

type MulticaCredentialStatus struct {
	Configured      bool             `json:"configured"`
	Status          CredentialStatus `json:"status,omitempty"`
	EndpointProfile string           `json:"endpoint_profile"`
	LastVerifiedAt  *time.Time       `json:"last_verified_at,omitempty"`
}
type MulticaBinding struct {
	BugID             string                 `json:"bug_id,omitempty"`
	MissionID         string                 `json:"mission_id,omitempty"`
	ID                string                 `json:"id"`
	WorkItemID        string                 `json:"work_item_id,omitempty"`
	RequirementNodeID string                 `json:"requirement_node_id,omitempty"`
	WorkspaceID       string                 `json:"workspace_id"`
	WorkspaceSlug     string                 `json:"workspace_slug"`
	ProjectID         *string                `json:"project_id,omitempty"`
	AgentID           string                 `json:"agent_id"`
	RemoteIssueID     *string                `json:"remote_issue_id,omitempty"`
	RemoteIdentifier  string                 `json:"remote_identifier,omitempty"`
	RemoteIssueURL    string                 `json:"remote_issue_url,omitempty"`
	InitialStatus     IssueInitialStatus     `json:"initial_status"`
	State             BindingState           `json:"state"`
	Metadata          MulticaBindingMetadata `json:"metadata" gorm:"type:jsonb"`
	AlreadyBound      bool                   `json:"already_bound,omitempty"`
}

type multicaCredentialRow struct {
	ID               string
	SecretCiphertext sql.NullString
	Status           CredentialStatus
	EndpointProfile  string
	LastVerifiedAt   sql.NullTime
}

type MulticaService struct {
	ctx                  *svc.ServiceContext
	client               multicaClient
	cfg                  config.MulticaConf
	mcpCredentials       multicaMCPCredentialStore
	webhookBindings      multicaWebhookBindingStore
	statusUpdater        multicaStatusUpdater
	missionStatusUpdater multicaStatusUpdater
}

type multicaClient interface {
	Workspaces(context.Context, string) ([]multica.Resource, error)
	Projects(context.Context, string, string) ([]multica.Resource, error)
	Agents(context.Context, string, string) ([]multica.Resource, error)
	CreateIssue(context.Context, string, string, string, string, multica.IssueRequest) (multica.Issue, *http.Response, error)
}

func NewMulticaService(ctx *svc.ServiceContext) (*MulticaService, error) {
	if ctx == nil || !ctx.Conf().Multica.Enabled {
		return nil, ErrMulticaDisabled
	}
	timeout := time.Duration(ctx.Conf().Multica.TimeoutSeconds) * time.Second
	client, err := multica.NewClient(ctx.Conf().Multica.BaseURL, timeout)
	if err != nil {
		return nil, err
	}
	cfg := ctx.Conf().Multica
	if strings.TrimSpace(cfg.CodriveEnv) == "" && ctx.Conf().AgentMCPPublicBaseURL() != "" {
		cfg.CodriveEnv = ctx.Conf().AgentMCPPublicBaseURL() + "/agent-mcp/mcp"
	}
	return &MulticaService{
		ctx:                  ctx,
		client:               client,
		cfg:                  cfg,
		mcpCredentials:       newDBMulticaMCPCredentialStore(ctx.DefaultDB, ctx.Conf().Multica.EndpointProfile),
		webhookBindings:      &dbMulticaWebhookBindingStore{db: ctx.DefaultDB},
		statusUpdater:        &workItemMulticaStatusUpdater{ctx: ctx},
		missionStatusUpdater: &missionMulticaStatusUpdater{ctx: ctx},
	}, nil
}

func (s *MulticaService) Connection(ctx context.Context, userID string) (MulticaCredentialStatus, error) {
	var row multicaCredentialRow
	err := s.ctx.DefaultDB.WithContext(ctx).Table("user_integration_credentials").Select("id, secret_ciphertext, status, endpoint_profile, last_verified_at").Where("user_id = ? AND provider = ? AND endpoint_profile = ?", userID, MulticaProvider, s.cfg.EndpointProfile).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return MulticaCredentialStatus{EndpointProfile: s.cfg.EndpointProfile}, nil
	}
	if err != nil {
		return MulticaCredentialStatus{}, err
	}
	return MulticaCredentialStatus{Configured: row.SecretCiphertext.Valid && row.SecretCiphertext.String != "" && row.Status == MulticaCredentialValid, Status: row.Status, EndpointProfile: row.EndpointProfile, LastVerifiedAt: nullTimePtr(row.LastVerifiedAt)}, nil
}

func nullTimePtr(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	return &v.Time
}

func (s *MulticaService) SaveCredential(ctx context.Context, userID, token string) (MulticaCredentialStatus, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return MulticaCredentialStatus{}, errors.New("token is required")
	}
	if s.ctx.DefaultDB == nil {
		return MulticaCredentialStatus{}, errors.New("database not configured")
	}
	if _, err := s.client.Workspaces(ctx, token); err != nil {
		var remote *multica.Error
		if errors.As(err, &remote) && remote.Status == http.StatusUnauthorized {
			return MulticaCredentialStatus{}, fmt.Errorf("%w: %w", ErrCredentialInvalid, err)
		}
		return MulticaCredentialStatus{}, err
	}
	ciphertext, err := multica.Encrypt(token, s.cfg.CredentialKey)
	if err != nil {
		return MulticaCredentialStatus{}, err
	}
	now := time.Now().UTC()
	id := uuid.NewString()
	err = s.ctx.DefaultDB.WithContext(ctx).Exec(`INSERT INTO user_integration_credentials (id,user_id,provider,endpoint_profile,secret_ciphertext,token_fingerprint,status,last_verified_at,created_at,updated_at,revoked_at) VALUES (?,?,?,?,?,?,?,?,?,?,NULL) ON CONFLICT (user_id,provider,endpoint_profile) DO UPDATE SET secret_ciphertext=EXCLUDED.secret_ciphertext, token_fingerprint=EXCLUDED.token_fingerprint, status=EXCLUDED.status, last_verified_at=EXCLUDED.last_verified_at, updated_at=EXCLUDED.updated_at, revoked_at=NULL`, id, userID, MulticaProvider, s.cfg.EndpointProfile, ciphertext, multica.Fingerprint(token), MulticaCredentialValid, now, now, now).Error
	if err != nil {
		return MulticaCredentialStatus{}, err
	}
	if _, err := s.resolveMulticaMCPToken(ctx, userID); err != nil {
		return MulticaCredentialStatus{}, err
	}
	return MulticaCredentialStatus{Configured: true, Status: MulticaCredentialValid, EndpointProfile: s.cfg.EndpointProfile, LastVerifiedAt: &now}, nil
}

func (s *MulticaService) DeleteCredential(ctx context.Context, userID string) error {
	return s.ctx.DefaultDB.WithContext(ctx).Exec(`UPDATE user_integration_credentials SET secret_ciphertext=NULL, status=?, revoked_at=now(), updated_at=now() WHERE user_id=? AND provider=? AND endpoint_profile=?`, MulticaCredentialRevoked, userID, MulticaProvider, s.cfg.EndpointProfile).Error
}

func (s *MulticaService) secret(ctx context.Context, userID string) (string, error) {
	var row multicaCredentialRow
	err := s.ctx.DefaultDB.WithContext(ctx).Table("user_integration_credentials").Select("secret_ciphertext, status, endpoint_profile").Where("user_id=? AND provider=? AND endpoint_profile=?", userID, MulticaProvider, s.cfg.EndpointProfile).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || !row.SecretCiphertext.Valid || row.Status != MulticaCredentialValid {
		return "", ErrCredentialMissing
	}
	return multica.Decrypt(row.SecretCiphertext.String, s.cfg.CredentialKey)
}

func (s *MulticaService) Workspaces(ctx context.Context, userID string) ([]multica.Resource, error) {
	token, err := s.secret(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.client.Workspaces(ctx, token)
}
func (s *MulticaService) Projects(ctx context.Context, userID, id string) ([]multica.Resource, error) {
	token, err := s.secret(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.client.Projects(ctx, token, id)
}
func (s *MulticaService) Agents(ctx context.Context, userID, id string) ([]multica.Resource, error) {
	token, err := s.secret(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.client.Agents(ctx, token, id)
}

func (s *MulticaService) Binding(ctx context.Context, userID, workItemID string) (*MulticaBinding, error) {
	if _, err := s.loadReadableMulticaWorkItem(ctx, userID, workItemID); err != nil {
		return nil, err
	}
	return s.findBinding(ctx, workItemID)
}

func (s *MulticaService) findBinding(ctx context.Context, workItemID string) (*MulticaBinding, error) {
	return s.findTargetBinding(ctx, multicaBindingTarget{WorkItemID: workItemID})
}

func (s *MulticaService) findTargetBinding(ctx context.Context, target multicaBindingTarget) (*MulticaBinding, error) {
	var b MulticaBinding
	column, id := "work_item_id", target.WorkItemID
	if target.MissionID != "" {
		column, id = "mission_id", target.MissionID
	} else if target.BugID != "" {
		column, id = "bug_id", target.BugID
	}
	err := s.ctx.DefaultDB.WithContext(ctx).Table("work_item_multica_bindings").Where(column+"=?", id).Take(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &b, err
}

func (s *MulticaService) recoverStaleCreatingBinding(ctx context.Context, bindingID string) (bool, error) {
	timeout := time.Duration(s.cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultMulticaTimeout
	}
	staleBefore := time.Now().UTC().Add(-(timeout + multicaCreatingBindingRetryGrace))
	result := s.ctx.DefaultDB.WithContext(ctx).Exec(
		`UPDATE work_item_multica_bindings SET state=?,last_error_code=?,updated_at=now() WHERE id=? AND state=? AND updated_at < ?`,
		MulticaBindingFailed,
		multicaStaleCreatingErrorCode,
		bindingID,
		MulticaBindingCreating,
		staleBefore,
	)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (s *MulticaService) ensureRemoteIssueBindingAvailable(ctx context.Context, bindingID, remoteIssueID string) error {
	var owner struct {
		ID string
	}
	err := s.ctx.DefaultDB.WithContext(ctx).
		Table("work_item_multica_bindings").
		Select("id").
		Where("endpoint_profile=? AND remote_issue_id=? AND id<>?", s.cfg.EndpointProfile, remoteIssueID, bindingID).
		Take(&owner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.ctx.DefaultDB.WithContext(ctx).Exec(
		`UPDATE work_item_multica_bindings SET state=?,last_error_code=?,updated_at=now() WHERE id=?`,
		MulticaBindingFailed,
		multicaRemoteIssueBoundErrorCode,
		bindingID,
	).Error; err != nil {
		return err
	}
	return ErrRemoteIssueAlreadyBound
}

func (s *MulticaService) CreateIssue(ctx context.Context, userID, workItemID string, req MulticaCreateIssueRequest) (*MulticaBinding, error) {
	if !s.cfg.IssueCreateEnabled {
		return nil, ErrMulticaDisabled
	}
	wi, err := s.loadReadableMulticaWorkItem(ctx, userID, workItemID)
	if err != nil {
		return nil, err
	}
	if wi == nil || strings.TrimSpace(wi.RequirementNodeId) == "" {
		return nil, errors.New("requirement test work item not found")
	}
	return s.createIssueForTarget(ctx, userID, multicaBindingTarget{WorkItemID: workItemID, RequirementNodeID: wi.RequirementNodeId}, req, func() (multica.IssueRequest, error) {
		template, err := s.loadMulticaIssueTemplateContext(ctx, wi)
		if err != nil {
			return multica.IssueRequest{}, err
		}
		return buildMulticaIssueRequest(multicaIssueRequestInput{WorkItemID: workItemID, WorkItemTitle: wi.Title, Template: template}), nil
	})
}

type multicaBindingTarget struct {
	WorkItemID        string
	RequirementNodeID string
	MissionID         string
	BugID             string
}

// externalID uses the legacy Multica work_item_id field for either target.
// Local persistence and permission checks continue to use the explicit type.
func (t multicaBindingTarget) externalID() string {
	if t.MissionID != "" {
		return t.MissionID
	}
	if t.BugID != "" {
		return t.BugID
	}
	return t.WorkItemID
}

func (s *MulticaService) createIssueForTarget(ctx context.Context, userID string, target multicaBindingTarget, req MulticaCreateIssueRequest, buildRequest func() (multica.IssueRequest, error)) (*MulticaBinding, error) {
	if existing, err := s.findTargetBinding(ctx, target); err != nil {
		return nil, err
	} else if existing != nil {
		if existing.State == MulticaBindingBound {
			existing.AlreadyBound = true
			return existing, nil
		}
		if existing.State == MulticaBindingCreating {
			recovered, err := s.recoverStaleCreatingBinding(ctx, existing.ID)
			if err != nil {
				return nil, err
			}
			if !recovered {
				return nil, ErrBindingCreating
			}
			existing.State = MulticaBindingFailed
		}
		if existing.RemoteIssueID != nil && strings.TrimSpace(*existing.RemoteIssueID) != "" {
			// The remote issue was created, but the local state update may have failed.
			// Do not create another remote issue on retry.
			if err := s.ctx.DefaultDB.WithContext(ctx).Exec(`UPDATE work_item_multica_bindings SET state=?,updated_at=now() WHERE id=?`, MulticaBindingBound, existing.ID).Error; err != nil {
				return nil, err
			}
			existing.State = MulticaBindingBound
			existing.AlreadyBound = true
			return existing, nil
		}
	}
	token, err := s.secret(ctx, userID)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.resolveSelectionSnapshot(ctx, token, req)
	if err != nil {
		return nil, err
	}
	issueRequest, err := buildRequest()
	if err != nil {
		return nil, err
	}
	metadata, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	workspaceSlug := snapshot.Workspace.Slug
	if workspaceSlug == "" {
		workspaceSlug = strings.TrimSpace(req.WorkspaceSlug)
	}
	status := MulticaIssueBacklog
	if req.StartImmediately {
		status = MulticaIssueTodo
	}
	requestID := uuid.NewString()
	bindingID := uuid.NewString()
	mcpCredential, err := s.resolveMulticaMCPToken(ctx, userID)
	if err != nil {
		return nil, err
	}
	if existing, err := s.findTargetBinding(ctx, target); err != nil {
		return nil, err
	} else if existing != nil && existing.State == MulticaBindingFailed {
		// Reuse the failed local binding so retry does not violate the unique
		// target uniqueness constraint. The remote origin remains stable.
		bindingID = existing.ID
		result := s.ctx.DefaultDB.WithContext(ctx).Exec(`UPDATE work_item_multica_bindings SET requirement_node_id=?,endpoint_profile=?,workspace_id=?,workspace_slug=?,project_id=?,agent_id=?,initial_status=?,state=?,metadata=?::jsonb,request_id=?,created_by=?,last_error_code=NULL,updated_at=now() WHERE id=? AND state=?`, nullableUUIDAny(target.RequirementNodeID), s.cfg.EndpointProfile, req.WorkspaceID, workspaceSlug, req.ProjectID, req.AgentID, status, MulticaBindingCreating, string(metadata), requestID, userID, bindingID, MulticaBindingFailed)
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected != 1 {
			return nil, ErrBindingCreating
		}
	} else if existing == nil {
		// Target uniqueness is the local concurrency gate.
		result := s.ctx.DefaultDB.WithContext(ctx).Exec(`INSERT INTO work_item_multica_bindings (id,work_item_id,requirement_node_id,mission_id,bug_id,endpoint_profile,workspace_id,workspace_slug,project_id,agent_id,initial_status,state,metadata,request_id,created_by) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?::jsonb,?,?) ON CONFLICT DO NOTHING`, bindingID, nullableUUIDAny(target.WorkItemID), nullableUUIDAny(target.RequirementNodeID), nullableUUIDAny(target.MissionID), nullableUUIDAny(target.BugID), s.cfg.EndpointProfile, req.WorkspaceID, workspaceSlug, req.ProjectID, req.AgentID, status, MulticaBindingCreating, string(metadata), requestID, userID)
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected != 1 {
			return nil, ErrBindingCreating
		}
	} else {
		return nil, ErrBindingCreating
	}
	issueRequest.WorkspaceID = req.WorkspaceID
	issueRequest.WorkspaceSlug = workspaceSlug
	issueRequest.Status = string(status)
	issueRequest.AssigneeType = string(MulticaAssigneeAgent)
	issueRequest.AssigneeID = req.AgentID
	issueRequest.ProjectID = req.ProjectID
	issueRequest.WorkItemID = target.externalID()
	issueRequest.OriginID = target.externalID()
	issueRequest.OriginType = string(MulticaOriginCodrive)
	issueRequest.RequireOrigin = target.MissionID != "" || target.BugID != ""
	issue, alreadyBound, err := s.createRemoteIssue(ctx, token, mcpCredential, requestID, issueRequest)
	if err != nil {
		_ = s.ctx.DefaultDB.WithContext(ctx).Exec(`UPDATE work_item_multica_bindings SET state=?,last_error_code=?,updated_at=now() WHERE id=?`, MulticaBindingFailed, errorCode(err), bindingID).Error
		return nil, err
	}
	if alreadyBound {
		if err := s.ensureRemoteIssueBindingAvailable(ctx, bindingID, issue.ID); err != nil {
			return nil, err
		}
	}
	issueURL := issue.URL
	if issueURL == "" {
		issueKey := issue.Identifier
		if issueKey == "" {
			issueKey = issue.ID
		}
		issueURL = strings.TrimRight(s.cfg.BaseURL, "/") + "/" + workspaceSlug + "/issues/" + issueKey
	}
	if err := s.ctx.DefaultDB.WithContext(ctx).Exec(`UPDATE work_item_multica_bindings SET remote_issue_id=?,remote_identifier=?,remote_issue_url=?,state=?,updated_at=now() WHERE id=?`, issue.ID, issue.Identifier, issueURL, MulticaBindingBound, bindingID).Error; err != nil {
		return nil, err
	}
	return &MulticaBinding{ID: bindingID, WorkItemID: target.WorkItemID, RequirementNodeID: target.RequirementNodeID, MissionID: target.MissionID, BugID: target.BugID, WorkspaceID: req.WorkspaceID, WorkspaceSlug: workspaceSlug, ProjectID: req.ProjectID, AgentID: req.AgentID, RemoteIssueID: &issue.ID, RemoteIdentifier: issue.Identifier, RemoteIssueURL: issueURL, InitialStatus: status, State: MulticaBindingBound, Metadata: snapshot, AlreadyBound: alreadyBound}, nil
}

func (s *MulticaService) resolveMulticaMCPToken(ctx context.Context, userID string) (multicaMCPCredential, error) {
	if s == nil || s.mcpCredentials == nil {
		return multicaMCPCredential{}, errors.New("multica mcp credential service is not configured")
	}
	return s.mcpCredentials.GetOrCreate(ctx, strings.TrimSpace(userID))
}

func (s *MulticaService) createRemoteIssue(ctx context.Context, token string, credential multicaMCPCredential, requestID string, issueRequest multica.IssueRequest) (multica.Issue, bool, error) {
	issue, _, err := s.client.CreateIssue(ctx, token, credential.Secret, strings.TrimSpace(s.cfg.CodriveEnv), requestID, issueRequest)
	return resolveMulticaCreateIssueResult(issue, err)
}

func resolveMulticaCreateIssueResult(issue multica.Issue, err error) (multica.Issue, bool, error) {
	if err == nil {
		return issue, false, nil
	}
	var remote *multica.Error
	if errors.As(err, &remote) && remote.Code == "active_duplicate_issue" && remote.Issue != nil && strings.TrimSpace(remote.Issue.ID) != "" {
		return *remote.Issue, true, nil
	}
	return multica.Issue{}, false, err
}

func (s *MulticaService) loadReadableMulticaWorkItem(ctx context.Context, userID, workItemID string) (*model.WorkItems, error) {
	if s == nil || s.ctx == nil || s.ctx.WorkItemsModel == nil || s.ctx.RequirementsModel == nil {
		return nil, errors.New("multica work item permission is not configured")
	}
	userID = strings.TrimSpace(userID)
	workItemID = strings.TrimSpace(workItemID)
	if userID == "" {
		return nil, ErrMulticaWorkItemForbidden
	}
	wi, err := s.ctx.WorkItemsModel.FindOne(ctx, workItemID)
	if err != nil {
		return nil, err
	}
	if wi == nil || strings.TrimSpace(wi.RequirementId) == "" {
		return nil, errors.New("requirement test work item not found")
	}
	if IsAdminFromCtx(ctx) {
		return wi, nil
	}
	isRelated, err := IsRequirementRelatedParty(ctx, s.ctx, wi.RequirementId, userID)
	if err != nil {
		return nil, err
	}
	if isRelated {
		return wi, nil
	}
	hasBusinessAccess, err := HasRequirementBusinessAccess(ctx, s.ctx, wi.RequirementId)
	if err != nil {
		return nil, err
	}
	if !hasBusinessAccess {
		return nil, ErrMulticaWorkItemForbidden
	}
	return wi, nil
}

func (s *MulticaService) resolveSelectionSnapshot(ctx context.Context, token string, req MulticaCreateIssueRequest) (MulticaBindingMetadata, error) {
	workspaces, err := s.client.Workspaces(ctx, token)
	if err != nil {
		return MulticaBindingMetadata{}, err
	}
	workspace, ok := findMulticaResource(workspaces, req.WorkspaceID)
	if !ok {
		return MulticaBindingMetadata{}, errors.New("MULTICA_WORKSPACE_NOT_FOUND")
	}

	agents, err := s.client.Agents(ctx, token, req.WorkspaceID)
	if err != nil {
		return MulticaBindingMetadata{}, err
	}
	agent, ok := findMulticaResource(agents, req.AgentID)
	if !ok {
		return MulticaBindingMetadata{}, errors.New("MULTICA_AGENT_NOT_FOUND")
	}

	snapshot := MulticaBindingMetadata{
		Version:   1,
		Workspace: snapshotResource(workspace),
		Agent:     snapshotResource(agent),
	}
	if req.ProjectID != nil && strings.TrimSpace(*req.ProjectID) != "" {
		projects, err := s.client.Projects(ctx, token, req.WorkspaceID)
		if err != nil {
			return MulticaBindingMetadata{}, err
		}
		project, ok := findMulticaResource(projects, *req.ProjectID)
		if !ok {
			return MulticaBindingMetadata{}, errors.New("MULTICA_PROJECT_NOT_FOUND")
		}
		value := snapshotResource(project)
		snapshot.Project = &value
	}
	return snapshot, nil
}

func findMulticaResource(resources []multica.Resource, id string) (multica.Resource, bool) {
	id = strings.TrimSpace(id)
	for _, resource := range resources {
		if resource.ID == id {
			return resource, true
		}
	}
	return multica.Resource{}, false
}

func snapshotResource(resource multica.Resource) MulticaResourceSnapshot {
	name := strings.TrimSpace(resource.Name)
	if name == "" {
		name = strings.TrimSpace(resource.Title)
	}
	if name == "" {
		name = strings.TrimSpace(resource.Slug)
	}
	if name == "" {
		name = resource.ID
	}
	return MulticaResourceSnapshot{ID: resource.ID, Slug: resource.Slug, Name: name}
}

func errorCode(err error) string {
	var remote *multica.Error
	if errors.As(err, &remote) {
		return fmt.Sprintf("HTTP_%d", remote.Status)
	}
	return "MULTICA_REQUEST_FAILED"
}
