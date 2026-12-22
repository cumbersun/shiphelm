package repo

import (
	"context"
	"slices"
	"testing"
)

func TestEmailFromUserKey(t *testing.T) {
	tests := []struct {
		name    string
		userKey string
		want    string
	}{
		{name: "plain user key", userKey: "alice", want: "alice@gate.me"},
		{name: "trim and lower", userKey: " Bob ", want: "bob@gate.me"},
		{name: "already email", userKey: "Carol@Gate.ME", want: "carol@gate.me"},
		{name: "empty", userKey: " ", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := emailFromUserKey(tt.userKey); got != tt.want {
				t.Fatalf("emailFromUserKey() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestListBusinessUserEmailsIncludesMembersWithParentBinding(t *testing.T) {
	db := openGroupLeafDB(t)
	seedGroupLeafBusinesses(t, db)
	for _, stmt := range []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY, user_key TEXT, deleted_at DATETIME)`,
		`INSERT INTO users (id, user_key) VALUES ('u1', 'parent'), ('u2', 'direct'), ('u3', 'sibling')`,
		`INSERT INTO user_group_members (user_group_id, user_id) VALUES ('g1', 'u1'), ('g2', 'u2'), ('g3', 'u3')`,
		`INSERT INTO business_user_group_permissions (user_group_id, business_id) VALUES ('g1', 'P'), ('g2', 'C1'), ('g3', 'C2')`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewKnowledgeBasePermissionIdentityRepository(db)
	for _, tt := range []struct {
		businessID string
		want       []string
	}{
		{businessID: "C1", want: []string{"direct@gate.me", "parent@gate.me"}},
		{businessID: "P", want: []string{"parent@gate.me"}},
	} {
		got, err := repo.ListBusinessUserEmails(context.Background(), tt.businessID)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
		if !slices.Equal(got, tt.want) {
			t.Errorf("ListBusinessUserEmails(%q) = %v, want %v", tt.businessID, got, tt.want)
		}
	}
}
