package repo

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
)

func TestResourcePoolBusinessOwnerStatesPreserveHistoricalRootWithoutInheriting(t *testing.T) {
	rootA, rootB := uuid.New(), uuid.New()
	businessA, businessB, businessC := uuid.New(), uuid.New(), uuid.New()
	states, err := resourcePoolBusinessOwnerStates(
		map[uuid.UUID]uuid.UUID{rootA: rootA, rootB: rootB, businessA: rootA, businessB: rootB, businessC: rootA},
		[]uuid.UUID{rootA},
		nil,
		false,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("resourcePoolBusinessOwnerStates() error = %v", err)
	}
	if !states[rootA] || states[rootB] || states[businessA] || states[businessB] || states[businessC] || len(states) != 5 {
		t.Fatalf("owner states = %#v, want root A true and root B false", states)
	}
}

func TestResourcePoolBusinessOwnerStatesAcceptTopLevelBusinessIDs(t *testing.T) {
	rootA, rootB := uuid.New(), uuid.New()
	businessA, businessB, businessC := uuid.New(), uuid.New(), uuid.New()
	states, err := resourcePoolBusinessOwnerStates(
		map[uuid.UUID]uuid.UUID{rootA: rootA, rootB: rootB, businessA: rootA, businessB: rootA, businessC: rootB},
		nil,
		[]uuid.UUID{rootA},
		true,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("resourcePoolBusinessOwnerStates() error = %v", err)
	}
	if !states[rootA] || states[rootB] || states[businessA] || states[businessB] || states[businessC] || len(states) != 5 {
		t.Fatalf("owner states = %#v, want root A true and root B false", states)
	}
}

func TestResourcePoolBusinessOwnerStatesRejectUnassignedTopLevelBusinessID(t *testing.T) {
	rootA, unassignedRoot := uuid.New(), uuid.New()
	businessA := uuid.New()
	_, err := resourcePoolBusinessOwnerStates(
		map[uuid.UUID]uuid.UUID{businessA: rootA},
		nil,
		[]uuid.UUID{unassignedRoot},
		true,
		nil,
		nil,
	)
	if err != ErrResourcePoolOwnerBusinessMismatch {
		t.Fatalf("resourcePoolBusinessOwnerStates() error = %v, want %v", err, ErrResourcePoolOwnerBusinessMismatch)
	}
}

func TestResourcePoolOwnerStatesKeepParentAndChildIndependent(t *testing.T) {
	root, child, sibling := uuid.New(), uuid.New(), uuid.New()
	allowed := map[uuid.UUID]uuid.UUID{root: root, child: root, sibling: root}
	states, err := resourcePoolBusinessOwnerStates(allowed, []uuid.UUID{root}, []uuid.UUID{child}, true, nil, nil)
	if err != nil || states[root] || !states[child] || states[sibling] {
		t.Fatalf("child-only selection = %v, %v", states, err)
	}
	states, err = resourcePoolBusinessOwnerStates(allowed, []uuid.UUID{root, child}, nil, false, nil, nil)
	if err != nil || !states[root] || !states[child] || states[sibling] {
		t.Fatalf("retained parent and child = %v, %v", states, err)
	}
	states, err = resourcePoolBusinessOwnerStates(map[uuid.UUID]uuid.UUID{root: root, sibling: root}, []uuid.UUID{root, child}, nil, false, nil, nil)
	if err != nil || !states[root] || states[child] {
		t.Fatalf("removed child should not remove historical parent: %v, %v", states, err)
	}
}

func TestResourcePoolResolveBusinessRootsWalksAllParents(t *testing.T) {
	root, middle, leaf, siblingLeaf := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	nilParent := (*uuid.UUID)(nil)
	parentsBySource := map[uuid.UUID]map[uuid.UUID]*uuid.UUID{
		leaf: {
			leaf:   &middle,
			middle: &root,
			root:   nilParent,
		},
		siblingLeaf: {
			siblingLeaf: &root,
			root:        nilParent,
		},
		root: {root: nilParent},
	}

	got := resourcePoolResolveBusinessRoots([]uuid.UUID{leaf, siblingLeaf, root}, parentsBySource)
	if got[leaf] != root || got[siblingLeaf] != root || got[root] != root {
		t.Fatalf("resolved roots = %#v, want all business lines mapped to root %s", got, root)
	}
}

