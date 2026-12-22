package agentmcp

import "testing"

func TestMissionRoutesReusePlatformPermissions(t *testing.T) {
	for _, want := range []RoutePermissionMapping{
		{AgentKey: "AGENT_MISSION_LIST", Path: "/api/agent/missions:search", Method: "POST", PlatformPath: "/api/query/search", PlatformMethod: "POST"},
		{AgentKey: "AGENT_MISSION_GET", Path: "/api/agent/missions/*", Method: "GET", PlatformPath: "/api/missions/:id", PlatformMethod: "GET"},
		{AgentKey: "AGENT_MISSION_CREATE", Path: "/api/agent/missions", Method: "POST", PlatformPath: "/api/missions", PlatformMethod: "POST"},
		{AgentKey: "AGENT_MISSION_UPDATE", Path: "/api/agent/missions/*", Method: "PATCH", PlatformPath: "/api/missions/:id", PlatformMethod: "PATCH"},
		{AgentKey: "AGENT_MISSION_DELETE", Path: "/api/agent/missions/*", Method: "DELETE", PlatformPath: "/api/missions/:id", PlatformMethod: "DELETE"},
	} {
		found := false
		for _, got := range RoutePermissionMappings() {
			if got.AgentKey == want.AgentKey {
				found = got.Path == want.Path && got.Method == want.Method && got.PlatformPath == want.PlatformPath && got.PlatformMethod == want.PlatformMethod
			}
		}
		if !found {
			t.Errorf("missing platform permission adapter: %s", want.AgentKey)
		}
	}
}
