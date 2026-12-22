package middleware

import (
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

func TestAgentMCPPermissionValidatorOrderCalculatesScopeBeforeResourceAccess(t *testing.T) {
	validators := newAgentMCPPermissionValidators(&svc.ServiceContext{})

	names := make([]string, 0, len(validators))
	for _, validator := range validators {
		names = append(names, validator.Name())
	}
	if names[3] != "business_isolation" || names[4] != "resource_access" {
		t.Fatalf("validator order=%v", names)
	}
}

func TestPlatformPermissionValidatorOrderRemainsUnchanged(t *testing.T) {
	validators := newPlatformPermissionValidators(&svc.ServiceContext{})
	names := make([]string, 0, len(validators))
	for _, validator := range validators {
		names = append(names, validator.Name())
	}
	want := []string{"identity", "role", "api_permission", "resource_access", "business_isolation", "space_list_scope"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("validator order=%v want=%v", names, want)
	}
}
