// Redeems an opaque ticket using delegated identity and existing workflow object permissions.
// @owner Codrive
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/cosignalauth"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"net/http"
	"strings"
)

func redeemCosignalLaunch(sc *svc.ServiceContext, auth *cosignalauth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		bearer := r.Header.Get("Authorization")
		if !strings.HasPrefix(bearer, "Bearer ") {
			writeLifecycleError(r, w, 401, "请重新授权")
			return
		}
		identity, err := auth.Authenticate(r.Context(), strings.TrimPrefix(bearer, "Bearer "), "workflow:write")
		if err != nil {
			writeLifecycleError(r, w, 401, "请重新授权")
			return
		}
		var req struct {
			Ticket string `json:"ticket"`
		}
		if err = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeLifecycleError(r, w, 400, "请求格式不正确")
			return
		}
		launch, err := we.FindResearchLaunch(r.Context(), we.NewRedisResearchLaunchStore(sc.Redis), req.Ticket, identity.UserID)
		if err != nil {
			var issue *we.Error
			if errors.As(err, &issue) {
				writeLifecycleError(r, w, issue.Status, issue.Message)
			} else {
				writeLifecycleError(r, w, 503, "任务打开凭证服务暂不可用")
			}
			return
		}
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, identity.UserID)
		result, err := logic.NewLifecycleAPILogic(ctx, sc).WorkflowExecution("", launch.InstanceID, true, func(rt *we.Runtime) (we.Values, error) {
			bound, err := rt.RedeemResearchLaunch(req.Ticket)
			if err != nil {
				return nil, err
			}
			return researchLaunchBinding(rt, bound, identity.Issuer, identity.UserID)
		})
		if err != nil {
			var issue *we.Error
			if errors.As(err, &issue) {
				writeLifecycleError(r, w, issue.Status, issue.Message)
			} else {
				writeLifecycleError(r, w, 500, "打开请求兑换失败")
			}
			return
		}
		writeLifecycleSuccess(r, w, 200, result)
	}
}

func cosignalDelegated(auth *cosignalauth.Service, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		value := r.Header.Get("Authorization")
		if !strings.HasPrefix(value, "Bearer ") {
			writeLifecycleError(r, w, 401, "请重新授权")
			return
		}
		identity, err := auth.Authenticate(r.Context(), strings.TrimPrefix(value, "Bearer "), "workflow:write")
		if err != nil {
			writeLifecycleError(r, w, 401, "请重新授权")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, identity.UserID)))
	}
}

func researchLaunchBinding(rt *we.Runtime, bound we.ResearchLaunch, issuer, subject string) (we.Values, error) {
	var row researchTargetRow
	if err := researchTargetNames(rt.DB, rt.TaskID).Scan(&row).Error; err != nil {
		return nil, err
	}
	return we.Values{"bindingKey": bound.BindingKey, "issuer": issuer, "subject": subject, "requirementId": row.RequirementID, "requirementName": row.RequirementName, "workItemId": bound.WorkItemID, "instanceId": bound.InstanceID, "stepId": bound.StepID, "expectedInputRevision": bound.InputRevision, "outputIds": []string{"report", "evidence-images"}}, nil
}
