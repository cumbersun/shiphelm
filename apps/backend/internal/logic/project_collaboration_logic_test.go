package logic

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestCollaborationOwnerGroupsAreBusinessScoped(t *testing.T) {
	pd, fe, qc := "PD", "FE", "QC"
	people := []repo.ResourcePoolPerson{
		{UserID: "owner-a", Role: &pd, IsOwner: true, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: "a", IsOwner: true}}},
		{UserID: "owner-b", Role: &fe, IsOwner: true, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: "b", IsOwner: true}}},
		{UserID: "not-owner", Role: &pd, Businesses: []repo.ResourcePoolBusinessRef{{ID: "a"}}, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: "a", IsOwner: false}}},
		{UserID: "qc", Role: &qc, Businesses: []repo.ResourcePoolBusinessRef{{ID: "a"}}},
	}
	roles := collaborationOwnerGroups("a", people)
	if len(roles) != 2 || roles[0].RoleKey != "PD" || len(roles[0].Users) != 1 || roles[0].Users[0] != "owner-a" || roles[1].RoleKey != "QC" || !reflect.DeepEqual(roles[1].Users, []string{"qc"}) {
		t.Fatalf("unexpected groups: %#v", roles)
	}
}

func TestCollaborationCandidatesMatchBusinessAndRole(t *testing.T) {
	pd, fe := "PD", "FE"
	people := []repo.ResourcePoolPerson{
		{UserID: "a-pd", Role: &pd, Businesses: []repo.ResourcePoolBusinessRef{{ID: "a"}}},
		{UserID: "a-fe", Role: &fe, Businesses: []repo.ResourcePoolBusinessRef{{ID: "a"}}},
		{UserID: "a-parent-owner", Role: &pd, Businesses: []repo.ResourcePoolBusinessRef{{ID: "child"}}, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: "a", IsOwner: true}}},
		{UserID: "a-not-owner", Role: &pd, Businesses: []repo.ResourcePoolBusinessRef{{ID: "child"}}, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: "a", IsOwner: false}}},
		{UserID: "b-pd", Role: &pd, Businesses: []repo.ResourcePoolBusinessRef{{ID: "b"}}},
	}
	got := []string{}
	for _, person := range people {
		if collaborationCandidateMatches("a", "PD", person) {
			got = append(got, person.UserID)
		}
	}
	if !reflect.DeepEqual(got, []string{"a-pd", "a-parent-owner"}) {
		t.Fatalf("candidates = %v", got)
	}
}

func TestProjectCollaborationSidebarSyncPreservesRoles(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`CREATE TABLE projects (id TEXT PRIMARY KEY, business_id TEXT, lead_business_id TEXT, deleted_at DATETIME)`,
		`CREATE TABLE business (id TEXT PRIMARY KEY, name TEXT)`,
		`CREATE TABLE project_business (project_id TEXT NOT NULL, business_id TEXT NOT NULL, created_at DATETIME NOT NULL, PRIMARY KEY(project_id,business_id))`,
		`CREATE TABLE project_collaboration_businesses (project_id TEXT NOT NULL, business_id TEXT NOT NULL, business_name_snapshot TEXT NOT NULL, roles TEXT NOT NULL, created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL, PRIMARY KEY(project_id,business_id))`,
		`INSERT INTO projects VALUES ('p', 'source', 'lead', NULL)`,
		`INSERT INTO business VALUES ('keep', 'Kept'), ('remove', 'Removed'), ('new', 'New')`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	store := repo.NewProjectCollaborationRepository(db)
	if err := store.AddLinkedBusiness(ctx, "p", "keep", []repo.CollaborationRole{{RoleKey: "BE", Users: []string{"custom-owner"}}}, "Kept"); err != nil {
		t.Fatal(err)
	}
	if err := store.AddLinkedBusiness(ctx, "p", "remove", nil, "Removed"); err != nil {
		t.Fatal(err)
	}
	logic := NewLifecycleAPILogic(ctx, &svc.ServiceContext{DefaultDB: db})
	err = logic.withProjectCollaborationWrite("p", func(tx *gorm.DB, _ repo.ProjectRecord) error {
		return logic.syncProjectCollaborationLinks(tx, "p", []string{"source", "lead", "keep", "new"}, []string{"keep", "new"})
	})
	if err != nil {
		t.Fatal(err)
	}
	links, err := repo.NewBusinessLinkRepository(db).GetProjectBusinessIDs(ctx, "p")
	sort.Strings(links)
	if err != nil || !reflect.DeepEqual(links, []string{"keep", "lead", "new", "source"}) {
		t.Fatalf("sidebar links: %v, %v", links, err)
	}
	var rows []struct{ BusinessID, Roles string }
	if err := db.Table("project_collaboration_businesses").Where("project_id = ?", "p").Order("business_id").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].BusinessID != "keep" || rows[0].Roles != `[{"roleKey":"BE","users":["custom-owner"]}]` || rows[1].BusinessID != "new" {
		t.Fatalf("member rows: %+v", rows)
	}
}

