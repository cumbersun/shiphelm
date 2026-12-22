package handler

import (
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
	"io"
	"net/http"
)

// WorkflowExecutionHandler is deliberately separate from configuration handlers.
func WorkflowExecutionHandler(sc *svc.ServiceContext, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentWorkflowUserID(r) == "" {
			writeLifecycleError(r, w, 401, "请先登录")
			return
		}
		vars := pathvar.Vars(r)
		id := vars["id"]
		stepID := vars["stepId"]
		if _, err := uuid.Parse(id); err != nil {
			writeLifecycleError(r, w, 400, "无效的 UUID")
			return
		}
		if stepID != "" {
			if _, err := uuid.Parse(stepID); err != nil {
				writeLifecycleError(r, w, 400, "无效步骤 UUID")
				return
			}
		}
		taskID, instanceID := "", id
		if action == "task" || action == "create" || action == "restart" || action == "manual-view" || action == "manual-complete" {
			taskID = id
			instanceID = ""
		}
		decode := func(v any) error {
			d := json.NewDecoder(io.LimitReader(r.Body, 256*1024+1))
			d.DisallowUnknownFields()
			if err := d.Decode(v); err != nil {
				return &we.Error{Status: 400, Code: "INVALID_REQUEST", Message: "请求格式不正确"}
			}
			var trailing any
			if d.Decode(&trailing) != io.EOF {
				return &we.Error{Status: 400, Code: "INVALID_REQUEST", Message: "请求包含多余内容"}
			}
			return nil
		}
		write := r.Method != http.MethodGet
		execution := logic.NewLifecycleAPILogic(r.Context(), sc)
		execute := execution.WorkflowExecution
		if action == "task" {
			execute = func(taskID, _ string, _ bool, fn func(*we.Runtime) (we.Values, error)) (we.Values, error) {
				return execution.WorkflowTask(taskID, fn)
			}
		}
		result, err := execute(taskID, instanceID, write, func(rt *we.Runtime) (we.Values, error) {
			if action == "task" {
				i, err := rt.Latest()
				if err != nil {
					return nil, err
				}
				var p any
				if rt.Publication.ID != "" {
					p = rt.Publication
				}
				update, e := rt.AvailableUpdate()
				if e != nil {
					return nil, e
				}
				history, e := rt.History()
				if e != nil {
					return nil, e
				}
				view := we.Values{"workItemId": id, "taskStatus": rt.TaskStatus, "publication": p, "instance": i, "update": update, "history": history}
				if i == nil {
					forms, err := rt.ConfiguredForms()
					if err != nil {
						return nil, err
					}
					if forms != nil {
						view["configuredForms"] = forms
					}
				}
				return view, nil
			}
			if rt.Publication.ID == "" {
				return nil, &we.Error{Status: 409, Code: "WORKFLOW_NOT_ASSOCIATED", Message: "任务未关联 Workflow 发布版本"}
			}
			switch action {
			case "research-materials":
				var req we.ResearchDeliveryRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.RegisterResearchMaterials(id, stepID, req)
			case "research-delivery-status":
				var receipt we.ResearchDelivery
				if err := rt.DB.Where("id=? AND user_id=? AND instance_id=? AND step_id=?", vars["deliveryId"], rt.ActorID, id, stepID).First(&receipt).Error; err != nil {
					return nil, &we.Error{Status: 404, Code: "NOT_FOUND", Message: "回传记录不存在"}
				}
				return receipt.Response, nil
			case "research-launch":
				appConfig, configErr := readCosignalAppConfig(sc.Config.Cosignal)
				if configErr != nil {
					return nil, &we.Error{Status: 503, Code: "APP_CONFIG_INVALID", Message: configErr.Error()}
				}
				var req struct {
					ExpectedInputRevision int64 `json:"expectedInputRevision"`
				}
				if err := decode(&req); err != nil {
					return nil, err
				}
				launch, err := rt.CreateResearchLaunch(id, stepID, req.ExpectedInputRevision)
				if err != nil {
					return nil, err
				}
				return we.Values{"appConfig": appConfig, "launchId": launch.ID, "launchUrl": appConfig.LaunchURL(launch.Ticket), "expiresAt": launch.ExpiresAt, "downloadPageUrl": cosignalDownloadPath}, nil
			case "research-launch-status":
				return rt.ResearchLaunchStatus(id, stepID, vars["launchId"])
			case "manual-view":
				return rt.ManualCompletionView()
			case "manual-complete":
				var req we.ManualCompletionRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.CompleteManually(req)

			case "restart":
				var req we.RestartRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.Restart(req)
			case "create":
				var req struct {
					ClientRequestID string `json:"clientRequestId"`
				}
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.Create(req.ClientRequestID)
			case "instance":
				var i we.Instance
				if e := rt.DB.Where("id=? AND work_item_id=?", id, rt.TaskID).First(&i).Error; e != nil {
					return nil, e
				}
				if e := rt.DB.Where("instance_id=?", id).Order("step_order").Find(&i.Steps).Error; e != nil {
					return nil, e
				}
				raw, e := json.Marshal(i)
				if e != nil {
					return nil, e
				}
				var view we.Values
				_ = json.Unmarshal(raw, &view)
				view["publication"], view["instance"], view["workItemId"] = rt.Publication, i, rt.TaskID
				return view, nil
			case "step":
				view, e := rt.Detail(id, stepID)
				if e == nil {
					if researchStepView(view) {
						return view, nil
					}
					if view["readOnly"] != true && view["step"].(*we.Step).Status == "READY" {
						config, resolveErr := resolveWorkflowAgentReferences(r.Context(), view["config"].(we.Node), platformInstructionResolver(r, sc, currentWorkflowUserID(r)))
						if resolveErr != nil {
							code, message := executionContextError(resolveErr)
							return nil, &we.Error{Status: 400, Code: code, Message: message}
						}
						view["config"] = config
					}
					view["aiAvailable"] = true
					var latestRun struct{ Status string }
					if e = rt.DB.Table("local_conversation_runs r").Select("r.status").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("c.workflow_step_id=?", stepID).Order("r.workflow_request_sequence DESC").Limit(1).Scan(&latestRun).Error; e != nil {
						return nil, e
					}
					view["executionStatus"] = latestRun.Status
					var projection struct {
						RunID          string           `json:"runId" gorm:"column:id"`
						Issues         []we.OutputIssue `json:"issues,omitempty" gorm:"-"`
						SavedOutputIDs []string         `json:"savedOutputIds,omitempty" gorm:"-"`
						RepairState    string           `json:"repairState,omitempty" gorm:"-"`
						RepairMessage  string           `json:"repairMessage,omitempty" gorm:"-"`
						Status         string           `json:"status" gorm:"column:workflow_projection_status"`
						Error          *string          `json:"error" gorm:"column:workflow_projection_error"`
					}
					e = rt.DB.Table("local_conversation_runs r").Select("r.id,r.workflow_projection_status,r.workflow_projection_error").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("c.workflow_step_id=? AND r.status='completed'", stepID).Order("r.workflow_request_sequence DESC").Limit(1).Scan(&projection).Error
					if e == nil && projection.Status != "" {
						var receipt we.DocumentProjection
						if err := rt.DB.Where("id=? AND workflow_projection_issues IS NOT NULL", projection.RunID).Find(&receipt).Error; err != nil {
							return nil, err
						}
						projection.Issues, projection.SavedOutputIDs = receipt.Issues, receipt.SavedOutputIDs
						projection.RepairState, projection.RepairMessage = receipt.RepairState, receipt.RepairMessage
						if receipt.RepairRunID != nil && receipt.RepairState == "QUEUED" {
							var repair struct{ Status string }
							if err := rt.DB.Table("local_conversation_runs").Where("id=?", *receipt.RepairRunID).Take(&repair).Error; err != nil {
								return nil, err
							}
							switch repair.Status {
							case "failed", "cancelled", "interrupted":
								projection.RepairState = "FAILED"
								projection.RepairMessage = "自动格式修复未完成，请继续对话处理"
							}
						}
						view["aiProjection"] = projection
					}
				}
				return view, e
			case "init":
				var req struct {
					ExpectedInputRevision int64 `json:"expectedInputRevision"`
				}
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.Init(id, stepID, req.ExpectedInputRevision)
			case "patch":
				var req we.PatchRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.Patch(id, stepID, req)
			case "reprocess":
				var req we.ReprocessRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.Reprocess(id, stepID, req)
			case "adopt":
				var req we.AdoptFormRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.AdoptForm(id, stepID, req)
			case "save":
				var req we.SaveFormRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.SaveForm(id, stepID, req)
			case "refresh":
				var req we.RefreshRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.Refresh(id, stepID, req)

			case "review-select":
				var req we.ReviewSelectionRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.SelectReviewDocuments(id, stepID, req)
			case "document-revoke":
				var req we.RevokePublicationRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.RevokePublication(id, stepID, req)
			case "document-publication":
				var req we.PublishBrowserDocumentRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.PublishBrowserDocument(id, stepID, req)
			case "document-add":
				var req we.AddDocumentRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.AddDocument(id, stepID, req)
			case "document-register":
				var req we.RegisterDocumentRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.RegisterDocument(id, stepID, req)
			case "document-select":
				var req we.SelectDocumentRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.SelectDocument(id, stepID, req)
			case "document-confirm":
				var req we.ConfirmDocumentsRequest
				if err := decode(&req); err != nil {
					return nil, err
				}
				return rt.ConfirmDocuments(id, stepID, req)
			case "document-content":
				ref := we.MaterialRef{OutputRecordID: r.URL.Query().Get("outputRecordId"), MaterialID: r.URL.Query().Get("materialId"), ContentVersion: r.URL.Query().Get("contentVersion")}
				if uuid.Validate(ref.OutputRecordID) != nil || uuid.Validate(ref.MaterialID) != nil {
					return nil, &we.Error{Status: 400, Code: "INVALID_MATERIAL", Message: "无效文档引用"}
				}
				body, err := rt.DocumentContent(id, stepID, ref)
				return we.Values{"content": body}, err
			case "confirm":
				var req struct {
					we.ConfirmRequest
					ConfirmedMaterials []json.RawMessage `json:"confirmedMaterials,omitempty"`
				}
				if err := decode(&req); err != nil {
					return nil, err
				}
				if len(req.ConfirmedMaterials) > 0 {
					return nil, &we.Error{Status: 422, Code: "UNSUPPORTED_MATERIALS", Message: "本期仅支持字段表单"}
				}
				return rt.Confirm(id, stepID, req.ConfirmRequest)
			}
			return nil, &we.Error{Status: 404, Code: "NOT_FOUND", Message: "接口不存在"}
		})
		if err != nil {
			writeWorkflowActionError(r, w, err, action, id, stepID)
			return
		}
		status := http.StatusOK
		if action == "create" {
			status = http.StatusCreated
		}
		writeLifecycleSuccess(r, w, status, result)
	}
}

