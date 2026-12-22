package logic

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
)

type multicaEmptyAssetsModel struct{ model.RequirementAssetsModel }

func (*multicaEmptyAssetsModel) Count(context.Context, model.RequirementAssetsFilter) (int64, error) {
	return 0, nil
}

func TestMulticaMissionCreationIncludesUnboundDocumentsAndLinks(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	cipher, err := multica.Encrypt("remote-token", "test-key")
	if err != nil {
		t.Fatal(err)
	}
	client := &missionCreateClient{fakeMulticaClient: fakeMulticaClient{
		workspaces: []multica.Resource{{ID: "workspace", Slug: "quality"}}, agents: []multica.Resource{{ID: "agent"}},
	}}
	service := &MulticaService{
		cfg:    config.MulticaConf{IssueCreateEnabled: true, CredentialKey: "test-key", EndpointProfile: "test", CodriveBaseURL: "https://codrive.test"},
		client: client, mcpCredentials: &fakeMulticaMCPCredentialStore{credential: multicaMCPCredential{Secret: "managed"}},
		ctx: &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{
			MissionsModel:             model.NewMissionModel(db),
			ArtifactOwnerBindingModel: &fakeArtifactOwnerBindingStore{idsByOwner: map[string][]string{"mission:mission-1": {"human-doc", "human-link"}}},
			TaskOwnerBindingModel:     &fakeTaskOwnerBindingStore{},
			TaskArtifactsModel: &fakeMissionTaskArtifactsModel{byID: map[string]*model.TaskArtifact{
				"human-doc":  {Id: "human-doc", Title: sql.NullString{String: "人工文档", Valid: true}, ArtifactType: "FINAL"},
				"human-link": {Id: "human-link", Title: sql.NullString{String: "人工链接", Valid: true}, ArtifactKind: "LINK", ArtifactType: "FINAL", SourceUrl: sql.NullString{String: "https://docs.test/mission#reference", Valid: true}},
			}},
		}},
	}
	expectMulticaMissionDetail(mock, "pending", "normal", "owner")
	mock.ExpectQuery(`SELECT .* FROM "work_item_multica_bindings" WHERE mission_id=`).WithArgs("mission-1", 1).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`SELECT .* FROM "user_integration_credentials"`).WillReturnRows(sqlmock.NewRows([]string{"secret_ciphertext", "status", "endpoint_profile"}).AddRow(cipher, "valid", "test"))
	mock.ExpectQuery(`SELECT .* FROM "work_item_multica_bindings" WHERE mission_id=`).WithArgs("mission-1", 1).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec(`INSERT INTO work_item_multica_bindings`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE work_item_multica_bindings SET remote_issue_id=`).WillReturnResult(sqlmock.NewResult(0, 1))
	_, err = service.CreateMissionIssue(adminMissionCtx(), "owner", "mission-1", MulticaCreateIssueRequest{WorkspaceID: "workspace", WorkspaceSlug: "quality", AgentID: "agent"})
	if err != nil {
		t.Fatal(err)
	}
	if client.calls != 1 {
		t.Fatalf("remote calls=%d", client.calls)
	}
	for _, want := range []string{"[人工文档](https://codrive.test/api/missions/mission-1/artifacts/human-doc/content)", "[人工链接](https://docs.test/mission#reference)"} {
		if !strings.Contains(client.request.Description, want) {
			t.Errorf("outbound description missing %q: %s", want, client.request.Description)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type multicaPublicDocumentsModel struct {
	model.TaskArtifactsModel
	rows          []*model.TaskArtifact
	err           error
	requirementID string
}

func (m *multicaPublicDocumentsModel) FindActiveRequirementDocuments(_ context.Context, id string) ([]*model.TaskArtifact, error) {
	m.requirementID = id
	return m.rows, m.err
}

func TestMulticaRequirementPublicDocumentsInIssueDescription(t *testing.T) {
	lookupErr := errors.New("document lookup failed")
	for _, name := range []string{"documents and links", "empty", "lookup failure"} {
		t.Run(name, func(t *testing.T) {
			requirements := newFakeRequirementsModel()
			requirements.seed(&model.Requirements{Id: "requirement-1", Extra: "{}"})
			documents := &multicaPublicDocumentsModel{}
			if name == "documents and links" {
				documents.rows = []*model.TaskArtifact{
					{Id: "public-doc", RequirementId: "requirement-1", ArtifactType: "FINAL", Status: "ACTIVE", Title: sql.NullString{String: "公共说明", Valid: true}, SourceUrl: sql.NullString{String: "https://signed.test/temporary", Valid: true}},
					{Id: "public-link", RequirementId: "requirement-1", ArtifactType: "FINAL", Status: "ACTIVE", Title: sql.NullString{String: "公共链接", Valid: true}, ArtifactKind: "LINK", SourceUrl: sql.NullString{String: "https://docs.test/reference?view=all#intro", Valid: true}},
				}
			} else if name == "lookup failure" {
				documents.err = lookupErr
			}
			service := &MulticaService{cfg: config.MulticaConf{CodriveBaseURL: "https://codrive.test"}, ctx: &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel:      requirements,
				RequirementNodesModel:  &requirementContextNodesModel{current: &model.RequirementNodes{Id: "node-1", NodeCode: "development"}},
				RequirementPhasesModel: &requirementContextPhasesModel{},
				RequirementAssetsModel: &multicaEmptyAssetsModel{},
				TaskArtifactsModel:     documents,
			}}}
			ctx, err := service.loadMulticaIssueTemplateContext(adminMissionCtx(), &model.WorkItems{Id: "work-item-1", RequirementId: "requirement-1", RequirementNodeId: "node-1"})
			if name == "lookup failure" {
				if !errors.Is(err, lookupErr) {
					t.Fatalf("error=%v, want document lookup failure", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			description := buildMulticaIssueRequest(multicaIssueRequestInput{Template: ctx}).Description
			if name == "documents and links" {
				for _, want := range []string{"## 需求公共文档与链接", "[公共说明](https://codrive.test/api/requirements/requirement-1/artifacts/public-doc/content)", "[公共链接](https://docs.test/reference?view=all#intro)"} {
					if !strings.Contains(description, want) {
						t.Errorf("description missing %q: %s", want, description)
					}
				}
				if strings.Contains(description, "https://signed.test/temporary") {
					t.Fatal("document must use stable content address")
				}
			} else if strings.Contains(description, "## 需求公共文档与链接") {
				t.Fatal("empty public documents must not add an empty section")
			}
			if documents.requirementID != "requirement-1" {
				t.Fatalf("queried requirement=%q", documents.requirementID)
			}
		})
	}
}
