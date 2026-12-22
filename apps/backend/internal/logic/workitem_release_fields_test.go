package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type releaseFieldsWorkItemStore struct {
	model.WorkItemsModel
	row *model.WorkItems
}

func (s releaseFieldsWorkItemStore) FindOne(context.Context, string) (*model.WorkItems, error) {
	return s.row, nil
}

func TestReleaseFieldsListResponse(t *testing.T) {
	service := NewWorkItemService(context.Background(), &svc.ServiceContext{})
	for _, tag := range []sql.NullString{{String: "SERVER", Valid: true}, {}} {
		item, err := service.toListItem(&model.WorkItems{Id: "work-1", WorkItemType: "bug", ReleaseTag: tag}, nil)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(item)
		var result map[string]any
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		actual, exists := result["releaseTag"]
		if !exists {
			t.Fatalf("releaseTag missing from list response: %s", body)
		}
		if tag.Valid && actual != tag.String {
			t.Fatalf("releaseTag=%v", actual)
		}
		if !tag.Valid && actual != nil {
			t.Fatalf("unset releaseTag=%v", actual)
		}
	}
}

func TestReleaseFieldsVersionedPatchPersistsTag(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	orm, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	version := time.Now().UTC()
	versionText := version.Format(time.RFC3339Nano)
	row := &model.WorkItems{Id: "work-1", WorkItemType: "requirement", UpdatedAt: version}
	stop := errors.New("stop after checking persistence query")
	mock.ExpectExec(`UPDATE "work_items" SET .*"release_tag"=\$[0-9]+.*WHERE .*updated_at`).WithArgs(nil, nil, "", nil, "", nil, nil, "SERVER", nil, nil, "", "", sqlmock.AnyArg(), nil, "work-1", version).WillReturnError(stop)
	service := NewWorkItemService(context.Background(), &svc.ServiceContext{
		DefaultDB:   orm,
		ModelStores: svc.ModelStores{WorkItemsModel: releaseFieldsWorkItemStore{row: row}},
	})
	service.enforceMutationGuards = true
	_, err = service.patchRow("work-1", &types.PatchWorkItemRequest{
		ReleaseTag: types.NullableString{Set: true, Value: "SERVER"}, ExpectedUpdatedAt: &versionText,
	})
	if !errors.Is(err, stop) {
		t.Fatalf("expected persistence query containing release_tag, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestProductionReleaseNodeAlias(t *testing.T) {
	if !isReleaseNodeTitle("生产发布") {
		t.Fatal("生产发布 must use release tag recommendation and date aggregation")
	}
}

func TestReleaseFieldsRequestContract(t *testing.T) {
	var req types.PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"release_tag":"APP","planned_end_at":"2026-09-25"}`), &req); err != nil {
		t.Fatal(err)
	}
	if !req.ReleaseTag.Set || req.ReleaseTag.Value != "APP" || req.PlannedEndAt.Value != "2026-09-25" {
		t.Fatalf("invalid contract: %+v", req)
	}
	if err := json.Unmarshal([]byte(`{"release_tag":null,"planned_end_at":null}`), &req); err != nil {
		t.Fatal(err)
	}
	if !req.ReleaseTag.Null || !req.PlannedEndAt.Null {
		t.Fatal("explicit null must clear release fields")
	}
}