func TestCanonicalCollaborationRoleKeyMergesRetiredResourcePoolRoles(t *testing.T) {
	got, err := canonicalCollaborationRoleKey("ANDROID")
	if err != nil || got != "APP" {
		t.Fatalf("ANDROID = %q, %v; want APP", got, err)
	}
	got, err = canonicalCollaborationRoleKey(" DEV ")
	if err != nil || got != "BE" {
		t.Fatalf("DEV = %q, %v; want BE", got, err)
	}
	if _, err := canonicalCollaborationRoleKey("NOPE"); err == nil {
		t.Fatal("unknown role should be rejected")
	}
}

func TestCollaborationTopLevelUsesChildCandidatesAndOwnerFallback(t *testing.T) {
	pmo, qc := "PMO", "QC"
	copyLine := repo.ResourcePoolBusinessRef{ID: "copy", TopLevelID: "tools"}
	quantLine := repo.ResourcePoolBusinessRef{ID: "quant", TopLevelID: "tools"}
	childOwner := copyLine
	childOwner.IsOwner = true
	people := []repo.ResourcePoolPerson{
		{UserID: "coordinator", Role: &pmo, Businesses: []repo.ResourcePoolBusinessRef{copyLine, quantLine}},
		{UserID: "tester", Role: &qc, Businesses: []repo.ResourcePoolBusinessRef{copyLine, quantLine}, OwnerBusinesses: []repo.ResourcePoolBusinessRef{childOwner}},
		{UserID: "other-owner", Role: &qc, Businesses: []repo.ResourcePoolBusinessRef{quantLine}, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: "social", TopLevelID: "social", IsOwner: true}}},
	}
	want := []repo.CollaborationRole{{RoleKey: "PMO", Users: []string{"coordinator"}}, {RoleKey: "QC", Users: []string{"tester"}}}
	if got := collaborationOwnerGroups("tools", people); !reflect.DeepEqual(got, want) {
		t.Fatalf("parent defaults = %+v", got)
	}
	if got := collaborationPeopleForBusiness("tools", people); len(got) != 3 {
		t.Fatalf("parent candidates = %+v", got)
	}
	if collaborationCandidateMatches("copy", "QC", people[2]) || collaborationCandidateMatches("tools", "QC", people[0]) {
		t.Fatal("candidate crossed business or role")
	}
	people = append(people, repo.ResourcePoolPerson{UserID: "lead", Role: &qc, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: "tools", IsOwner: true}}})
	want[1].Users = []string{"lead"}
	if got := collaborationOwnerGroups("tools", people); !reflect.DeepEqual(got, want) {
		t.Fatalf("parent owner priority = %+v", got)
	}
}

func TestCollaborationOwnerFallbackSelectsOneByCoverage(t *testing.T) {
	role := "QC"
	owner := func(id string, lines ...string) repo.ResourcePoolPerson {
		p := repo.ResourcePoolPerson{UserID: id, Role: &role}
		for _, line := range lines {
			p.OwnerBusinesses = append(p.OwnerBusinesses, repo.ResourcePoolBusinessRef{ID: line, TopLevelID: "tools", IsOwner: true})
		}
		return p
	}
	people := []repo.ResourcePoolPerson{owner("z", "a", "b"), owner("c", "a"), owner("b", "a", "b")}
	got := collaborationOwnerGroups("tools", people)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Users, []string{"b"}) {
		t.Fatalf("want one stable most-covering owner, got %+v", got)
	}
}

