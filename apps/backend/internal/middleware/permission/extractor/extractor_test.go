package extractor

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestExtractPathID(t *testing.T) {
	tests := []struct {
		name       string
		url        string
		paramName  string
		expectedID string
	}{
		// Space ID 测试
		{
			name:       "space path with spaces",
			url:        "/api/spaces/550e8400-e29b-41d4-a716-446655440001",
			paramName:  "space_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440001",
		},
		{
			name:       "namespace path with namespaces",
			url:        "/api/namespaces/550e8400-e29b-41d4-a716-446655440002",
			paramName:  "space_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440002",
		},
		// Business ID 测试
		{
			name:       "business path",
			url:        "/api/businesses/550e8400-e29b-41d4-a716-446655440003",
			paramName:  "business_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440003",
		},
		// Project ID 测试
		{
			name:       "project path",
			url:        "/api/projects/550e8400-e29b-41d4-a716-446655440004",
			paramName:  "project_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440004",
		},
		// Requirement ID 测试
		{
			name:       "requirement path",
			url:        "/api/requirements/550e8400-e29b-41d4-a716-446655440005",
			paramName:  "requirement_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440005",
		},
		// Card ID 测试（ID 在中间）
		{
			name:       "card path with id in middle",
			url:        "/api/requirements/550e8400-e29b-41d4-a716-446655440006/cards/550e8400-e29b-41d4-a716-446655440007",
			paramName:  "card_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440007",
		},
		{
			name:       "card path should also extract requirement id",
			url:        "/api/requirements/550e8400-e29b-41d4-a716-446655440008/cards/550e8400-e29b-41d4-a716-446655440009",
			paramName:  "requirement_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440008",
		},
		// User Group ID 测试
		{
			name:       "user group path",
			url:        "/api/user-groups/550e8400-e29b-41d4-a716-446655440010",
			paramName:  "user_group_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440010",
		},
		// Permission Group ID 测试
		{
			name:       "permission group path",
			url:        "/api/permission-groups/550e8400-e29b-41d4-a716-446655440011",
			paramName:  "permission_group_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440011",
		},
		// Template ID 测试
		{
			name:       "template path",
			url:        "/api/requirement-templates/550e8400-e29b-41d4-a716-446655440012",
			paramName:  "template_id",
			expectedID: "550e8400-e29b-41d4-a716-446655440012",
		},
		// 无效参数名测试
		{
			name:       "invalid param name",
			url:        "/api/spaces/550e8400-e29b-41d4-a716-446655440013",
			paramName:  "invalid_param",
			expectedID: "",
		},
		// 路径不匹配测试
		{
			name:       "non-matching path",
			url:        "/api/unknown/550e8400-e29b-41d4-a716-446655440014",
			paramName:  "space_id",
			expectedID: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &http.Request{
				URL: &url.URL{
					Path: tt.url,
				},
			}

			result := extractPathID(req, tt.paramName)
			if result != tt.expectedID {
				t.Errorf("extractPathID() = %v, want %v", result, tt.expectedID)
			}
		})
	}
}

func TestExtractPathIDWithQueryParams(t *testing.T) {
	// 测试路径参数和 Query 参数共存的情况
	req := &http.Request{
		URL: &url.URL{
			Path:     "/api/businesses/550e8400-e29b-41d4-a716-446655440020",
			RawQuery: "businessId=query-param-id",
		},
	}

	// 路径参数应该优先被提取
	result := extractPathID(req, "business_id")
	if result != "550e8400-e29b-41d4-a716-446655440020" {
		t.Errorf("extractPathID() should extract from path, got %v", result)
	}
}

func TestExtractParamFromBodyReadsAgentArgumentsOnlyForAgentRoutes(t *testing.T) {
	const body = `{"space_id":"top-level","arguments":{"space_id":"agent-space"}}`

	agentRequest, err := http.NewRequest(http.MethodPost, "/api/agent/projects", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if got := extractParamFromBody(agentRequest, "spaceId"); got != "top-level" {
		t.Fatalf("top-level value must keep precedence, got %q", got)
	}

	nestedOnly := `{"arguments":{"space_id":"agent-space"}}`
	agentRequest, err = http.NewRequest(http.MethodPost, "/api/agent/projects", strings.NewReader(nestedOnly))
	if err != nil {
		t.Fatal(err)
	}
	if got := extractParamFromBody(agentRequest, "spaceId"); got != "agent-space" {
		t.Fatalf("agent nested value=%q", got)
	}

	patchOnly := `{"arguments":{"project_id":"project-1","patch":{"space_id":"target-space"}}}`
	agentRequest, err = http.NewRequest(http.MethodPatch, "/api/agent/projects/project-1", strings.NewReader(patchOnly))
	if err != nil {
		t.Fatal(err)
	}
	if got := extractParamFromBody(agentRequest, "spaceId"); got != "target-space" {
		t.Fatalf("agent patch value=%q", got)
	}

	ordinaryRequest, err := http.NewRequest(http.MethodPost, "/api/projects", strings.NewReader(nestedOnly))
	if err != nil {
		t.Fatal(err)
	}
	if got := extractParamFromBody(ordinaryRequest, "spaceId"); got != "" {
		t.Fatalf("ordinary route must ignore Agent envelope, got %q", got)
	}
}
