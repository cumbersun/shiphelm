package ctxkey

import (
	"context"
	"strings"
)

// unexported types avoid collisions with other packages using context.WithValue.

type userIDKey struct{}
type ssoUsernameKey struct{}
type sessionIDKey struct{}
type inspectionCredentialIDKey struct{}
type agentMCPAuthKey struct{}
type mcpTokenAuthKey struct{}
type agentBugReadAllKey struct{}
type activityOperationIDKey struct{}
type httpMethodKey struct{}
type httpPathKey struct{}

// 权限相关 Context Key
// callerSpaceIDKey 当前页面所在空间，由 agent-mcp 经 X-Codrive-Space-Id 头传入（P1a）。
//
// 它**不是**权限来源：仍要与 authorized_space_ids 比对后才可采信。
// 存在的意义是让模型不必再抄 36 位 UUID——值本来就在会话上下文信封里
// （page_context.space.id），抄一遍只会引入抄错的机会。
// 2026-08-30 真机实测：模型把第 4 位 c 写成 f，整轮 E2E 白跑。
type callerSpaceIDKey struct{}

type permissionDataKey struct{}
type businessIDsKey struct{}

var (
	UserIDKey                 = userIDKey{}
	SsoUsernameKey            = ssoUsernameKey{}
	SessionIDKey              = sessionIDKey{}
	InspectionCredentialIDKey = inspectionCredentialIDKey{}
	AgentMCPAuthKey           = agentMCPAuthKey{}
	MCPTokenAuthKey           = mcpTokenAuthKey{}
	ActivityOperationIDKey    = activityOperationIDKey{}
	HTTPMethodKey             = httpMethodKey{}
	HTTPPathKey               = httpPathKey{}

	// 权限相关
	PermissionDataKey = permissionDataKey{} // 权限校验上下文数据
	BusinessIDsKey    = businessIDsKey{}    // 用户有权限的业务线 ID 列表
)

type AgentMCPAuth struct {
	AuthMode           string
	PersonalCredential bool
	CredentialID       string
	Scopes             []string
}

// MCPTokenAuth holds verified identity and space scope derived exclusively from
// an independent personal MCP token (shmcp_) on Inner /internal/v1/* routes.
type MCPTokenAuth struct {
	TokenID  string
	UserID   string
	SpaceIDs []string
}

func GetMCPTokenAuth(ctx context.Context) (MCPTokenAuth, bool) {
	if ctx == nil {
		return MCPTokenAuth{}, false
	}
	v, ok := ctx.Value(MCPTokenAuthKey).(MCPTokenAuth)
	return v, ok
}

// WithAgentBugReadAll is set only after authenticated credential scope and exact
// BUG read route validation. It is not a user role or a general resource grant.
func WithAgentBugReadAll(ctx context.Context) context.Context {
	return context.WithValue(ctx, agentBugReadAllKey{}, true)
}

func AgentBugReadAll(ctx context.Context) bool {
	allowed, _ := ctx.Value(agentBugReadAllKey{}).(bool)
	return allowed
}

// ListScope 列表范围结构化对象
type ListScope struct {
	BusinessIDs []string
	SpaceIDs    []string
}

// GetListScope 从 context 读取列表范围
// 优先从 PermissionDataKey 中读取 authorized_business_ids 和 authorized_space_ids
// 返回 (scope, true) 表示范围已注入，(scope, false) 表示未注入
func GetListScope(ctx context.Context) (ListScope, bool) {
	data, ok := ctx.Value(PermissionDataKey).(map[string]interface{})
	if !ok {
		return ListScope{}, false
	}

	scope := ListScope{}
	hasScope := false

	if businessIDs, ok := data["authorized_business_ids"].([]string); ok {
		scope.BusinessIDs = businessIDs
		hasScope = true
	}

	if spaceIDs, ok := data["authorized_space_ids"].([]string); ok {
		scope.SpaceIDs = spaceIDs
		hasScope = true
	}

	return scope, hasScope
}

// GetHTTPMethod 从 context 读取 HTTP 方法，未注入时返回空字符串。
func GetHTTPMethod(ctx context.Context) string {
	if s, ok := ctx.Value(HTTPMethodKey).(string); ok {
		return s
	}
	return ""
}

// GetHTTPPath 从 context 读取 HTTP 路径，未注入时返回空字符串。
func GetHTTPPath(ctx context.Context) string {
	if s, ok := ctx.Value(HTTPPathKey).(string); ok {
		return s
	}
	return ""
}

// CaseObjectRef 用例域对象引用（§4.0-2）：case 域中间件按路径对象单次点查解析，
// 注入后 logic 层不必重复解析归属（含软删行；从属对象经 set 推导）。
type CaseObjectRef struct {
	SetID      string
	BusinessID string
	SpaceID    string
}

type caseObjectRefKey struct{}

// CaseObjectRefKey 见 CaseObjectRef。
var CaseObjectRefKey = caseObjectRefKey{}

// GetCaseObjectRef 读取 case 域中间件注入的对象引用。
func GetCaseObjectRef(ctx context.Context) (CaseObjectRef, bool) {
	if ctx == nil {
		return CaseObjectRef{}, false
	}
	ref, ok := ctx.Value(CaseObjectRefKey).(CaseObjectRef)
	return ref, ok
}

// CallerSpaceIDKey 见 callerSpaceIDKey。
var CallerSpaceIDKey = callerSpaceIDKey{}

// GetCallerSpaceID 读取管道注入的当前空间；没有则返回空串。
// **调用方必须自行校验它在授权范围内**——这个值来自请求头，不可直接当授权凭据。
func GetCallerSpaceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(CallerSpaceIDKey).(string)
	return strings.TrimSpace(v)
}
