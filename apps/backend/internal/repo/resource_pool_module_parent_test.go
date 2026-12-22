package repo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
)

func TestBusinessModuleListByBusinessIDs(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	firstBusinessID, secondBusinessID := uuid.New(), uuid.New()
	moduleID, spaceID := uuid.New(), uuid.New()
	now := time.Now().UTC()
	mock.ExpectQuery(`SELECT \* FROM "business_modules" WHERE business_id IN \(\$1,\$2\) AND deleted_at IS NULL ORDER BY business_id ASC, name ASC, id ASC`).
		WithArgs(firstBusinessID.String(), secondBusinessID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "business_id", "name", "description", "status", "version", "deleted_at", "created_at", "updated_at", "updated_by"}).
			AddRow(moduleID.String(), spaceID.String(), secondBusinessID.String(), "支付模块", "", "ACTIVE", 1, nil, now, now, nil))

	modules, err := NewBusinessModuleRepository(db).ListByBusinessIDs(context.Background(), []string{
		firstBusinessID.String(), firstBusinessID.String(), secondBusinessID.String(),
	})
	if err != nil {
		t.Fatalf("ListByBusinessIDs() error = %v", err)
	}
	if len(modules) != 1 || modules[0].BusinessID != secondBusinessID || modules[0].Name != "支付模块" {
		t.Fatalf("ListByBusinessIDs() = %#v, want the module for %s", modules, secondBusinessID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectBusinessModuleForMove(mock sqlmock.Sqlmock, moduleID, spaceID, currentBusinessID uuid.UUID) {
	now := time.Now().UTC()
	mock.ExpectQuery(`SELECT \* FROM "business_modules" WHERE id = \$1 AND deleted_at IS NULL ORDER BY "business_modules"\."id" LIMIT \$2`).
		WithArgs(moduleID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "business_id", "name", "description", "status", "version", "deleted_at", "created_at", "updated_at", "updated_by"}).
			AddRow(moduleID.String(), spaceID.String(), currentBusinessID.String(), "Module", "", "ACTIVE", 1, nil, now, now, nil))
}

