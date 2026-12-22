package console

import (
	"context"
	"testing"
)

func TestHarnessRoleUsesOnlyActiveConsoleMembership(t *testing.T) {
	for _, tc := range []struct {
		name   string
		member *Member
		want   string
	}{
		{"ordinary", nil, "viewer"},
		{"other module", &Member{Role: "member", Status: "active", AccountAvailable: true, ModuleKeys: []string{"help"}}, "viewer"},
		{"developer", &Member{Role: "member", Status: "active", AccountAvailable: true, ModuleKeys: []string{"harness"}}, "editor"},
		{"admin", &Member{Role: "admin", Status: "active", AccountAvailable: true}, "admin"},
		{"disabled", &Member{Role: "admin", Status: "disabled", AccountAvailable: true}, ""},
		{"unavailable", &Member{Role: "admin", Status: "active"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := HarnessRole(tc.member); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}
func TestPostgresHarnessIdentityTracksGrantsAndRevocation(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	if _, err := s.Bootstrap(ctx, ids[0], false, ""); err != nil {
		t.Fatal(err)
	}
	expect := func(id, role string) {
		t.Helper()
		identity, err := s.HarnessIdentity(ctx, id)
		if err != nil || identity.Role != role || identity.UserID != id || identity.Username != id {
			t.Fatalf("identity=%+v err=%v", identity, err)
		}
	}
	expect(ids[0], "admin")
	expect(ids[1], "viewer")
	m, err := s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"harness"}}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	expect(ids[2], "editor")
	m, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{}, ExpectedVersion: m.Version}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	expect(ids[2], "viewer")
	_, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "disabled", ModuleKeys: []string{}, ExpectedVersion: m.Version}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.HarnessIdentity(ctx, ids[2])
	requireReason(t, err, "CONSOLE_ACCESS_DENIED")
}
