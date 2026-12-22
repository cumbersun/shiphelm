package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
)

type agentActionPath struct {
	ActionID string `path:"actionId"`
}

const agentActionIDHeader = "X-Agent-Action-ID"

type agentMCPRouteExpectation struct {
	Key    string
	Path   string
	Method string
}

type agentMCPPermissionKeyRow struct {
	Key string
}

var agentMCPPermissionExpectations = agentMCPPermissionExpectationsFromMappings(agentmcp.RoutePermissionMappings())

func agentMCPPermissionExpectationsFromMappings(mappings []agentmcp.RoutePermissionMapping) []agentMCPRouteExpectation {
	expectations := make([]agentMCPRouteExpectation, 0, len(mappings))
	for _, mapping := range mappings {
		expectations = append(expectations, agentMCPRouteExpectation{
			Key: mapping.AgentKey, Path: mapping.Path, Method: mapping.Method,
		})
	}
	return expectations
}

var agentMCPAuditExpectations = []agentMCPRouteExpectation{
	{"AGENT_TOPIC_CREATE", "/api/agent/topic/rooms/:roomId/topics", "POST"},
	{"AGENT_TOPIC_UPDATE", "/api/agent/topic/topics/:topicId", "PATCH"},
	{"AGENT_TOPIC_DOCUMENT_CREATE", "/api/agent/topic/topics/:topicId/documents", "POST"},
	{"AGENT_TOPIC_DOCUMENT_UPDATE", "/api/agent/topic/documents/:id", "PATCH"},
	{"AGENT_DISCUSSION_SAVE", "/api/agent/topic/topics/:topicId/discussions", "POST"},
	{"AGENT_ITERATION_CALENDAR_UPDATE", "/api/agent/iteration-calendars/:id", "PATCH"},
	{"AGENT_ITERATION_CREATE", "/api/agent/iterations", "POST"},
	{"AGENT_ITERATION_UPDATE", "/api/agent/iterations/:id", "PATCH"},
	{"AGENT_ITERATION_BATCH", "/api/agent/iteration-calendars:batch", "POST"},
	{"AGENT_NODE_ROLLBACK", "/api/agent/requirements/:id/nodes/:nodeId/rollback", "POST"},
	{"AGENT_NODE_COMPLETE_OWN_PART", "/api/agent/requirements/:id/nodes/:nodeId/own-part", "POST"},
	{"AGENT_FEEDBACK_CREATE", "/api/agent/feedbacks", "POST"},
	{"AGENT_FEEDBACK_SAVE", "/api/agent/feedbacks/:id/draft", "PATCH"},
	{"AGENT_FEEDBACK_ACT", "/api/agent/feedbacks/:id/actions", "POST"},
	{"AGENT_FEEDBACK_DELETE", "/api/agent/feedbacks/:id/delete", "POST"},
	{"AGENT_FEEDBACK_LINK", "/api/agent/feedbacks/:id/links", "POST"},
	{"AGENT_FEEDBACK_UNLINK", "/api/agent/feedbacks/:id/links/:linkId", "DELETE"},
	{"AGENT_FEEDBACK_CREATE_BUG", "/api/agent/feedbacks/:id/bugs", "POST"},
	{"AGENT_FEEDBACK_CREATE_REQUIREMENT", "/api/agent/feedbacks/:id/requirements", "POST"},
	{"AGENT_WORK_ITEM_ARTIFACT_CREATE_TEXT", "/api/agent/work-items/:ownerId/artifacts", "POST"},
	{"AGENT_WORK_ITEM_ARTIFACT_CREATE_LINK", "/api/agent/work-items/:ownerId/artifacts/links", "POST"},
	{"AGENT_WORK_ITEM_ARTIFACT_UPDATE", "/api/agent/work-items/:ownerId/artifacts/:artifactId", "PATCH"},
	{"AGENT_WORK_ITEM_ARTIFACT_FINALIZE", "/api/agent/work-items/:ownerId/artifacts/:artifactId/finalization", "POST"},
	{"AGENT_MISSION_ARTIFACT_CREATE_TEXT", "/api/agent/missions/:ownerId/artifacts", "POST"},
	{"AGENT_MISSION_ARTIFACT_CREATE_LINK", "/api/agent/missions/:ownerId/artifacts/links", "POST"},
	{"AGENT_MISSION_ARTIFACT_UPDATE", "/api/agent/missions/:ownerId/artifacts/:artifactId", "PATCH"},
	{"AGENT_MISSION_ARTIFACT_FINALIZE", "/api/agent/missions/:ownerId/artifacts/:artifactId/finalization", "POST"},
	{"AGENT_BUG_ARTIFACT_CREATE_LINK", "/api/agent/bugs/:ownerId/documents/links", "POST"},
	{"AGENT_MISSION_DOCUMENT_UPLOAD", "/api/agent/missions/:ownerId/artifact-uploads/:uploadId:complete", "POST"},
	{"AGENT_BUG_DOCUMENT_UPLOAD", "/api/agent/bugs/:ownerId/artifact-uploads/:uploadId:complete", "POST"},
	{"AGENT_PROJECT_MATERIAL_UPLOAD", "/api/agent/projects/:ownerId/artifact-uploads/:uploadId:complete", "POST"},
	{"AGENT_MISSION_CREATE", "/api/agent/missions", "POST"},
	{"AGENT_MISSION_UPDATE", "/api/agent/missions/:id", "PATCH"},
	{"AGENT_MISSION_DELETE", "/api/agent/missions/:id", "DELETE"},
	{"AGENT_MISSION_RESULT", "/api/agent/missions/:id/acceptance/result", "POST"},
	{"AGENT_MISSION_ACTION", "/api/agent/missions/:id/acceptance/actions", "POST"},
	{"AGENT_PROJECT_CREATE", "/api/agent/projects", "POST"},
	{"AGENT_PROJECT_UPDATE", "/api/agent/projects/:id", "PATCH"},
	{"AGENT_PROJECT_GET", "/api/agent/projects/:id", "GET"},
	{"AGENT_LARK_CHAT_GET", "/api/agent/lark-chats", "GET"},
	{"AGENT_LARK_CHAT_SAVE", "/api/agent/lark-chats", "POST"},
	{"AGENT_PROJECT_REQUIREMENTS_LINK", "/api/agent/projects/:id/requirements:link", "POST"},
	{"AGENT_REQUIREMENT_CREATE", "/api/agent/requirements", "POST"},
	{"AGENT_REQUIREMENT_UPDATE", "/api/agent/requirements/:id", "PATCH"},
	{"AGENT_REQUIREMENT_DOCUMENT_REMOVE", "/api/agent/requirements/:ownerId/documents/:childId/remove", "POST"},
	{"AGENT_REQUIREMENT_ARTIFACT_REMOVE", "/api/agent/requirements/:ownerId/artifacts/:childId/remove", "POST"},
	{"AGENT_MISSION_ARTIFACT_REMOVE", "/api/agent/missions/:ownerId/artifacts/:childId/remove", "POST"},
	{"AGENT_BUG_DOCUMENT_REMOVE", "/api/agent/bugs/:ownerId/documents/:childId/remove", "POST"},
	{"AGENT_REQUIREMENT_ATTACHMENT_REMOVE", "/api/agent/requirements/:ownerId/attachments/:childId/remove", "POST"},
	{"AGENT_PROJECT_ATTACHMENT_REMOVE", "/api/agent/projects/:ownerId/attachments/:childId/remove", "POST"},
	{"AGENT_BUG_ATTACHMENT_REMOVE", "/api/agent/bugs/:ownerId/attachments/:childId/remove", "POST"},
	{"AGENT_PROJECT_DELETE", "/api/agent/projects/:id", "DELETE"},
	{"AGENT_BUG_DELETE", "/api/agent/bugs/:id", "DELETE"},
	{"AGENT_REQUIREMENT_DELETE", "/api/agent/requirements/:id", "DELETE"},
	{"AGENT_REQUIREMENT_SWITCH_TYPE", "/api/agent/requirements/:id/type-switch", "POST"},
	{"AGENT_NODE_ASSIGN", "/api/agent/requirements/:id/nodes:assign", "POST"},
	{"AGENT_WORK_ITEM_CREATE", "/api/agent/work-items", "POST"},
	{"AGENT_WORK_ITEM_DELETE", "/api/agent/work-items/:id", "DELETE"},
	{"AGENT_WORK_ITEM_UPDATE", "/api/agent/work-items/:id", "PATCH"},
	{"AGENT_NODE_COMPLETE", "/api/agent/requirements/:id/nodes/:nodeId:complete", "POST"},
	{"AGENT_BUG_CREATE", "/api/agent/bugs", "POST"},
	{"AGENT_COMMENT_SAVE", "/api/agent/comments", "POST"},
	{"AGENT_BUG_REMIND", "/api/agent/bugs/:id/remind", "POST"},
	{"AGENT_BUG_UPDATE", "/api/agent/bugs/:id", "PATCH"},
	{"AGENT_STAGE_ADVANCE", "/api/agent/requirements/:id/stages:advance", "POST"},
	{"AGENT_GATE_PASS", "/api/agent/requirements/:id/gates/:nodeId:pass", "POST"},
}