func TestBusinessModuleUpdateRejectsParentBusinessWithChildren(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	moduleID, spaceID := uuid.New(), uuid.New()
	currentBusinessID, targetBusinessID := uuid.New(), uuid.New()
	mock.ExpectBegin()
	expectBusinessModuleForMove(mock, moduleID, spaceID, currentBusinessID)
	mock.ExpectQuery(`SELECT b\.id, EXISTS \(SELECT 1 FROM space_business AS sb WHERE sb\.business_id = b\.id AND sb\.space_id = \$1 AND sb\.deleted_at IS NULL\) AS belongs_to_space FROM business AS b WHERE b\.id = \$2 AND b\.deleted_at IS NULL LIMIT \$3`).
		WithArgs(spaceID.String(), targetBusinessID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "belongs_to_space"}).AddRow(targetBusinessID.String(), true))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "business" WHERE parent_id = \$1 AND deleted_at IS NULL`).
		WithArgs(targetBusinessID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectRollback()

	newBusinessID := targetBusinessID.String()
	_, err := NewBusinessModuleRepository(db).Update(context.Background(), moduleID.String(), BusinessModulePatch{BusinessID: &newBusinessID})
	if !errors.Is(err, ErrBusinessModuleParentHasChildren) {
		t.Fatalf("Update() error = %v, want ErrBusinessModuleParentHasChildren", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBusinessModuleUpdateRejectsBusinessFromAnotherSpace(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	moduleID, currentSpaceID := uuid.New(), uuid.New()
	currentBusinessID, targetBusinessID := uuid.New(), uuid.New()
	mock.ExpectBegin()
	expectBusinessModuleForMove(mock, moduleID, currentSpaceID, currentBusinessID)
	mock.ExpectQuery(`SELECT b\.id, EXISTS \(SELECT 1 FROM space_business AS sb WHERE sb\.business_id = b\.id AND sb\.space_id = \$1 AND sb\.deleted_at IS NULL\) AS belongs_to_space FROM business AS b WHERE b\.id = \$2 AND b\.deleted_at IS NULL LIMIT \$3`).
		WithArgs(currentSpaceID.String(), targetBusinessID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "belongs_to_space"}).AddRow(targetBusinessID.String(), false))
	mock.ExpectRollback()

	newBusinessID := targetBusinessID.String()
	_, err := NewBusinessModuleRepository(db).Update(context.Background(), moduleID.String(), BusinessModulePatch{BusinessID: &newBusinessID})
	if err == nil || err.Error() != "business module and target business belong to different spaces" {
		t.Fatalf("Update() error = %v, want target-space mismatch", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBusinessModuleUpdateAllowsMoveToLeafInSameSpace(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	moduleID, spaceID := uuid.New(), uuid.New()
	currentBusinessID, targetBusinessID := uuid.New(), uuid.New()
	mock.ExpectBegin()
	expectBusinessModuleForMove(mock, moduleID, spaceID, currentBusinessID)
	mock.ExpectQuery(`SELECT b\.id, EXISTS \(SELECT 1 FROM space_business AS sb WHERE sb\.business_id = b\.id AND sb\.space_id = \$1 AND sb\.deleted_at IS NULL\) AS belongs_to_space FROM business AS b WHERE b\.id = \$2 AND b\.deleted_at IS NULL LIMIT \$3`).
		WithArgs(spaceID.String(), targetBusinessID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "belongs_to_space"}).AddRow(targetBusinessID.String(), true))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "business" WHERE parent_id = \$1 AND deleted_at IS NULL`).
		WithArgs(targetBusinessID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`DELETE FROM resource_pool_profile_modules rpm WHERE rpm.module_id = \$1 AND NOT EXISTS`).
		WithArgs(moduleID, targetBusinessID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE resource_pool_profiles p SET module_id = \(SELECT rpm.module_id FROM resource_pool_profile_modules rpm`).
		WithArgs(moduleID, moduleID).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE "business_modules" SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT \* FROM "business_modules" WHERE id = \$1 ORDER BY "business_modules"\."id" LIMIT \$2`).
		WithArgs(moduleID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "business_id", "name", "description", "status", "version", "deleted_at", "created_at", "updated_at", "updated_by"}).
			AddRow(moduleID.String(), spaceID.String(), targetBusinessID.String(), "Module", "", "ACTIVE", 2, nil, time.Now().UTC(), time.Now().UTC(), nil))
	mock.ExpectCommit()

	newBusinessID := targetBusinessID.String()
	updated, err := NewBusinessModuleRepository(db).Update(context.Background(), moduleID.String(), BusinessModulePatch{BusinessID: &newBusinessID})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.BusinessID != targetBusinessID {
		t.Fatalf("updated BusinessID = %s, want %s", updated.BusinessID, targetBusinessID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBusinessModuleCheckDeleteCountsOnlyModuleReferences(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	moduleID, spaceID, businessID := uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	mock.ExpectQuery(`SELECT \* FROM "business_modules" WHERE id = \$1 AND business_id = \$2 AND deleted_at IS NULL ORDER BY "business_modules"\."id" LIMIT \$3`).
		WithArgs(moduleID.String(), businessID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "business_id", "name", "description", "status", "version", "deleted_at", "created_at", "updated_at", "updated_by"}).
			AddRow(moduleID.String(), spaceID.String(), businessID.String(), "Module", "", "ACTIVE", 1, nil, now, now, nil))
	mock.ExpectQuery(`SELECT count\(\*\) FROM resource_pool_profile_modules WHERE module_id = \$1`).
		WithArgs(moduleID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	counts, err := NewBusinessModuleRepository(db).CheckDelete(context.Background(), businessID.String(), moduleID.String())
	if err != nil {
		t.Fatalf("CheckDelete() error = %v", err)
	}
	if counts.ChildrenCount != 0 || counts.BusinessReferencesCount != 0 || counts.PersonnelModuleReferencesCount != 0 {
		t.Fatalf("CheckDelete() = %#v, want only direct module references counted", counts)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBusinessModuleDeleteAllowsBusinessReferencesWithoutModuleReferences(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	moduleID, spaceID, businessID := uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "business_modules" WHERE id = \$1 AND deleted_at IS NULL ORDER BY "business_modules"\."id" LIMIT \$2`).
		WithArgs(moduleID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "business_id", "name", "description", "status", "version", "deleted_at", "created_at", "updated_at", "updated_by"}).
			AddRow(moduleID.String(), spaceID.String(), businessID.String(), "Module", "", "ACTIVE", 1, nil, now, now, nil))
	mock.ExpectQuery(`SELECT count\(\*\) FROM resource_pool_profile_modules WHERE module_id = \$1`).
		WithArgs(moduleID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`UPDATE "business_modules" SET .* WHERE id = \$3 AND deleted_at IS NULL`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), moduleID.String()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	_, err := NewBusinessModuleRepository(db).Delete(context.Background(), moduleID.String(), "")
	if err != nil {
		t.Fatalf("Delete() error = %v, want business-level references not to block module deletion", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBusinessModuleDeleteBlocksWhenPersonnelUseModule(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	moduleID, spaceID, businessID := uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "business_modules" WHERE id = \$1 AND deleted_at IS NULL ORDER BY "business_modules"\."id" LIMIT \$2`).
		WithArgs(moduleID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "business_id", "name", "description", "status", "version", "deleted_at", "created_at", "updated_at", "updated_by"}).
			AddRow(moduleID.String(), spaceID.String(), businessID.String(), "Module", "", "ACTIVE", 1, nil, now, now, nil))
	mock.ExpectQuery(`SELECT count\(\*\) FROM resource_pool_profile_modules WHERE module_id = \$1`).
		WithArgs(moduleID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectRollback()

	counts, err := NewBusinessModuleRepository(db).Delete(context.Background(), moduleID.String(), "")
	if !errors.Is(err, ErrBusinessModuleDeleteConflict) {
		t.Fatalf("Delete() error = %v, want ErrBusinessModuleDeleteConflict", err)
	}
	if counts.PersonnelModuleReferencesCount != 2 {
		t.Fatalf("Delete() personnel module references = %d, want 2", counts.PersonnelModuleReferencesCount)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
