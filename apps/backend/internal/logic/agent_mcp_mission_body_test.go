package logic

import (
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/richtext"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"
)

func TestV4MissionRichtextUsesExistingLiveImageConfig(t *testing.T) {
	service := &svc.ServiceContext{Config: config.Config{ImageBed: config.ImageBedConf{PublicURLTemplate: "https://images.example.test/{key}"}}}
	l := NewAgentMCPLogic(nil, service)
	options := l.missionBodyOptions()
	body, e := richtext.Normalize(`<img src="https://images.example.test/a.png" onerror="x()">`, "html", options)
	if e != nil || !strings.Contains(body, "<img") || strings.Contains(body, "onerror") {
		t.Fatal(body, e)
	}
	service.SetLiveConfig(&config.Config{ImageBed: config.ImageBedConf{PublicURLTemplate: "https://new-images.example.test/{key}"}})
	body, e = richtext.Normalize(`<img src="https://images.example.test/a.png">`, "html", l.missionBodyOptions())
	if e != nil || strings.Contains(body, "<img") {
		t.Fatal("old environment host remained trusted", body, e)
	}
	// The public partial-update adapter receives the same options; no prompt rules are needed.
	text := `<img src="https://new-images.example.test/a.png">`
	patch, _, e := prepareAgentMissionPatch(agentMissionFields{Description: &text, DescriptionFormat: "html"}, &types.MissionData{}, "actor", l.missionBodyOptions())
	if e != nil || patch.Description == nil || !strings.Contains(*patch.Description, "<img") {
		t.Fatal(patch, e)
	}
}

func TestV4MissionRichtextKeepsNativeUploadDefaultAndFallbackHosts(t *testing.T) {
	for _, c := range []config.Config{
		{ObjectStorage: config.ObjectStorageConf{Bucket: "req6943-images", Region: "ap-east-1"}},
		{ObjectStorage: config.ObjectStorageConf{S3BaseUrl: "https://materials.example.test/public"}},
	} {
		service := &svc.ServiceContext{Config: c}
		l := NewAgentMCPLogic(nil, service)
		// The same native builder used by image.upload is the expected source of truth.
		publicURL, err := l.lifecycle.buildProjectMaterialPublicURLForUploader(false, "sample.png")
		if err != nil {
			t.Fatal(err)
		}
		body, err := richtext.Normalize(`<img src="`+publicURL+`">`, "html", l.missionBodyOptions())
		if err != nil || !strings.Contains(body, "<img") {
			t.Fatal("native upload image was stripped", body, err)
		}
	}
}