var agentMCPWriteToolNames = map[string]struct{}{
	"codrive.topic.save": {}, "codrive.discussion.save": {}, "codrive.knowledge.material.save": {},
	"codrive.iteration.save": {},
	"codrive.feedback.save":  {}, "codrive.feedback.act": {},
	"codrive.artifact.save": {}, "codrive.artifact.delete": {},
	"codrive.bug.delete": {}, "codrive.project.delete": {}, "codrive.requirement.delete": {}, "codrive.requirement.switch_type": {},
	"codrive.mission.create": {}, "codrive.mission.update": {}, "codrive.mission.delete": {},
	"codrive.mission.act":    {},
	"codrive.project.create": {}, "codrive.project.update": {},
	"codrive.project.requirements.link": {},
	"codrive.requirement.create":        {}, "codrive.requirement.update": {},
	"codrive.node.assign": {}, "codrive.work_item.create": {}, "codrive.work_item.delete": {}, "codrive.work_item.update": {},
	"codrive.node.transition": {}, "codrive.bug.create": {},
	"codrive.bug.update": {}, "codrive.stage.advance": {}, "codrive.gate.pass": {},
	"codrive.bug.remind": {},
}

func CreateAgentProjectHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).CreateProject(&req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func UpdateAgentProjectHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).UpdateProject(strings.TrimSpace(path.ID), &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func LinkAgentProjectRequirementsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).LinkProjectRequirements(strings.TrimSpace(path.ID), &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func AgentMCPReadyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx == nil || svcCtx.DefaultDB == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "Agent API dependencies are unavailable")
			return
		}
		sqlDB, err := svcCtx.DefaultDB.DB()
		if err != nil || sqlDB.PingContext(r.Context()) != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "Agent API dependencies are unavailable")
			return
		}
		if !svcCtx.DefaultDB.WithContext(r.Context()).Migrator().HasTable("agent_external_operations") {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "Agent external operation migration is required")
			return
		}
		readinessRoutes := agentMCPUserAuthenticatedRoutes(svcCtx)
		mappings := agentMCPRoutePermissionMappingsForRoutes(readinessRoutes, agentmcp.RoutePermissionMappings())
		expectations := agentMCPPermissionExpectationsFromMappings(mappings)
		if !agentMCPProtectedRouteMappingsValid(readinessRoutes, mappings) ||
			!agentMCPRoutePermissionMappingsValid(expectations, mappings) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "Agent API platform permission mapping is incomplete")
			return
		}
		permissionKeys := agentMCPExpectationKeys(expectations)
		var permissionRows []agentMCPRouteExpectation
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("permission_items").
			Select("item_key AS key, api_path AS path, http_method AS method").
			Where("item_key IN ? AND deleted_at IS NULL", permissionKeys).
			Scan(&permissionRows).Error; err != nil || !agentMCPRouteConfigurationValid(expectations, permissionRows) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "Agent API permission configuration is incomplete")
			return
		}
		platformKeys := agentmcp.PlatformPermissionKeys()
		var platformRows []agentMCPPermissionKeyRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("permission_items").
			Select("item_key AS key").
			Where("item_key IN ? AND deleted_at IS NULL", platformKeys).
			Scan(&platformRows).Error; err != nil ||
			!agentMCPPlatformPermissionKeysValid(platformKeys, platformRows) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "Agent API platform permission mapping is incomplete")
			return
		}
		var independentAgentGrantCount int64
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("permission_group_items AS pgi").
			Joins("JOIN permission_items pi ON pi.id = pgi.permission_item_id AND pi.deleted_at IS NULL").
			Where("pgi.deleted_at IS NULL AND pi.item_key IN ?", permissionKeys).
			Count(&independentAgentGrantCount).Error; err != nil || independentAgentGrantCount != 0 {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "Agent API contains independent permission grants")
			return
		}
		auditActionTypes := agentMCPExpectationKeys(agentMCPAuditExpectations)
		var auditRows []agentMCPRouteExpectation
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("audit_rules").
			Select("action_type AS key, path_pattern AS path, method").
			Where("action_type IN ? AND enabled = ?", auditActionTypes, true).
			Scan(&auditRows).Error; err != nil || !agentMCPRouteConfigurationValid(agentMCPAuditExpectations, auditRows) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "Agent API audit configuration is incomplete")
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]string{"status": "ready"})
	}
}

