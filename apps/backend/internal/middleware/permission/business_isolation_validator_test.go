package permission_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/middleware/permission"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestBusinessIsolationValidator_Validate_SystemAdmin(t *testing.T) {
	// 跳过需要 DB 的测试，待集成测试覆盖
	t.Skip("requires database connection")
	
	svcCtx := &svc.ServiceContext{}
	validator := permission.NewBusinessIsolationValidator(svcCtx)
	
	ctx := context.Background()
	req := httptest.NewRequest(http.MethodGet, "/api/spaces", nil)
	vc := &permission.ValidatorContext{
		Data: map[string]interface{}{
			"is_system_admin": true,
		},
	}
	
	passed, err := validator.Validate(ctx, req, "user-123", vc)
	if !passed {
		t.Errorf("expected validator to pass for system admin")
	}
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

func TestBusinessIsolationValidator_ShouldSkip_SystemAdmin(t *testing.T) {
	svcCtx := &svc.ServiceContext{}
	validator := permission.NewBusinessIsolationValidator(svcCtx)
	
	ctx := context.Background()
	req := httptest.NewRequest(http.MethodGet, "/api/spaces", nil)
	vc := &permission.ValidatorContext{
		Data: map[string]interface{}{
			"is_system_admin": true,
		},
	}
	
	if !validator.ShouldSkip(ctx, req, vc) {
		t.Errorf("expected system admin to be skipped")
	}
}

func TestBusinessIsolationValidator_ShouldSkip_SpaceAdmin(t *testing.T) {
	svcCtx := &svc.ServiceContext{}
	validator := permission.NewBusinessIsolationValidator(svcCtx)
	
	ctx := context.Background()
	req := httptest.NewRequest(http.MethodGet, "/api/spaces", nil)
	vc := &permission.ValidatorContext{
		Data: map[string]interface{}{
			"is_space_admin": true,
		},
	}
	
	// 注意：空间管理员不再跳过，因为需要合并所有角色的权限
	// 用户可能同时拥有多个角色（如空间管理员 + 普通员工），需要合并所有权限
	if validator.ShouldSkip(ctx, req, vc) {
		t.Errorf("expected space admin NOT to be skipped (need to merge permissions)")
	}
}

func TestBusinessIsolationValidator_ShouldSkip_NonListEndpoint(t *testing.T) {
	svcCtx := &svc.ServiceContext{}
	validator := permission.NewBusinessIsolationValidator(svcCtx)
	
	ctx := context.Background()
	req := httptest.NewRequest(http.MethodPost, "/api/spaces", nil)
	vc := &permission.ValidatorContext{
		Data: map[string]interface{}{},
	}
	
	// 业务线隔离校验需要在所有方法注入 authorized_business_ids/authorized_space_ids，因此不应跳过。
	if validator.ShouldSkip(ctx, req, vc) {
		t.Errorf("expected non-GET request NOT to be skipped")
	}
}