func TestCollaborationCrossLineAndInheritedOwners(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"CREATE TABLE business (id text, parent_id text, status text, deleted_at text)",
		"CREATE TABLE resource_pool_business_owners (user_id text, business_id text)",
		"INSERT INTO business VALUES ('tools',NULL,'ACTIVE',NULL), ('copy','tools','ACTIVE',NULL), ('quant','tools','ACTIVE',NULL), ('old','tools','DISABLED',NULL)",
		"INSERT INTO resource_pool_business_owners VALUES ('lead','tools'),('shared','copy'),('shared','quant'),('one','copy'),('one','old')",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	role := "QC"
	people := []repo.ResourcePoolPerson{{UserID: "lead", Role: &role}, {UserID: "one", Role: &role}, {UserID: "shared", Role: &role, Businesses: []repo.ResourcePoolBusinessRef{{ID: "other"}}}}
	people = append(people, repo.ResourcePoolPerson{UserID: "inactive-member", Role: &role, Businesses: []repo.ResourcePoolBusinessRef{{ID: "old", TopLevelID: "tools"}}})
	if err := loadCollaborationOwnerBindings(db, people); err != nil {
		t.Fatal(err)
	}
	if collaborationCandidateMatches("tools", role, people[len(people)-1]) {
		t.Error("disabled membership entered parent candidates")
	}
	for line, want := range map[string][]string{"tools": {"lead", "shared"}, "copy": {"one", "shared"}, "quant": {"shared"}} {
		got := collaborationOwnerGroups(line, people)
		if len(got) != 1 || !reflect.DeepEqual(got[0].Users, want) {
			t.Errorf("%s owners: %+v", line, got)
		}
		if !collaborationCandidateMatches(line, role, people[2]) {
			t.Errorf("cross-line owner cannot be saved for %s", line)
		}
	}
	// An active child with no configured Owner still counts toward full coverage.
	if err := db.Exec("INSERT INTO business VALUES ('new','tools','ACTIVE',NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := loadCollaborationOwnerBindings(db, people); err != nil {
		t.Fatal(err)
	}
	got := collaborationOwnerGroups("tools", people)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Users, []string{"lead"}) {
		t.Fatalf("partial coverage treated as full: %+v", got)
	}

}

func TestCollaborationSingleCandidateAndHiddenRoles(t *testing.T) {
	qc, pd, hr, ts, otherRole := "QC", "PD", "hr", "TS", "Other"
	child := repo.ResourcePoolBusinessRef{ID: "child", TopLevelID: "parent"}
	other := repo.ResourcePoolBusinessRef{ID: "other", TopLevelID: "parent"}
	people := []repo.ResourcePoolPerson{
		{UserID: "solo", Role: &qc, Businesses: []repo.ResourcePoolBusinessRef{child, other}},
		{UserID: "p1", Role: &pd, Businesses: []repo.ResourcePoolBusinessRef{child}},
		{UserID: "p2", Role: &pd, Businesses: []repo.ResourcePoolBusinessRef{other}},
		{UserID: "misc", Role: &otherRole, Businesses: []repo.ResourcePoolBusinessRef{child}},
		{UserID: "h", Role: &hr, Businesses: []repo.ResourcePoolBusinessRef{child}},
		{UserID: "t", Role: &ts, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: "child", TopLevelID: "parent", IsOwner: true}}},
	}
	for _, key := range []string{hr, ts, otherRole} {
		if _, err := canonicalCollaborationRoleKey(key); err == nil {
			t.Errorf("role %q may still be added", key)
		}
	}
	want := []repo.CollaborationRole{{RoleKey: "PD", Users: []string{}}, {RoleKey: "QC", Users: []string{"solo"}}}
	if got := collaborationOwnerGroups("parent", people); !reflect.DeepEqual(got, want) {
		t.Errorf("parent defaults: %+v", got)
	}
	want[0].Users = []string{"p1"}
	if got := collaborationOwnerGroups("child", people); !reflect.DeepEqual(got, want) {
		t.Errorf("child defaults: %+v", got)
	}
	if got := collaborationPeopleForBusiness("parent", people); len(got) != 3 {
		t.Errorf("unexpected candidates: %+v", got)
	}
}