func agentMCPRoutePermissionMappingsForRoutes(routes []rest.Route, mappings []agentmcp.RoutePermissionMapping) []agentmcp.RoutePermissionMapping {
	wanted := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		key := strings.ToUpper(strings.TrimSpace(route.Method)) + " " + normalizeAgentMCPRoutePath(route.Path)
		wanted[key] = struct{}{}
	}
	result := make([]agentmcp.RoutePermissionMapping, 0, len(routes))
	for _, mapping := range mappings {
		key := strings.ToUpper(strings.TrimSpace(mapping.Method)) + " " + strings.TrimSpace(mapping.Path)
		if _, ok := wanted[key]; ok {
			result = append(result, mapping)
		}
	}
	return result
}

func agentMCPExpectationKeys(expectations []agentMCPRouteExpectation) []string {
	keys := make([]string, 0, len(expectations))
	for _, expectation := range expectations {
		keys = append(keys, expectation.Key)
	}
	return keys
}

func agentMCPRouteConfigurationValid(expected, actual []agentMCPRouteExpectation) bool {
	if len(actual) != len(expected) {
		return false
	}
	configured := make(map[string]agentMCPRouteExpectation, len(actual))
	for _, row := range actual {
		key := strings.TrimSpace(row.Key)
		if key == "" {
			return false
		}
		configured[key] = row
	}
	if len(configured) != len(expected) {
		return false
	}
	for _, expectation := range expected {
		row, ok := configured[expectation.Key]
		if !ok || strings.TrimSpace(row.Path) != expectation.Path || !strings.EqualFold(strings.TrimSpace(row.Method), expectation.Method) {
			return false
		}
	}
	return true
}

