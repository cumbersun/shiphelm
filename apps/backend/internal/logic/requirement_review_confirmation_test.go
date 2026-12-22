package logic

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"reflect"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInformationSnapshotToConfirmationPersistsCollaborations(t *testing.T) {
	const initiator = "11111111-1111-4111-8111-111111111111"
	const lead = "22222222-2222-4222-8222-222222222222"
	for _, clear := range []bool{false, true} {
		name := "retain initiator"
		if clear {
			name = "explicit clear"
		}
		t.Run(name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			mock.ExpectQuery("FROM requirements r").WithArgs("requirement-test").WillReturnRows(sqlmock.NewRows([]string{"id", "title", "description", "priority", "project_id", "business_id", "lead_business_id"}).AddRow("requirement-test", "规则回归", "描述", "P2", "project-test", initiator, lead))
			mock.ExpectQuery("FROM requirement_business rb").WithArgs("requirement-test").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(initiator, "A").AddRow(lead, "B"))
			mock.ExpectQuery("FROM requirement_participants rp").WithArgs("requirement-test").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
			snapshot, err := review.BuildSourceSnapshot(ctx, db, "requirement-test", map[string]any{"complexity": "L2", "requirementType": "其它", "clientTypes": []string{"web"}})
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(snapshot.EditableFields)
			if err != nil {
				t.Fatal(err)
			}
			var values review.RequirementInfoValues
			if err := json.Unmarshal(body, &values); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(values.CollaborationBusinessIDs, []string{initiator}) {
				t.Fatalf("snapshot lost initiator: %v", values.CollaborationBusinessIDs)
			}
			if clear {
				values.CollaborationBusinessIDs = []string{}
			}
			values.Sites = []string{"MAIN"}
			values = review.NormalizeRequirementInfoValues(values)
			if err := review.ValidateRequirementInfoValues(values); err != nil {
				t.Fatal(err)
			}
			logic := &RequirementReviewLogic{ctx: ctx, svcCtx: &svc.ServiceContext{
				DefaultDB:   db,
				ProjectRepo: &reviewConfirmationProjectRepo{project: repo.ProjectRecord{ID: "project-test", SpaceID: "space-test"}},
				BusinessRepo: &reviewConfirmationBusinessRepo{businesses: map[string]repo.BusinessRecord{
					initiator: {ID: initiator, SpaceID: "space-test"}, lead: {ID: lead, SpaceID: "space-test"},
				}},
			}}
			now := time.Now().UTC()
			mock.ExpectQuery("SELECT COALESCE\\(business_id::text").WithArgs("requirement-test").WillReturnRows(sqlmock.NewRows([]string{"business_id", "lead_business_id", "extra", "project_id"}).AddRow(initiator, lead, "{}", "project-test"))
			mock.ExpectExec("UPDATE requirements").WithArgs(values.Title, values.Description, values.Priority, values.ProjectID, "", initiator, lead, sqlmock.AnyArg(), pq.Array(values.ClientTypes), values.Complexity, values.RequirementType, pq.Array(values.Sites), now, "actor-test", "requirement-test").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`SELECT business_id FROM "requirement_business"`).WithArgs("requirement-test").WillReturnRows(sqlmock.NewRows([]string{"business_id"}).AddRow(initiator))
			mock.ExpectBegin()
			mock.ExpectExec(`DELETE FROM "requirement_business"`).WithArgs("requirement-test").WillReturnResult(sqlmock.NewResult(0, 1))
			if !clear {
				mock.ExpectExec(`INSERT INTO "requirement_business"`).WithArgs("requirement-test", initiator, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectCommit()
			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE "requirement_business_line"`).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "requirement-test").WillReturnResult(sqlmock.NewResult(0, 2))
			roleArgs := []driver.Value{"requirement-test", initiator, "INITIATOR", sqlmock.AnyArg(), sqlmock.AnyArg(), nil, "requirement-test", lead, "LEAD", sqlmock.AnyArg(), sqlmock.AnyArg(), nil}
			if !clear {
				roleArgs = append(roleArgs, "requirement-test", initiator, "COLLABORATION", sqlmock.AnyArg(), sqlmock.AnyArg(), nil)
			}
			roleArgs = append(roleArgs, nil, sqlmock.AnyArg())
			mock.ExpectExec(`INSERT INTO "requirement_business_line"`).WithArgs(roleArgs...).WillReturnResult(sqlmock.NewResult(0, 2))
			mock.ExpectCommit()
			mock.ExpectExec("UPDATE requirement_participants").WithArgs(now, now, "actor-test", "requirement-test").WillReturnResult(sqlmock.NewResult(0, 0))
			confirmed, err := logic.writeRequirementInfoInTx(ctx, db, "requirement-test", values, now, "actor-test")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(confirmed.CollaborationBusinessIDs, values.CollaborationBusinessIDs) {
				t.Fatalf("confirmation collaborations = %v", confirmed.CollaborationBusinessIDs)
			}
			// Read back through the real snapshot builder, with the database boundary returning the persisted links.
			mock.ExpectQuery("FROM requirements r").WithArgs("requirement-test").WillReturnRows(sqlmock.NewRows([]string{"id", "business_id", "lead_business_id"}).AddRow("requirement-test", initiator, lead))
			rows := sqlmock.NewRows([]string{"id", "name"})
			if !clear {
				rows.AddRow(initiator, "A")
			}
			mock.ExpectQuery("FROM requirement_business rb").WithArgs("requirement-test").WillReturnRows(rows)
			mock.ExpectQuery("FROM requirement_participants rp").WithArgs("requirement-test").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
			reopened, err := review.BuildSourceSnapshot(ctx, db, "requirement-test", nil)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(reopened.EditableFields.CollaborationBusinessIDs, values.CollaborationBusinessIDs) {
				t.Fatalf("reopened collaborations = %v", reopened.EditableFields.CollaborationBusinessIDs)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type reviewConfirmationProjectRepo struct {
	repo.ProjectRepository
	project repo.ProjectRecord
}

func (r *reviewConfirmationProjectRepo) Get(context.Context, string) (repo.ProjectRecord, error) {
	return r.project, nil
}

type reviewConfirmationBusinessRepo struct {
	repo.BusinessRepository
	businesses map[string]repo.BusinessRecord
}

func (r *reviewConfirmationBusinessRepo) Get(_ context.Context, id string) (repo.BusinessRecord, error) {
	business, ok := r.businesses[id]
	if !ok {
		return repo.BusinessRecord{}, repo.ErrBusinessNotFound
	}
	return business, nil
}

func TestUpdateRequirementFromInformationReviewPersistsClassification(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	confirmedAt := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	values := review.RequirementInfoValues{
		Title: "需求标题", Description: "需求描述", Priority: "P1", ProjectID: "project-1",
		IterationID: "", InitiatingBusinessID: "", LeadBusinessID: "business-1",
		ActualProposer: "业务方张三", Sites: []string{"MAIN", "AU"}, ClientTypes: []string{"web", "APP"}, Complexity: "L2",
		RequirementType: "AI/网关/成本中心/内部工具",
	}
	query := `
		UPDATE requirements
		SET title = $1, description = $2, priority = $3, project_id = $4,
		    iteration_id = NULLIF($5, '')::uuid,
		    business_id = NULLIF($6, '')::uuid, lead_business_id = $7,
		    extra = $8::jsonb,
		    info_review_client_types = $9::text[],
		    info_review_complexity = $10,
		    info_review_requirement_type = $11,
		    info_review_sites = COALESCE($12::text[], info_review_sites),
		    updated_at = $13, updated_by = NULLIF($14, '')::uuid
		WHERE id = $15 AND deleted_at IS NULL
	`
	extra := `{"lifecycle":{"actualProposer":"业务方张三"}}`
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		values.Title, values.Description, values.Priority, values.ProjectID,
		values.IterationID, values.InitiatingBusinessID, values.LeadBusinessID,
		extra, pq.Array(values.ClientTypes), values.Complexity,
		values.RequirementType, pq.Array(values.Sites), confirmedAt, "actor-1", "requirement-1",
	).WillReturnResult(sqlmock.NewResult(0, 1))

	if err := updateRequirementFromInformationReview(
		context.Background(), db, "requirement-1", values, extra, confirmedAt, "actor-1",
	); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSanitizeOptionalRequirementInfoValuesClearsInvalidReferences(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	const (
		leadBusinessID         = "11111111-1111-4111-8111-111111111111"
		unauthorizedBusinessID = "22222222-2222-4222-8222-222222222222"
		missingInitiatingID    = "33333333-3333-4333-8333-333333333333"
		missingCollaborationID = "44444444-4444-4444-8444-444444444444"
		missingIterationID     = "55555555-5555-4555-8555-555555555555"
		missingFollowerID      = "66666666-6666-4666-8666-666666666666"
		rolelessFollowerID     = "77777777-7777-4777-8777-777777777777"
	)
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{leadBusinessID},
	})
	logic := &RequirementReviewLogic{ctx: ctx, svcCtx: &svc.ServiceContext{
		DefaultDB: db,
		ProjectRepo: &reviewConfirmationProjectRepo{project: repo.ProjectRecord{
			ID: "project-1", SpaceID: "space-1",
		}},
		BusinessRepo: &reviewConfirmationBusinessRepo{businesses: map[string]repo.BusinessRecord{
			leadBusinessID:         {ID: leadBusinessID, SpaceID: "space-1", IterationMode: "none"},
			unauthorizedBusinessID: {ID: unauthorizedBusinessID, SpaceID: "space-1"},
		}},
	}}
	values := review.RequirementInfoValues{
		LeadBusinessID:           leadBusinessID,
		InitiatingBusinessID:     missingInitiatingID,
		CollaborationBusinessIDs: []string{unauthorizedBusinessID, missingCollaborationID},
		IterationID:              missingIterationID,
		FollowerUserIDs:          []string{missingFollowerID, rolelessFollowerID},
	}
	mock.ExpectQuery(`(?is)select .* from "iterations".*id = \$1.*deleted_at is null`).
		WithArgs(missingIterationID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id::text FROM users WHERE id = $1 AND deleted_at IS NULL")).
		WithArgs(missingFollowerID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id::text FROM users WHERE id = $1 AND deleted_at IS NULL")).
		WithArgs(rolelessFollowerID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(rolelessFollowerID))
	mock.ExpectQuery(`(?is)select role_id from.*requirement_participants.*user_roles`).
		WithArgs("requirement-1", rolelessFollowerID, rolelessFollowerID).
		WillReturnRows(sqlmock.NewRows([]string{"role_id"}))

	got := logic.sanitizeOptionalRequirementInfoValues(ctx, db, "requirement-1", lifecycleRequirementProjectContext{
		ProjectID: "project-1", SpaceID: "space-1",
	}, values)
	if got.InitiatingBusinessID != "" || got.IterationID != "" {
		t.Fatalf("optional scalar references were not cleared: %+v", got)
	}
	if len(got.CollaborationBusinessIDs) != 0 || len(got.FollowerUserIDs) != 0 {
		t.Fatalf("optional list references were not filtered: %+v", got)
	}
	if got.LeadBusinessID != leadBusinessID {
		t.Fatalf("required lead business changed: got %q want %q", got.LeadBusinessID, leadBusinessID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteRequirementInfoInTxStillRejectsInvalidRequiredLeadBusiness(t *testing.T) {
	sqlDB, _, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	logic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{
		DefaultDB: db,
		ProjectRepo: &reviewConfirmationProjectRepo{project: repo.ProjectRecord{
			ID: "project-1", SpaceID: "space-1",
		}},
		BusinessRepo: &reviewConfirmationBusinessRepo{businesses: map[string]repo.BusinessRecord{}},
	}}
	_, err = logic.writeRequirementInfoInTx(context.Background(), db, "requirement-1", review.RequirementInfoValues{
		ProjectID:      "project-1",
		LeadBusinessID: "11111111-1111-4111-8111-111111111111",
	}, time.Now().UTC(), "actor-1")
	typed, ok := review.IsReviewError(err)
	if !ok || typed.HTTPStatus != 400 || typed.Code != "VALIDATION_FAILED" {
		t.Fatalf("invalid required lead business error = %#v, want 400 VALIDATION_FAILED", err)
	}
}
