package config

import (
	"encoding/json"
	"testing"
)

func TestProductAcceptanceReviewAlertRecipientConfiguration(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`{}`, "Hankin-BE"},
		{`{"AlertRecipientUserKey":"   "}`, "Hankin-BE"},
		{`{"AlertRecipientUserKey":" another-user "}`, "another-user"},
	} {
		var config ProductAcceptanceReviewConf
		if err := json.Unmarshal([]byte(tc.input), &config); err != nil {
			t.Fatal(err)
		}
		snapshot, err := config.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(snapshot)
		var saved map[string]any
		if err := json.Unmarshal(body, &saved); err != nil || saved["AlertRecipientUserKey"] != tc.want {
			t.Fatalf("alert recipient config lost: %s want=%s err=%v", body, tc.want, err)
		}
	}
}

func TestProductAcceptanceReviewNormalization(t *testing.T) {
	id := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	c := ProductAcceptanceReviewConf{Enabled: true, LeaderBusinesses: map[string][]string{" leader ": {id, id}}}
	n, err := c.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if n.Schedule != "17:00" || len(n.LeaderBusinesses["leader"]) != 1 {
		t.Fatalf("bad normalization: %+v", n)
	}
	n.LeaderBusinesses["leader"][0] = "changed"
	if c.LeaderBusinesses[" leader "][0] != id {
		t.Fatal("snapshot mutated live config")
	}
}
func TestProductAcceptanceReviewRejectsInvalidConfiguration(t *testing.T) {
	id := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	for _, c := range []ProductAcceptanceReviewConf{
		{Enabled: true, Schedule: "7:00"}, {Enabled: true, Schedule: "24:00"},
		{Enabled: true, LeaderBusinesses: map[string][]string{" ": {id}}},
		{Enabled: true, LeaderBusinesses: map[string][]string{"a": {"invalid"}}},
		{Enabled: true, LeaderBusinesses: map[string][]string{"a": {"00000000-0000-0000-0000-000000000000"}}},
		{Enabled: true, LeaderBusinesses: map[string][]string{"a": {id}, "b": {id}}},
		{Enabled: true, LeaderBusinesses: map[string][]string{"a": {id}, " a ": {id}}},
	} {
		if _, err := c.Snapshot(); err == nil {
			t.Fatalf("accepted %+v", c)
		}
	}
	if err := (ProductAcceptanceReviewConf{}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestProductAcceptanceReviewFingerprint(t *testing.T) {
	id := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	a := ProductAcceptanceReviewConf{Enabled: true, LeaderBusinesses: map[string][]string{" leader ": {id, id}}}
	b := ProductAcceptanceReviewConf{Enabled: true, Schedule: "17:00", LeaderBusinesses: map[string][]string{"leader": {id}}}
	x, err := a.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	y, err := b.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if x != y {
		t.Fatal("equivalent configurations must have the same fingerprint")
	}
	b.Schedule = "18:00"
	z, _ := b.Fingerprint()
	if z == x {
		t.Fatal("schedule change must change batch fingerprint")
	}
}

func TestProductAcceptanceReviewHotReloadValidation(t *testing.T) {
	var c Config
	c.Mode = "dev"
	c.Auth = AuthConfig{DisableMiddleware: true, HookUserId: "test-user"}
	c.Name = "acceptance-review-test"
	if err := ValidateHotReload(&c); err != nil {
		t.Fatalf("baseline config invalid: %v", err)
	}
	c.ProductAcceptanceReview = ProductAcceptanceReviewConf{Enabled: true, Schedule: "24:00"}
	if err := ValidateHotReload(&c); err == nil {
		t.Fatal("hot reload accepted invalid review configuration")
	}
	c.ProductAcceptanceReview.Schedule = "17:00"
	if err := ValidateHotReload(&c); err != nil {
		t.Fatalf("valid review configuration rejected: %v", err)
	}
}

func TestProductAcceptanceReviewPMOIdentity(t *testing.T) {
	c := ProductAcceptanceReviewConf{PMOUserID: " aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa "}
	got, err := c.Snapshot()
	if err != nil || got.PMOUserID != "" {
		t.Fatalf("deprecated PMO config must be ignored: %+v %v", got, err)
	}
	c.PMOUserID = "PMO"
	if c.Validate() != nil {
		t.Fatal("deprecated PMO config must not affect validation")
	}
}

func TestProductAcceptanceReviewDisabledStillRejectsMalformedProvidedSchedule(t *testing.T) {
	if err := (ProductAcceptanceReviewConf{Schedule: "24:00"}).Validate(); err == nil {
		t.Fatal("disabled scheduler must not publish a malformed capture cutoff time")
	}
}

func TestProductAcceptanceReviewInitialWeekStart(t *testing.T) {
	for _, value := range []string{"2026-11-03", "2026-1-02", "invalid"} {
		if (ProductAcceptanceReviewConf{InitialWeekStart: value}).Validate() == nil {
			t.Fatalf("invalid first-week Monday accepted %q", value)
		}
	}
	c, err := (ProductAcceptanceReviewConf{InitialWeekStart: "2026-11-02"}).Snapshot()
	if err != nil || c.InitialWeekStart != "2026-11-02" {
		t.Fatalf("first-week config %+v %v", c, err)
	}
}

func TestAcceptanceBusinessScopeSnapshot(t *testing.T) {
	root := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	child := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	c := ProductAcceptanceReviewConf{ExcludedBusinesses: BusinessScopeConf{Level1IDs: []string{" " + root + " ", root}}, SkipLeaderBusinesses: BusinessScopeConf{Level2IDs: []string{child, child}}}
	snapshot, err := c.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.ExcludedBusinesses.Level1IDs) != 1 || snapshot.ExcludedBusinesses.Level1IDs[0] != root || len(snapshot.SkipLeaderBusinesses.Level2IDs) != 1 {
		t.Fatalf("scope normalization lost: %+v", snapshot)
	}
	before, _ := snapshot.Fingerprint()
	snapshot.ExcludedBusinesses.Level1IDs[0] = child
	if c.ExcludedBusinesses.Level1IDs[0] != " "+root+" " {
		t.Fatal("snapshot shares source slices")
	}
	after, _ := snapshot.Fingerprint()
	if before == after {
		t.Fatal("scope change missing from fingerprint")
	}
	for _, bad := range []string{"invalid", "00000000-0000-0000-0000-000000000000", ""} {
		for _, value := range []ProductAcceptanceReviewConf{
			{ExcludedBusinesses: BusinessScopeConf{Level1IDs: []string{bad}}},
			{ExcludedBusinesses: BusinessScopeConf{Level2IDs: []string{bad}}},
			{SkipLeaderBusinesses: BusinessScopeConf{Level1IDs: []string{bad}}},
			{SkipLeaderBusinesses: BusinessScopeConf{Level2IDs: []string{bad}}},
		} {
			if value.Validate() == nil {
				t.Fatalf("invalid scope ID accepted: %q", bad)
			}
		}
	}
}

func TestAcceptanceTemplateKeysSnapshot(t *testing.T) {
	input := ProductAcceptanceReviewConf{TemplateKeys: []string{" new_prd_2 ", "new_prd", "new_prd"}}
	snapshot, err := input.Snapshot()
	if err != nil || len(snapshot.TemplateKeys) != 2 || snapshot.TemplateKeys[0] != "new_prd" {
		t.Fatal(snapshot, err)
	}
	snapshot.TemplateKeys[0] = "changed"
	if input.TemplateKeys[1] != "new_prd" {
		t.Fatal("snapshot aliases source")
	}
	before, _ := input.Fingerprint()
	input.TemplateKeys = []string{"new_prd"}
	after, _ := input.Fingerprint()
	if before == after {
		t.Fatal("template whitelist missing from fingerprint")
	}
	if _, err := (ProductAcceptanceReviewConf{TemplateKeys: []string{" "}}).Snapshot(); err == nil {
		t.Fatal("empty key accepted")
	}
	empty, err := (ProductAcceptanceReviewConf{}).Snapshot()
	if err != nil || empty.TemplateKeys == nil || len(empty.TemplateKeys) != 0 {
		t.Fatal("new snapshots must explicitly record an empty whitelist", empty, err)
	}
}