func agentMCPProtectedRouteMappingsValid(routes []rest.Route, mappings []agentmcp.RoutePermissionMapping) bool {
	if len(routes) != len(mappings) {
		return false
	}
	protectedRoutes := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		key := strings.ToUpper(strings.TrimSpace(route.Method)) + " " + normalizeAgentMCPRoutePath(route.Path)
		if _, duplicate := protectedRoutes[key]; duplicate {
			return false
		}
		protectedRoutes[key] = struct{}{}
	}
	mappedRoutes := make(map[string]struct{}, len(mappings))
	for _, mapping := range mappings {
		key := strings.ToUpper(strings.TrimSpace(mapping.Method)) + " " + strings.TrimSpace(mapping.Path)
		if _, duplicate := mappedRoutes[key]; duplicate {
			return false
		}
		mappedRoutes[key] = struct{}{}
	}
	if len(protectedRoutes) != len(mappedRoutes) {
		return false
	}
	for route := range protectedRoutes {
		if _, ok := mappedRoutes[route]; !ok {
			return false
		}
	}
	return true
}

func normalizeAgentMCPRoutePath(routePath string) string {
	parts := strings.Split(strings.TrimSpace(routePath), "/")
	for index, part := range parts {
		if !strings.HasPrefix(part, ":") {
			continue
		}
		end := 1
		for end < len(part) {
			char := part[end]
			if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
				(char >= '0' && char <= '9') || char == '_' {
				end++
				continue
			}
			break
		}
		parts[index] = "*" + part[end:]
	}
	return strings.Join(parts, "/")
}

