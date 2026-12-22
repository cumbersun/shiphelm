package handler

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

func platformInstructionResolver(r *http.Request, svcCtx *svc.ServiceContext, userID string) localconversation.InstructionResolver {
	return func(_ context.Context, kind, id string) (localconversation.InstructionSnapshot, error) {
		if kind == "agent" {
			row, err := findExecutionAgent(r, svcCtx, id, userID)
			if err != nil {
				return localconversation.InstructionSnapshot{}, executionAgentLookupError(r, svcCtx, id, err)
			}
			if linkedID := linkedPlatformAgentID(row.Extra); linkedID != "" {
				row, err = findExecutionAgent(r, svcCtx, linkedID, userID)
				if err != nil {
					return localconversation.InstructionSnapshot{}, executionAgentLookupError(r, svcCtx, linkedID, err)
				}
			}
			var bindings []agentSkillBindingRow
			if err := svcCtx.DefaultDB.WithContext(r.Context()).Where("deleted_at is null and agent_id = ? and disabled = false", row.ID).Order("sort_order asc, id asc").Find(&bindings).Error; err != nil {
				return localconversation.InstructionSnapshot{}, err
			}
			snapshot := localconversation.InstructionSnapshot{ID: row.ID, Name: row.Name, Version: row.Version, Content: row.Instruction}
			for _, binding := range bindings {
				snapshot.SkillIDs = append(snapshot.SkillIDs, binding.SkillID)
			}
			return snapshot, nil
		}
		service := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx)
		accessible, err := service.ListAccessibleSkills()
		if err != nil {
			return localconversation.InstructionSnapshot{}, err
		}
		for _, row := range accessible.List {
			if row.ID != id {
				continue
			}
			ref, err := svcCtx.ResolveExecutionSkillPackage(r.Context(), id)
			if err != nil {
				return localconversation.InstructionSnapshot{}, err
			}
			return localconversation.InstructionSnapshot{ID: row.ID, Name: row.DisplayName, Version: ref.Version, Package: &ref}, nil
		}
		var state struct {
			Status  string
			Deleted bool
		}
		err = svcCtx.DefaultDB.WithContext(r.Context()).Table("skills").Select("status, deleted_at IS NOT NULL AS deleted").Where("id = ?", id).Take(&state).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (state.Deleted || state.Status != "ACTIVE")) {
			return localconversation.InstructionSnapshot{}, localconversation.ErrContextInactive
		}
		if err != nil {
			return localconversation.InstructionSnapshot{}, err
		}
		return localconversation.InstructionSnapshot{}, localconversation.ErrContextForbidden
	}
}