func writeWorkflowActionError(r *http.Request, w http.ResponseWriter, err error, action, id, stepID string) {
	status, code, message := 500, "INTERNAL_ERROR", "Workflow 操作失败，请稍后重试"
	var business *we.Error
	if errors.As(err, &business) {
		status, code, message = business.Status, business.Code, business.Message
	} else if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, model.ErrNotFound) {
		status, code, message = 404, "NOT_FOUND", "任务或步骤不存在"
	} else if errors.Is(err, logic.ErrRequirementCompleted) || errors.Is(err, logic.ErrRequirementTerminated) {
		status, code, message = 409, "REQUIREMENT_NOT_MUTABLE", err.Error()
	}
	for _, candidate := range []struct {
		cause error
		code  string
	}{
		{logic.ErrWorkItemWorkflowReopen, "WORKFLOW_REOPEN_REQUIRED"},
		{logic.ErrWorkItemWorkflowCompletion, "WORKFLOW_CONFIRMATION_REQUIRED"},
		{logic.ErrWorkItemMutationConflict, "WORK_ITEM_CONFLICT"},
		{logic.ErrWorkItemRequirementCompleted, "REQUIREMENT_NOT_MUTABLE"},
		{logic.ErrAcceptanceReportRequiredForCompletion, "ACCEPTANCE_REPORT_REQUIRED"},
	} {
		if errors.Is(err, candidate.cause) {
			status, code, message = http.StatusConflict, candidate.code, candidate.cause.Error()
			break
		}
	}
	if status == http.StatusInternalServerError {
		logx.WithContext(r.Context()).Errorf("workflow action=%s instance=%s step=%s: %v", action, id, stepID, err)
	}
	details := map[string]any{"error_code": code}
	if business != nil && len(business.Conflicts) > 0 {
		details["conflicts"] = business.Conflicts
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": status, "message": message, "data": details})
}