func agentMCPRoutePermissionMappingsValid(expectations []agentMCPRouteExpectation, mappings []agentmcp.RoutePermissionMapping) bool {
	if len(expectations) != len(mappings) {
		return false
	}
	byKey := make(map[string]agentmcp.RoutePermissionMapping, len(mappings))
	for _, mapping := range mappings {
		hasEquivalentRoute := strings.TrimSpace(mapping.PlatformPath) != "" && strings.TrimSpace(mapping.PlatformMethod) != ""
		if strings.TrimSpace(mapping.AgentKey) == "" || (len(mapping.PlatformKeys) == 0 && !hasEquivalentRoute) {
			return false
		}
		byKey[mapping.AgentKey] = mapping
	}
	if len(byKey) != len(expectations) {
		return false
	}
	for _, expectation := range expectations {
		mapping, ok := byKey[expectation.Key]
		if !ok || mapping.Path != expectation.Path || !strings.EqualFold(mapping.Method, expectation.Method) {
			return false
		}
	}
	return true
}

func agentMCPPlatformPermissionKeysValid(expected []string, rows []agentMCPPermissionKeyRow) bool {
	if len(expected) != len(rows) {
		return false
	}
	actual := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		key := strings.TrimSpace(row.Key)
		if key == "" {
			return false
		}
		actual[key] = struct{}{}
	}
	if len(actual) != len(expected) {
		return false
	}
	for _, key := range expected {
		if _, ok := actual[key]; !ok {
			return false
		}
	}
	return true
}

func AgentMCPSessionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := logic.GetUserIDFromCtx(r.Context())
		if err != nil || strings.TrimSpace(userID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "agent credential is invalid")
			return
		}
		authState, _ := r.Context().Value(ctxkey.AgentMCPAuthKey).(ctxkey.AgentMCPAuth)
		if strings.TrimSpace(authState.AuthMode) == "" {
			authState.AuthMode = "platform_session"
		}
		scopes := authState.Scopes
		if scopes == nil {
			scopes = []string{}
		}
		response := types.AgentMCPSessionResponse{
			PersonalCredential: authState.PersonalCredential,
			UserID:             strings.TrimSpace(userID),
			AuthMode:           strings.TrimSpace(authState.AuthMode),
			CredentialID:       strings.TrimSpace(authState.CredentialID),
			Scopes:             scopes,
			// 用例管理能力位（§4.0-5）：agent-mcp 据此过滤 codrive.case_* 工具。
			CaseCapabilities: logic.CaseAgentCapabilities(r.Context(), svcCtx, strings.TrimSpace(userID)),
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, response)
	}
}

func UpdateAgentRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return agentRequirementMutationHandler(svcCtx, (*logic.AgentMCPLogic).UpdateRequirement)
}

func agentRequirementSwitchPreviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		out, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).RequirementSwitchPreview(path.ID, r.URL.Query().Get("target_type"))
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, out)
	}
}

func agentRequirementMutationHandler(svcCtx *svc.ServiceContext, apply func(*logic.AgentMCPLogic, string, *types.AgentWriteRequest) (*types.AgentActionResponse, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		var req types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := apply(logic.NewAgentMCPLogic(r.Context(), svcCtx), strings.TrimSpace(path.ID), &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func GetAgentActionResultHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path agentActionPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ActionID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "actionId is required")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetActionResult(strings.TrimSpace(path.ActionID))
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func decodeAgentMCPJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid json body: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("invalid json body: trailing content")
	}
	return nil
}

