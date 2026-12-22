package config

import "testing"

func TestValidateReleaseDashboard(t *testing.T) {
	valid := &Config{ReleaseDashboard: ReleaseDashboardConf{ExcludedSpaceIDs: []string{"96db050c-e893-4e76-89d2-41554ed2da69"}}}
	if err := valid.ValidateReleaseDashboard(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	invalid := &Config{ReleaseDashboard: ReleaseDashboardConf{ExcludedSpaceIDs: []string{"not-a-uuid"}}}
	if err := invalid.ValidateReleaseDashboard(); err == nil {
		t.Fatal("expected invalid UUID to fail startup validation")
	}
}
