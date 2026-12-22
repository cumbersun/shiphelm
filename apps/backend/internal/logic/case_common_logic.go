package logic

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

// 用例域公共设施：错误信封（§18/§19-13）、范围与对象级条件助手（§4.0/§4.1）。

// CaseError 用例域业务错误：handler 统一映射为错误码信封。
type CaseError struct {
	Status       int
	Code         string
	Message      string
	Hint         string         `json:"hint,omitempty"`
	ValidValues  []string       `json:"valid_values,omitempty"`
	CurrentState string         `json:"current_state,omitempty"`
	Extra        map[string]any `json:"-"`
}

func (e *CaseError) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

// Envelope 返回错误信封 data 部分（hint/valid_values/current_state/附加字段）。
func (e *CaseError) Envelope() map[string]any {
	data := map[string]any{}
	if e.Hint != "" {
		data["hint"] = e.Hint
	}
	if len(e.ValidValues) > 0 {
		data["valid_values"] = e.ValidValues
	}
	if e.CurrentState != "" {
		data["current_state"] = e.CurrentState
	}
	for k, v := range e.Extra {
		data[k] = v
	}
	if len(data) == 0 {
		return nil
	}
	return data
}

func caseNotFound() *CaseError {
	return &CaseError{Status: http.StatusNotFound, Code: "CASE_NOT_FOUND", Message: "对象不存在"}
}

func casePermissionDenied(msg string) *CaseError {
	if msg == "" {
		msg = "缺少该操作所需的用例权限"
	}
	return &CaseError{Status: http.StatusForbidden, Code: "CASE_PERMISSION_DENIED", Message: msg}
}

func caseBusinessNotEnabled(businessID string, available []string) *CaseError {
	return &CaseError{
		Status: http.StatusForbidden, Code: "CASE_BUSINESS_NOT_ENABLED",
		Message:     "目标业务线未开通用例管理",
		Hint:        "用户需持有该业务线授权",
		ValidValues: available,
		Extra:       map[string]any{"business_id": businessID},
	}
}

func caseInvalidParam(msg, hint string, valid ...string) *CaseError {
	return &CaseError{Status: http.StatusBadRequest, Code: "CASE_INVALID_PARAM", Message: msg, Hint: hint, ValidValues: valid}
}

func caseStateInvalid(msg, currentState string) *CaseError {
	return &CaseError{Status: http.StatusConflict, Code: "CASE_STATE_INVALID", Message: msg, CurrentState: currentState}
}

// caseOperator 读取当前用户；未认证按匿名拒绝（combinedMw 下不应发生）。
func caseOperator(ctx context.Context) (string, *CaseError) {
	uid, err := GetUserIDFromCtx(ctx)
	if err != nil || strings.TrimSpace(uid) == "" {
		return "", &CaseError{Status: http.StatusUnauthorized, Code: "AUTH_REQUIRED", Message: "需要登录"}
	}
	return uid, nil
}

// 名称长度上限与列宽一致（case_modules.name varchar(60)、case_sets.name varchar(120)），超长返回 400 而不是让数据库报 500。
const (
	caseModuleNameMaxRunes = 60
	caseSetNameMaxRunes    = 120
)

func caseNameTooLong(name string, max int, what string) *CaseError {
	if utf8.RuneCountInString(strings.TrimSpace(name)) > max {
		return caseInvalidParam(fmt.Sprintf("%s最多 %d 字", what, max), "")
	}
	return nil
}

// caseIsSystemAdmin 读取权限链注入的系统管理员标记。
func caseIsSystemAdmin(ctx context.Context) bool {
	data, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	isAdmin, _ := data["is_system_admin"].(bool)
	return isAdmin
}

// caseAuthorizedBusinessIDs 用户授权业务线（权限链注入；系统管理员=全量时同样已注入）。
func caseAuthorizedBusinessIDs(ctx context.Context) []string {
	scope, ok := ctxkey.GetListScope(ctx)
	if !ok {
		return nil
	}
	return scope.BusinessIDs
}

// caseBusinessAccessible 业务线级门禁（§4.0-3 创建类/对象类共用）：
// 业务线 ∈ 用户授权业务线（系统管理员免授权判定；灰度开关已下线，无试点白名单）。
func caseBusinessAccessible(ctx context.Context, svcCtx *svc.ServiceContext, businessID string) *CaseError {
	if caseIsSystemAdmin(ctx) {
		return nil
	}
	authorized := caseAuthorizedBusinessIDs(ctx)
	for _, id := range authorized {
		if id == businessID {
			return nil
		}
	}
	return caseBusinessNotEnabled(businessID, authorized)
}

// caseObjectRefFromCtx 读取 case 域中间件注入的对象引用；未注入（单测直调）返回 false。
func caseObjectRefFromCtx(ctx context.Context) (ctxkey.CaseObjectRef, bool) {
	return ctxkey.GetCaseObjectRef(ctx)
}

// caseSpaceAccessible 校验用户可访问空间（列表路由 space_id 必填口径，§4.0-6）。
// 空间不是权限边界，这里只做「展示分区合法性」校验：空间存在即可；
// 数据可见性仍由业务线 scope 收敛。
func caseSpaceAccessible(ctx context.Context, svcCtx *svc.ServiceContext, spaceID string) *CaseError {
	if strings.TrimSpace(spaceID) == "" {
		return caseInvalidParam("space_id 必填", "列表路由必须携带当前空间 id")
	}
	if _, err := svcCtx.SpaceRepo.Get(ctx, spaceID); err != nil {
		return caseNotFound()
	}
	return nil
}

// caseLevelValid 用例等级仅允许 P0/P1/P2/P3 或留空（留空=未定级，入库后按 DRAFT/完整性判定）。
func caseLevelValid(level string) bool {
	switch strings.TrimSpace(level) {
	case "", "P0", "P1", "P2", "P3":
		return true
	default:
		return false
	}
}