func writeAgentMCPWriteError(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext, mcpContext types.AgentMCPContext, actionErr error) {
	err := actionErr
	auditPersisted := false
	if svcCtx != nil && !errors.Is(actionErr, logic.ErrAgentAuditWrite) {
		if auditErr := logic.NewAgentMCPLogic(r.Context(), svcCtx).EnsureFailedActionAudit(mcpContext, actionErr); auditErr != nil {
			err = errors.Join(actionErr, auditErr)
		} else {
			auditPersisted = true
		}
	}
	if auditPersisted {
		setAgentActionReferenceHeader(w, mcpContext)
	}
	writeAgentMCPError(w, r, err)
}

func setAgentActionReferenceHeader(w http.ResponseWriter, mcpContext types.AgentMCPContext) {
	actionID := strings.TrimSpace(mcpContext.ActionID)
	tool := strings.TrimSpace(mcpContext.MCPTool)
	if w == nil || strings.TrimSpace(mcpContext.SourceApp) != "agent-mcp" || strings.TrimSpace(mcpContext.RequestID) == "" {
		return
	}
	if _, known := agentMCPWriteToolNames[tool]; !known {
		return
	}
	if _, err := agentmcp.ParseActionIDIssuedAt(actionID); err != nil {
		return
	}
	w.Header().Set(agentActionIDHeader, actionID)
}

func writeAgentMCPError(w http.ResponseWriter, r *http.Request, err error) {
	classification := logic.ClassifyAgentMCPError(err)
	if classification.Details != nil {
		httpx.WriteJsonCtx(r.Context(), w, classification.Status, struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Data    any    `json:"data"`
		}{Code: classification.Code, Message: err.Error(), Data: classification.Details})
		return
	}
	message := err.Error()
	if classification.Code == "AUDIT_WRITE_FAILED" || classification.Code == "PLATFORM_5XX" {
		logAgentMCPInternalError(r, classification.Code, err)
	}
	lifecyclehttp.WriteErrorWithStringCode(w, r, classification.Status, classification.Code, message)
}

func logAgentMCPInternalError(r *http.Request, code string, err error) {
	logx.WithContext(r.Context()).Errorf(
		"[agent_mcp] request failed code=%s method=%s path=%s request_id=%s err=%v",
		code,
		r.Method,
		r.URL.Path,
		strings.TrimSpace(r.Header.Get("X-Request-ID")),
		err,
	)
}

func deleteAgentRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return agentRequirementMutationHandler(svcCtx, (*logic.AgentMCPLogic).DeleteAgentRequirement)
}

func switchAgentRequirementTypeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return agentRequirementMutationHandler(svcCtx, (*logic.AgentMCPLogic).SwitchAgentRequirementType)
}

func agentPageDeletePreview(svcCtx *svc.ServiceContext, kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		plan, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).ObjectDeletePlan(kind, path.ID, false)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, plan)
	}
}

func agentPageDelete(svcCtx *svc.ServiceContext, kind string) http.HandlerFunc {
	return agentRequirementMutationHandler(svcCtx, func(l *logic.AgentMCPLogic, id string, r *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
		return l.DeletePageObject(kind, id, r)
	})
}

func agentChildRemoveHandler(svcCtx *svc.ServiceContext, owner, kind string, preview bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			Owner string `path:"ownerId"`
			Child string `path:"childId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || path.Owner == "" || path.Child == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "owner and child IDs are required")
			return
		}
		l := logic.NewAgentMCPLogic(r.Context(), svcCtx)
		if preview {
			plan, err := l.ChildRemovalPlan(owner, kind, path.Owner, path.Child, false)
			if err != nil {
				writeAgentMCPError(w, r, err)
				return
			}
			lifecyclehttp.WriteSuccess(w, r, http.StatusOK, plan)
			return
		}
		var req types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := l.RemoveAgentChild(owner, kind, path.Owner, path.Child, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
