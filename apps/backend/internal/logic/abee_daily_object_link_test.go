package logic

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
)

func TestAbeeDailyObjectLinksUseLarkAbeeEnvironmentOrigin(t *testing.T) {
	cfg := config.Config{}
	cfg.LarkAbee.BoardBaseURL = "https://gate-codriver-test.gatexsecurity.com/"
	cfg.LarkNotify.BoardBaseURL = "https://gate-codriver.gatexsecurity.com/"
	linkCfg := abeeDailyObjectLinkConfig(cfg)
	link := larknotify.ActivityObjectURL(&linkCfg, larknotify.ActivityObjectLink{ObjectType: "requirement", ObjectID: "req-uuid", SpaceID: "space-uuid"})
	if !strings.HasPrefix(link, "https://gate-codriver-test.gatexsecurity.com/") || strings.Contains(link, "https://gate-codriver.gatexsecurity.com/") {
		t.Fatalf("daily link must use the Lark bot's current environment: %q", link)
	}
}

func TestAbeeDailyTrustedObjectURLKeepsExistingRequirementRoutes(t *testing.T) {
	const origin = "https://gate-codriver.gatexsecurity.com"
	for _, path := range []string{
		"/project-space/requirements/eec436f0-5b54-49d4-8092-0873b959a4b5?spaceId=space",
		"/project-space/requirements/req-id/work-items/task-id?spaceId=space",
		"/project-space/requirements-v2?previewRequirementId=req-id&spaceId=space",
	} {
		if !abeeDailyTrustedObjectURL(origin+path, origin) {
			t.Errorf("existing object route rejected: %s", path)
		}
	}
	for _, raw := range []string{
		"https://other.example/project-space/requirements/req-id",
		"http://gate-codriver.gatexsecurity.com/project-space/requirements/req-id",
		"https://user:pass@gate-codriver.gatexsecurity.com/project-space/requirements/req-id",
		origin + "/project-space/requirements/req-id#unexpected",
		origin + "/admin/users",
	} {
		if abeeDailyTrustedObjectURL(raw, origin) {
			t.Errorf("untrusted object URL accepted: %s", raw)
		}
	}
}
