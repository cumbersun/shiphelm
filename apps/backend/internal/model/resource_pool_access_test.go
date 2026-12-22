package model

import "testing"

func TestHasResourcePoolAccess(t *testing.T) {
	const whitelistedUserID = "a25c8ac2-ddc7-4146-805a-af5e4f5525e2"
	cases := []struct {
		name        string
		userID      string
		roleAllowed bool
		allowlist   []string
		want        bool
	}{
		{name: "effective PMO or HR role gets access", userID: "user-1", roleAllowed: true, want: true},
		{name: "configured user ID gets access", userID: whitelistedUserID, allowlist: []string{whitelistedUserID}, want: true},
		{name: "configured user ID ignores case and whitespace", userID: whitelistedUserID, allowlist: []string{"  A25C8AC2-DDC7-4146-805A-AF5E4F5525E2  "}, want: true},
		{name: "other role and user do not get access", userID: "user-3", allowlist: []string{whitelistedUserID}, want: false},
		{name: "empty user ID is not whitelisted", userID: " ", allowlist: []string{""}, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasResourcePoolAccess(tc.userID, tc.roleAllowed, tc.allowlist); got != tc.want {
				t.Fatalf("HasResourcePoolAccess(%q, %v, %v) = %v, want %v", tc.userID, tc.roleAllowed, tc.allowlist, got, tc.want)
			}
		})
	}
}
