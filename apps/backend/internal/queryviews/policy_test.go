/*
 * @file internal/queryviews/policy_test.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package queryviews

import "testing"

func TestViewPermissions(t *testing.T) {
	for _, tc := range []struct {
		name            string
		actor           Actor
		owner, business string
		collaborator    bool
		edit, remove    bool
	}{
		{"admin", Actor{ID: "a", Admin: true}, "other", "b", false, true, true},
		{"responsible PMO", Actor{ID: "p", Managed: []string{"b"}}, "other", "b", false, true, true},
		{"PMO foreign own view", Actor{ID: "p", Managed: []string{"other"}, Member: []string{"b"}}, "p", "b", false, false, false},
		{"member own business", Actor{ID: "u", Member: []string{"b"}}, "u", "b", false, true, true},
		{"member foreign business", Actor{ID: "u", Member: []string{"other"}}, "u", "b", false, false, false},
		{"collaborator config only", Actor{ID: "u"}, "other", "b", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := PermissionsFor(tc.actor, tc.owner, tc.business, tc.collaborator)
			if p.CanEdit != tc.edit || p.CanDelete != tc.remove {
				t.Fatalf("got %+v", p)
			}
		})
	}
}
func TestSettingsValidation(t *testing.T) {
	valid := Settings{ViewType: "condition", Color: "none", ColumnWidths: map[string]int{"name": 120}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	if valid.ColumnNames == nil || valid.ItemIDs == nil || valid.FixedLeft == nil {
		t.Fatal("configuration collections must serialize as objects and arrays, never null")
	}

	for _, bad := range []Settings{
		{ViewType: "unknown"}, {ViewType: "fixed", Color: "rainbow"},
		{ViewType: "condition", Color: "none", ColumnWidths: map[string]int{"x": 12}},
	} {
		if bad.Validate() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}
func TestFolderPermissions(t *testing.T) {
	pmo := Actor{ID: "p", Managed: []string{"b"}}
	if !CanMaintainFolder(pmo, Folder{BusinessID: "b"}) {
		t.Fatal("PMO could not maintain root")
	}
	if !CanMaintainFolder(pmo, Folder{BusinessID: "b", ParentID: "root"}) {
		t.Fatal("PMO could not maintain child")
	}
	if CanMaintainFolder(pmo, Folder{BusinessID: "other", ParentID: "root"}) {
		t.Fatal("PMO maintained foreign child")
	}
}

func TestSettingsScheduleColumnWidths(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   string
		width int
		valid bool
	}{
		{"schedule default", "node_schedules", 560, true},
		{"schedule maximum", "node_schedules", 960, true},
		{"schedule legacy narrow width", "node_schedules", 480, true},
		{"schedule too wide", "node_schedules", 961, false},
		{"schedule too narrow", "node_schedules", 59, false},
		{"ordinary maximum", "name", 480, true},
		{"ordinary too wide", "name", 481, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := Settings{ColumnWidths: map[string]int{tc.key: tc.width}}
			err := settings.Validate()
			if (err == nil) != tc.valid {
				t.Fatalf("width %d: valid=%v, error=%v", tc.width, tc.valid, err)
			}
		})
	}
}