// AgentContext uses execution permissions, not the Agent Hub management endpoint.
// This is only a preview: sending resolves bindings and permissions again.
func (h *ExecutionHandler) AgentContext(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	if strings.TrimSpace(userID) == "" {
		writeExecutionError(r, w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if h.contextResolver == nil {
		writeExecutionError(r, w, http.StatusServiceUnavailable, "execution_unavailable", "Agent 上下文服务不可用")
		return
	}
	id := strings.TrimSpace(pathvar.Vars(r)["agent_id"])
	if id == "" {
		writeExecutionError(r, w, http.StatusBadRequest, "invalid_agent_id", "请选择 Agent")
		return
	}
	prepared, ok := h.prepareContext(r, w, userID, "", localconversation.RequestSelection{AgentID: id})
	if !ok {
		return
	}
	var meta struct {
		Skills []localconversation.InstructionSnapshot `json:"skills"`
	}
	if err := json.Unmarshal(prepared.Meta, &meta); err != nil {
		writeExecutionError(r, w, http.StatusInternalServerError, "execution_unavailable", "读取 Agent 上下文失败")
		return
	}
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	skills := make([]item, 0, len(meta.Skills))
	for _, skill := range meta.Skills {
		skills = append(skills, item{ID: skill.ID, Name: skill.Name})
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 0, Message: "success", Data: map[string]any{"skills": skills}})
}

// SkillPackage validates a user's selection without exposing download credentials.
func (h *ExecutionHandler) SkillPackage(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	if strings.TrimSpace(userID) == "" {
		writeExecutionError(r, w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if h.contextResolver == nil {
		writeExecutionError(r, w, http.StatusServiceUnavailable, "execution_unavailable", "Skill 包服务不可用")
		return
	}
	snapshot, err := h.contextResolver(r, userID)(r.Context(), "skill", pathvar.Vars(r)["skill_id"])
	if err == nil && snapshot.Package == nil {
		err = localconversation.ErrSkillPackageMissing
	}
	if err == nil && snapshot.Package.ValidatePackage() != nil {
		err = localconversation.ErrSkillPackageInvalid
	}
	if err != nil {
		code, message := executionContextError(err)
		writeExecutionError(r, w, http.StatusBadRequest, code, message)
		return
	}

	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 0, Message: "success", Data: map[string]any{"available": true, "package": snapshot.Package}})
}

func (h *ExecutionHandler) prepareContext(r *http.Request, w http.ResponseWriter, userID, content string, selection localconversation.RequestSelection) (localconversation.PreparedRequestContext, bool) {
	var resolver localconversation.InstructionResolver
	if h.contextResolver != nil {
		resolver = h.contextResolver(r, userID)
	}
	if _, err := protocol.NormalizePermissionMode(selection.PermissionMode); err != nil {
		writeExecutionError(r, w, http.StatusBadRequest, "invalid_permission_mode", "请选择有效的执行权限")
		return localconversation.PreparedRequestContext{}, false
	}
	prepared, err := localconversation.ResolveRequestContext(r.Context(), content, selection, resolver)
	if err != nil {
		code, message := executionContextError(err)
		writeExecutionError(r, w, http.StatusBadRequest, code, message)
		return prepared, false
	}
	return prepared, true
}

func executionAgentLookupError(r *http.Request, s *svc.ServiceContext, id string, err error) error {
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	var count int64
	if queryErr := s.DefaultDB.WithContext(r.Context()).Model(&agentRow{}).Where("id = ? and deleted_at is null", id).Count(&count).Error; queryErr != nil {
		return queryErr
	}
	if count == 0 {
		return localconversation.ErrContextInactive
	}
	return localconversation.ErrContextForbidden
}

func executionContextError(err error) (string, string) {
	code, message := "request_context_unavailable", "资源校验失败，请稍后重试"
	switch {
	case errors.Is(err, localconversation.ErrTooManySkills):
		return "too_many_skills", "手动选择与 Agent 关联的 Skills 去重后最多 8 个，请调整选择或 Agent 配置"
	case errors.Is(err, localconversation.ErrContextForbidden):
		code, message = "resource_forbidden", "当前账号无权使用该资源，请联系资源所有者调整权限"
	case errors.Is(err, localconversation.ErrContextInactive):
		code, message = "resource_inactive", "资源已停用、删除或指令内容无效，请重新选择"
	case errors.Is(err, localconversation.ErrSkillPackageMissing):
		code, message = "skill_package_missing", "Skill 尚未上传完整 ZIP 包，请在 Skill Hub 上传后重试"
	case errors.Is(err, localconversation.ErrSkillPackageInvalid):
		code, message = "skill_package_invalid", "Skill 完整包已失效、为空或超过 20 MiB 限制，请重新上传"
	case errors.Is(err, localconversation.ErrSkillPackageRead):
		code, message = "skill_package_read_failed", "Skill 完整包读取失败，请稍后重试或联系管理员检查存储服务"
	}
	if errors.Is(err, localconversation.ErrAgentSkillUnavailable) {
		if code == "request_context_unavailable" {
			code = "agent_skill_unavailable"
		}
		message = "Agent 关联的 Skill 校验失败：" + message
	}
	return code, message
}

func findExecutionAgent(r *http.Request, s *svc.ServiceContext, id, user string) (*agentRow, error) {
	if s.DefaultDB == nil {
		return nil, errors.New("database not configured")
	}
	var row agentRow
	err := executionAgentScope(r, s.DefaultDB.WithContext(r.Context()).Where("id = ? and deleted_at is null", id), user).First(&row).Error
	return &row, err
}
