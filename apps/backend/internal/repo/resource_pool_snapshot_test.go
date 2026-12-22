package repo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
)

func TestApplySnapshotCountsOnlyNewlyDepartedProfiles(t *testing.T) {
	profiles, mock, _, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	activeID, inactiveID := uuid.New(), uuid.New()
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}).
		AddRow(activeID, "active-lark", "tenant", true, "ACTIVE", false, nil, 1, nil, now, now, nil).
		AddRow(inactiveID, "inactive-lark", "tenant", false, "INACTIVE", false, nil, 2, nil, now, now, nil)

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles"`).WillReturnRows(rows)
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET .* WHERE user_id = \$\d+`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO request_events`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "/internal/v1/resource-pool/people/"+activeID.String()+"/snapshot").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	added, removed, err := profiles.ApplySnapshot(context.Background(), uuid.New(), nil)
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if added != 0 || removed != 1 {
		t.Fatalf("ApplySnapshot counts added=%d removed=%d, want added=0 removed=1", added, removed)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySnapshotQueuesInactivePersonAndRollsBackIfItCannot(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "commit"
		if fail {
			name = "rollback"
		}
		t.Run(name, func(t *testing.T) {
			profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
			defer cleanup()
			syncID := uuid.New()
			cols := []string{"user_id", "in_sync_scope", "employment_status", "version", "updated_by"}
			active := func() *sqlmock.Rows {
				return sqlmock.NewRows(cols).AddRow(userID, true, "ACTIVE", 4, userID)
			}
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles"`).WillReturnRows(active())
			mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id`).WillReturnRows(active())
			mock.ExpectExec(`UPDATE "resource_pool_profiles" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
			queue := mock.ExpectExec(`INSERT INTO request_events`).WithArgs(sqlmock.AnyArg(), syncID.String(),
				sqlmock.AnyArg(), "/internal/v1/resource-pool/people/"+userID.String()+"/snapshot")
			if fail {
				queue.WillReturnError(errors.New("queue unavailable"))
				mock.ExpectRollback()
			} else {
				queue.WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			}
			_, _, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{
				{UserID: userID, EmploymentStatus: "INACTIVE"},
			})
			if (err != nil) != fail {
				t.Fatalf("snapshot error = %v; want failure = %v", err, fail)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestApplySnapshotDefaultsBusinessLinesFromUserGroupMappings(t *testing.T) {
	profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	syncID := uuid.New()
	spaceID, businessID := uuid.New(), uuid.New()
	profileColumns := []string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles"`).
		WillReturnRows(sqlmock.NewRows(profileColumns))
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 .*ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID, 1).
		WillReturnRows(sqlmock.NewRows(profileColumns))
	mock.ExpectExec(`INSERT INTO "resource_pool_profiles"`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT DISTINCT ug\.space_id, bugp\.business_id FROM user_group_members AS ugm JOIN user_groups AS ug.*JOIN business_user_group_permissions AS bugp.*JOIN space_business AS sb.*JOIN business AS b.*WHERE ugm\.user_id = \$1`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"space_id", "business_id"}).AddRow(spaceID, businessID))
	mock.ExpectQuery(`SELECT DISTINCT "space_id" FROM "resource_pool_businesses" WHERE user_id = \$1`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}))
	mock.ExpectExec(`INSERT INTO "resource_pool_businesses"`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO request_events`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	added, removed, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{{
		UserID: userID, LarkUserID: "lark-user-1", LarkTenantID: "tenant-1", EmploymentStatus: "ACTIVE",
	}})
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if added != 1 || removed != 0 {
		t.Fatalf("ApplySnapshot counts added=%d removed=%d, want added=1 removed=0", added, removed)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySnapshotExcludesConfiguredSpacesFromDefaultBusinessBindings(t *testing.T) {
	profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	syncID := uuid.New()
	excludedSpaceID := uuid.New()
	profileColumns := []string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*resource_pool_profiles.*`).
		WillReturnRows(sqlmock.NewRows(profileColumns))
	mock.ExpectQuery(`SELECT .*resource_pool_profiles.*WHERE user_id = [$]1 .*LIMIT [$]2`).
		WithArgs(userID, 1).
		WillReturnRows(sqlmock.NewRows(profileColumns))
	mock.ExpectExec(`INSERT INTO "resource_pool_profiles"`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT DISTINCT ug[.]space_id, bugp[.]business_id FROM user_group_members AS ugm JOIN user_groups AS ug.*JOIN business_user_group_permissions AS bugp.*JOIN space_business AS sb.*JOIN business AS b.*WHERE .*ugm[.]user_id = [$]1.*AND ug[.]space_id NOT IN [(][$]2[)]`).
		WithArgs(userID, excludedSpaceID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"space_id", "business_id"}))
	mock.ExpectExec(`INSERT INTO request_events`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	_, _, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{{
		UserID: userID, LarkUserID: "lark-user-1", LarkTenantID: "tenant-1", EmploymentStatus: "ACTIVE",
	}}, excludedSpaceID.String())
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySnapshotPreservesExistingBusinessAssignments(t *testing.T) {
	profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	syncID := uuid.New()
	spaceID, inferredBusinessID := uuid.New(), uuid.New()
	now := time.Now().UTC()
	profileColumns := []string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}
	profile := sqlmock.NewRows(profileColumns).
		AddRow(userID, "lark-user-1", "tenant-1", true, "ACTIVE", false, nil, 1, nil, now, now, nil)

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles"`).WillReturnRows(profile)
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 .*ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID, 1).
		WillReturnRows(sqlmock.NewRows(profileColumns).
			AddRow(userID, "lark-user-1", "tenant-1", true, "ACTIVE", false, nil, 1, nil, now, now, nil))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET .* WHERE user_id = \$\d+`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT DISTINCT ug\.space_id, bugp\.business_id FROM user_group_members AS ugm JOIN user_groups AS ug.*JOIN business_user_group_permissions AS bugp.*JOIN space_business AS sb.*JOIN business AS b.*WHERE ugm\.user_id = \$1`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"space_id", "business_id"}).AddRow(spaceID, inferredBusinessID))
	mock.ExpectQuery(`SELECT DISTINCT "space_id" FROM "resource_pool_businesses" WHERE user_id = \$1`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow(spaceID))
	mock.ExpectCommit()

	_, _, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{{
		UserID: userID, LarkUserID: "lark-user-1", LarkTenantID: "tenant-1", EmploymentStatus: "ACTIVE",
	}})
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySnapshotPreservesExplicitlyClearedBusinessLines(t *testing.T) {
	profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	syncID := uuid.New()
	actorID := uuid.New()
	now := time.Now().UTC()
	profileColumns := []string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles"`).
		WillReturnRows(sqlmock.NewRows(profileColumns).
			AddRow(userID, "lark-user-1", "tenant-1", true, "ACTIVE", false, nil, 2, nil, now, now, actorID))
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 .*ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
		WithArgs(userID, 1).
		WillReturnRows(sqlmock.NewRows(profileColumns).
			AddRow(userID, "lark-user-1", "tenant-1", true, "ACTIVE", false, nil, 2, nil, now, now, actorID))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET .* WHERE user_id = \$\d+`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	_, _, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{{
		UserID: userID, LarkUserID: "lark-user-1", LarkTenantID: "tenant-1", EmploymentStatus: "ACTIVE",
	}})
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySnapshotInitializesOwnerMarkerForNewProfile(t *testing.T) {
	profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	syncID := uuid.New()
	profileColumns := []string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "resource_pool_profiles"`).
		WillReturnRows(sqlmock.NewRows(profileColumns))
	mock.ExpectQuery(`SELECT .* FROM "resource_pool_profiles" WHERE user_id = .*ORDER BY "resource_pool_profiles"."user_id" LIMIT .*`).
		WithArgs(userID, 1).
		WillReturnRows(sqlmock.NewRows(profileColumns))
	mock.ExpectExec(`INSERT INTO "resource_pool_profiles" \(.*lark_open_id.*\)`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), true, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT DISTINCT ug.*space_id, bugp.*business_id FROM user_group_members AS ugm JOIN user_groups AS ug.*JOIN business_user_group_permissions AS bugp.*JOIN space_business AS sb.*JOIN business AS b.*WHERE ugm.*user_id = .*`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"space_id", "business_id"}))
	mock.ExpectExec(`INSERT INTO request_events`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	added, removed, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{{
		UserID: userID, LarkUserID: "lark-owner", LarkTenantID: "tenant-1", EmploymentStatus: "ACTIVE", IsOwner: true,
	}})
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if added != 1 || removed != 0 {
		t.Fatalf("ApplySnapshot counts added=%d removed=%d, want added=1 removed=0", added, removed)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySnapshotBackfillsOwnerMarkerForUneditedProfile(t *testing.T) {
	profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	syncID := uuid.New()
	now := time.Now().UTC()
	profileColumns := []string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}
	profile := sqlmock.NewRows(profileColumns).
		AddRow(userID, "lark-owner", "tenant-1", true, "ACTIVE", false, nil, 1, nil, now, now, nil)

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "resource_pool_profiles"`).WillReturnRows(profile)
	mock.ExpectQuery(`SELECT .* FROM "resource_pool_profiles" WHERE user_id = .*ORDER BY "resource_pool_profiles"."user_id" LIMIT .*`).
		WithArgs(userID, 1).
		WillReturnRows(sqlmock.NewRows(profileColumns).
			AddRow(userID, "lark-owner", "tenant-1", true, "ACTIVE", false, nil, 1, nil, now, now, nil))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET .* WHERE user_id = .*`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), true, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT DISTINCT ug.*space_id, bugp.*business_id FROM user_group_members AS ugm JOIN user_groups AS ug.*JOIN business_user_group_permissions AS bugp.*JOIN space_business AS sb.*JOIN business AS b.*WHERE ugm.*user_id = .*`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"space_id", "business_id"}))
	mock.ExpectCommit()

	_, _, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{{
		UserID: userID, LarkUserID: "lark-owner", LarkTenantID: "tenant-1", EmploymentStatus: "ACTIVE", IsOwner: true,
	}})
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySnapshotPreservesManuallyClearedOwnerMarker(t *testing.T) {
	profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	syncID := uuid.New()
	actorID := uuid.New()
	now := time.Now().UTC()
	profileColumns := []string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}
	profile := sqlmock.NewRows(profileColumns).
		AddRow(userID, "lark-owner", "tenant-1", true, "ACTIVE", false, nil, 2, nil, now, now, actorID)

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "resource_pool_profiles"`).WillReturnRows(profile)
	mock.ExpectQuery(`SELECT .* FROM "resource_pool_profiles" WHERE user_id = .*ORDER BY "resource_pool_profiles"."user_id" LIMIT .*`).
		WithArgs(userID, 1).
		WillReturnRows(sqlmock.NewRows(profileColumns).
			AddRow(userID, "lark-owner", "tenant-1", true, "ACTIVE", false, nil, 2, nil, now, now, actorID))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET .* WHERE user_id = .*`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	_, _, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{{
		UserID: userID, LarkUserID: "lark-owner", LarkTenantID: "tenant-1", EmploymentStatus: "ACTIVE", IsOwner: true,
	}})
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySnapshotKeepsLarkOpenIDOnExistingProfile(t *testing.T) {
	profiles, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()

	syncID := uuid.New()
	actorID := uuid.New()
	now := time.Now().UTC()
	profileColumns := []string{
		"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status",
		"is_owner", "module_id",
		"version", "last_seen_sync_id", "created_at", "updated_at", "updated_by",
	}
	profile := sqlmock.NewRows(profileColumns).
		AddRow(userID, "Miquel-codrive-FE-RDJ", "tenant-1", true, "ACTIVE", false, nil, 2, nil, now, now, actorID)

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "resource_pool_profiles"`).WillReturnRows(profile)
	mock.ExpectQuery(`SELECT .* FROM "resource_pool_profiles" WHERE user_id = .*ORDER BY "resource_pool_profiles"."user_id" LIMIT .*`).
		WithArgs(userID, 1).
		WillReturnRows(sqlmock.NewRows(profileColumns).
			AddRow(userID, "Miquel-codrive-FE-RDJ", "tenant-1", true, "ACTIVE", false, nil, 2, nil, now, now, actorID))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET .*lark_open_id.* WHERE user_id = .*`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	_, _, err := profiles.ApplySnapshot(context.Background(), syncID, []ResourcePoolSnapshotEntry{{
		UserID: userID, LarkUserID: "Miquel-codrive-FE-RDJ", LarkOpenID: "ou_86251557e262a63e02d8561fc1121a88", LarkTenantID: "tenant-1", EmploymentStatus: "ACTIVE",
	}})
	if err != nil {
		t.Fatalf("ApplySnapshot returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
