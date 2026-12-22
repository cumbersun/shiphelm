package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestTemplateOptionsExposeEnvironmentRegularTemplate(t *testing.T) {
	for _, tc := range []struct{ name, configured, status, want string }{
		{"legacy name", "", "PUBLISHED", "default"},
		{"configured overrides default", " other ", "PUBLISHED", "other"},
		{"filtered list keeps mapping", "", "DRAFT", "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			templates := &agentResolveTemplateRepo{rows: []repo.RequirementTemplateSummary{
				{ID: "default", Name: "新产品需求", IsDefault: true, Status: "PUBLISHED"},
				{ID: "other", Name: "环境自定义名称", Status: "PUBLISHED"},
			}}
			l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{
				Config:      config.Config{RequirementTypeSwitch: config.RequirementTypeSwitchConf{RegularTemplateID: tc.configured}},
				ModelStores: svc.ModelStores{RequirementTemplateRepo: templates},
			})
			result, err := l.ListRequirementTemplateOptions(tc.status, nil)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]interface{}
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatal(err)
			}
			if payload["regularTemplateId"] != tc.want {
				t.Fatalf("regularTemplateId=%v want %s", payload["regularTemplateId"], tc.want)
			}
		})
	}
}
