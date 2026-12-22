package svc

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func TestLiveConfigReplacesBusinessReadPathWithoutRestart(t *testing.T) {
	svcCtx := &ServiceContext{Config: config.Config{
		RequirementBusinessReadFromTable: config.RequirementBusinessReadFromOldTable,
	}}
	if svcCtx.ConfPtr().ReadsRequirementBusinessFromNewTable() {
		t.Fatal("startup snapshot should stay on the old table")
	}

	next := config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromNewTable}
	svcCtx.SetLiveConfig(&next)
	if !svcCtx.ConfPtr().ReadsRequirementBusinessFromNewTable() {
		t.Fatal("live config should switch reads to requirement_business_line")
	}
	if svcCtx.ConfPtr().RequirementBusinessReadFromTable != config.RequirementBusinessReadFromNewTable {
		t.Fatal("pointer should follow the live config")
	}
	if svcCtx.Config.ReadsRequirementBusinessFromNewTable() {
		t.Fatal("startup field must stay unchanged so in-flight readers keep their copy")
	}
}