func TestResourcePoolPeopleEditorPersistsOwnerByFirstLevelBusinessLine(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	userID, businessA, businessB, middleA, middleB, rootA, rootB, editorID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	profileColumns := []string{"user_id", "lark_user_id", "lark_tenant_id", "in_sync_scope", "employment_status", "is_owner", "module_id", "version", "last_seen_sync_id", "created_at", "updated_at", "updated_by"}
	profileRow := func(owner bool, version int64) *sqlmock.Rows {
		return sqlmock.NewRows(profileColumns).AddRow(userID.String(), nil, nil, true, "ACTIVE", owner, nil, version, nil, now, now, nil)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "resource_pool_profiles" WHERE user_id = $1 ORDER BY "resource_pool_profiles"."user_id" LIMIT $2 FOR UPDATE`)).
		WithArgs(userID.String(), 1).
		WillReturnRows(profileRow(false, 2))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT business_id FROM resource_pool_businesses WHERE user_id = $1 ORDER BY created_at ASC, business_id ASC`)).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"business_id"}).AddRow(businessA.String()).AddRow(businessB.String()))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT business_id FROM resource_pool_business_owners WHERE user_id = $1 ORDER BY business_id ASC`)).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"business_id"}).AddRow(rootA.String()))
	mock.ExpectQuery(`(?s)WITH RECURSIVE business_ancestors AS \(.*FROM business_ancestors`).
		WithArgs(businessA.String(), businessB.String()).
		WillReturnRows(sqlmock.NewRows([]string{"source_business_id", "ancestor_business_id", "parent_id"}).
			AddRow(businessA.String(), businessA.String(), middleA.String()).
			AddRow(businessA.String(), middleA.String(), rootA.String()).
			AddRow(businessA.String(), rootA.String(), nil).
			AddRow(businessB.String(), businessB.String(), middleB.String()).
			AddRow(businessB.String(), middleB.String(), rootB.String()).
			AddRow(businessB.String(), rootB.String(), nil))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM "resource_pool_business_owners" WHERE user_id = $1`)).
		WithArgs(userID.String()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO "resource_pool_business_owners" ("user_id","business_id","created_at","updated_at","updated_by") VALUES ($1,$2,$3,$4,$5)`)).
		WithArgs(userID.String(), rootB.String(), sqlmock.AnyArg(), sqlmock.AnyArg(), editorID.String()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(`UPDATE "resource_pool_profiles" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "resource_pool_profiles" WHERE user_id = $1 ORDER BY "resource_pool_profiles"."user_id" LIMIT $2`)).
		WithArgs(userID.String(), 1).
		WillReturnRows(profileRow(true, 3))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT module_id FROM resource_pool_profile_modules WHERE user_id = $1 ORDER BY position ASC, module_id ASC`)).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"module_id"}))
	mock.ExpectCommit()

	profile, err := NewResourcePoolPeopleEditorRepository(db).UpdatePerson(context.Background(), userID, 2, ResourcePoolPeopleEditorPatch{
		OwnerBusinessIDsSet: true,
		OwnerBusinessIDs:    []uuid.UUID{rootB},
		UpdatedBy:           &editorID,
	})
	if err != nil {
		t.Fatalf("UpdatePerson() error = %v", err)
	}
	if !profile.IsOwner {
		t.Fatal("profile IsOwner = false, want true when a business line is owned")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResourcePoolPeopleEditorRejectsOwnerForUnassignedTopLevelBusinessLine(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	userID, boundBusinessID, boundRootID, unboundRootID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "resource_pool_profiles" WHERE user_id = $1 ORDER BY "resource_pool_profiles"."user_id" LIMIT $2 FOR UPDATE`)).
		WithArgs(userID.String(), 1).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "is_owner", "version", "created_at", "updated_at"}).AddRow(userID.String(), false, int64(1), now, now))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT business_id FROM resource_pool_businesses WHERE user_id = $1 ORDER BY created_at ASC, business_id ASC`)).
		WithArgs(userID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"business_id"}).AddRow(boundBusinessID.String()))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT business_id FROM resource_pool_business_owners WHERE user_id = $1 ORDER BY business_id ASC`)).
		WithArgs(userID.String()).WillReturnRows(sqlmock.NewRows([]string{"business_id"}))
	mock.ExpectQuery(`(?s)WITH RECURSIVE business_ancestors AS \(.*FROM business_ancestors`).
		WithArgs(boundBusinessID.String()).
		WillReturnRows(sqlmock.NewRows([]string{"source_business_id", "ancestor_business_id", "parent_id"}).AddRow(boundBusinessID.String(), boundBusinessID.String(), boundRootID.String()).AddRow(boundBusinessID.String(), boundRootID.String(), nil))
	mock.ExpectRollback()

	_, err := NewResourcePoolPeopleEditorRepository(db).UpdatePerson(context.Background(), userID, 1, ResourcePoolPeopleEditorPatch{
		OwnerBusinessIDsSet: true,
		OwnerBusinessIDs:    []uuid.UUID{unboundRootID},
	})
	if err != ErrResourcePoolOwnerBusinessMismatch {
		t.Fatalf("UpdatePerson() error = %v, want %v", err, ErrResourcePoolOwnerBusinessMismatch)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResourcePoolOwnerBooleanCoversEveryAssignedBusinessLine(t *testing.T) {
	root, child := uuid.New(), uuid.New()
	allowed := map[uuid.UUID]uuid.UUID{root: root, child: root}
	yes := true
	states, err := resourcePoolBusinessOwnerStates(allowed, []uuid.UUID{root}, nil, false, &yes, []uuid.UUID{root, child})
	if err != nil || !states[root] || !states[child] {
		t.Fatalf("yes = %v, %v; want both assigned lines", states, err)
	}
	no := false
	states, err = resourcePoolBusinessOwnerStates(allowed, []uuid.UUID{root, child}, nil, false, &no, []uuid.UUID{root, child})
	if err != nil || states[root] || states[child] {
		t.Fatalf("no = %v, %v; want every owner row cleared", states, err)
	}
	states, err = resourcePoolBusinessOwnerStates(allowed, nil, nil, false, &yes, []uuid.UUID{child})
	if err != nil || states[root] || !states[child] {
		t.Fatalf("assigned child = %v, %v; want the parent left unset", states, err)
	}
	states, err = resourcePoolBusinessOwnerStates(allowed, nil, nil, false, &yes, nil)
	if err != nil || states[root] || states[child] {
		t.Fatalf("no assignment = %v, %v; want no owner rows", states, err)
	}
}

func TestResourcePoolOwnerFlagFollowsFullSetAndLeavesPartialUntouched(t *testing.T) {
	root, child := uuid.New(), uuid.New()
	yes := resourcePoolOwnerFlagForBusinessReplacement(
		[]resourcePoolBusinessIDRow{{BusinessID: root}, {BusinessID: child}},
		[]uuid.UUID{root, child},
	)
	if yes == nil || !*yes {
		t.Fatalf("full set = %v, want yes", yes)
	}
	no := resourcePoolOwnerFlagForBusinessReplacement(
		[]resourcePoolBusinessIDRow{{BusinessID: root}},
		nil,
	)
	if no == nil || *no {
		t.Fatalf("empty set = %v, want no", no)
	}
	partial := resourcePoolOwnerFlagForBusinessReplacement(
		[]resourcePoolBusinessIDRow{{BusinessID: root}, {BusinessID: child}},
		[]uuid.UUID{root},
	)
	if partial != nil {
		t.Fatalf("partial set = %v, want nil so the historical rows stay", partial)
	}
	empty := resourcePoolOwnerFlagForBusinessReplacement(nil, []uuid.UUID{root})
	if empty == nil || *empty {
		t.Fatalf("no businesses = %v, want no", empty)
	}
}
