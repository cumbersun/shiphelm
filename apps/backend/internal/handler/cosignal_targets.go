package handler

import (
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
)

type researchTargetRow struct {
	RequirementID   string
	RequirementName string
	WorkItemID      string
	WorkItemName    string
	InstanceID      string
	StepID          string
}

func resolveResearchTarget(sc *svc.ServiceContext, r *http.Request, instance, step string) (we.Values, error) {
	return describeResearchTarget(sc, r, instance, step, true)
}
func describeResearchTarget(sc *svc.ServiceContext, r *http.Request, instance, step string, validate bool) (we.Values, error) {
	return logic.NewLifecycleAPILogic(r.Context(), sc).WorkflowExecution("", instance, false, func(rt *we.Runtime) (we.Values, error) {
		var target we.Values
		var err error
		if validate {
			target, err = rt.ResearchTarget(instance, step)
		} else {
			target, err = rt.ResearchTargetOption(instance, step)
		}
		if err != nil {
			return nil, err
		}
		var row researchTargetRow
		err = researchTargetNames(rt.DB, rt.TaskID).Scan(&row).Error
		if err != nil {
			return nil, err
		}
		target["requirementId"] = row.RequirementID
		target["requirementName"] = row.RequirementName
		target["workItemName"] = row.WorkItemName
		target["issuer"] = strings.TrimRight(sc.Config.Cosignal.OAuthIssuer, "/")
		target["subject"], _ = r.Context().Value(ctxkey.UserIDKey).(string)
		return target, nil
	})
}
func cosignalTargets(sc *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req struct {
				InstanceID string `json:"instanceId"`
				StepID     string `json:"stepId"`
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			d.DisallowUnknownFields()
			if d.Decode(&req) != nil || req.InstanceID == "" || req.StepID == "" || len(req.InstanceID) > 128 || len(req.StepID) > 128 {
				writeLifecycleError(r, w, 400, "请选择回传节点")
				return
			}
			target, err := resolveResearchTarget(sc, r, req.InstanceID, req.StepID)
			if err != nil {
				var issue *we.Error
				if errors.As(err, &issue) {
					writeLifecycleError(r, w, issue.Status, issue.Message)
				} else {
					logResearchTargetFailure(r, "binding_validation", err)
					writeLifecycleError(r, w, 503, "目标校验失败，请重试")
				}
				return
			}
			writeLifecycleSuccess(r, w, 200, target)
			return
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if offset < 0 || offset > 100000 || len(q) > 2048 {
			writeLifecycleError(r, w, 400, "查询条件无效")
			return
		}
		search, err := parseCosignalTargetQuery(q, sc.Config.Cosignal.OAuthIssuer)
		if err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		user, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		var rows []researchTargetRow
		query := researchTargetCandidates(sc.DefaultDB.WithContext(r.Context()), user)
		if search.RequirementID != "" {
			query = query.Where("r.id=?", search.RequirementID)
		}
		if search.WorkItemID != "" {
			query = query.Where("w.id=?", search.WorkItemID)
		}
		if search.Text != "" {
			query = query.Where("LOWER(r.title) LIKE ? OR LOWER(w.title) LIKE ?", "%"+strings.ToLower(search.Text)+"%", "%"+strings.ToLower(search.Text)+"%")
		}
		if err := query.Order("r.id,w.id,i.id,s.step_order,s.id").Offset(offset).Limit(101).Scan(&rows).Error; err != nil {
			logResearchTargetFailure(r, "candidate_query", err)
			writeLifecycleError(r, w, 503, "关联目标加载失败")
			return
		}
		more := len(rows) > 100
		if more {
			rows = rows[:100]
		}
		items := []we.Values{}
		api := logic.NewLifecycleAPILogic(r.Context(), sc)
		readable := map[string]bool{}
		parents := map[string]bool{}
		addParent := func(row researchTargetRow) {
			if parents[row.RequirementID] {
				return
			}
			parents[row.RequirementID] = true
			items = append(items, we.Values{"requirementId": row.RequirementID, "requirementName": row.RequirementName, "issuer": strings.TrimRight(sc.Config.Cosignal.OAuthIssuer, "/"), "subject": user, "canDeliver": false})
		}
		// An explicitly linked readable requirement must survive an empty or inaccessible task list.
		if search.RequirementID != "" {
			if err := api.EnsureRequirementReadable(search.RequirementID); err != nil {
				if errors.Is(err, logic.ErrAgentRequirementPermissionDenied) {
					writeLifecycleError(r, w, 403, "没有权限访问该需求")
				} else {
					writeLifecycleCause(r, w, 503, err)
				}
				return
			}
			readable[search.RequirementID] = true
			var parent researchTargetRow
			if err := sc.DefaultDB.WithContext(r.Context()).Table("requirements").Select("id AS requirement_id,title AS requirement_name").Where("id=? AND deleted_at IS NULL", search.RequirementID).Scan(&parent).Error; err != nil {
				writeLifecycleCause(r, w, 503, err)
				return
			}
			if parent.RequirementID != "" {
				addParent(parent)
			}
		}
		for _, row := range rows {
			allowed, known := readable[row.RequirementID]
			if !known {
				err := api.EnsureRequirementReadable(row.RequirementID)
				if err != nil && !errors.Is(err, logic.ErrAgentRequirementPermissionDenied) {
					logResearchTargetFailure(r, "requirement_permission", err)
					writeLifecycleError(r, w, 503, "需求权限校验失败，请重试")
					return
				}
				allowed = err == nil
				readable[row.RequirementID] = allowed
			}
			if !allowed {
				continue
			}
			addParent(row)
			if row.WorkItemID == "" {
				continue
			}
			if row.InstanceID == "" || row.StepID == "" {
				items = append(items, we.Values{"requirementId": row.RequirementID, "requirementName": row.RequirementName, "workItemId": row.WorkItemID, "workItemName": row.WorkItemName, "issuer": strings.TrimRight(sc.Config.Cosignal.OAuthIssuer, "/"), "subject": user, "canDeliver": false, "restriction": "该工作项尚无可展示的流程节点，请先在 Codrive 配置并启动流程"})
				continue
			}
			target, err := describeResearchTarget(sc, r, row.InstanceID, row.StepID, false)
			if err != nil {
				var issue *we.Error
				if errors.As(err, &issue) && (issue.Status == 403 || issue.Status == 404) {
					continue
				}
				logResearchTargetFailure(r, "candidate_validation", err)
				writeLifecycleError(r, w, 503, "流程节点加载失败，请重试")
				return
			}
			items = append(items, target)
		}
		writeLifecycleSuccess(r, w, 200, we.Values{"items": items, "hasMore": more, "nextOffset": offset + len(rows)})
	}
}

func researchTargetCandidates(db *gorm.DB, user string) *gorm.DB {
	return db.Table("requirements r").Select("r.id AS requirement_id,r.title AS requirement_name,w.id AS work_item_id,w.title AS work_item_name,i.id AS instance_id,s.id AS step_id").Joins("LEFT JOIN work_items w ON w.requirement_id=r.id::text AND w.assignee_user_id=? AND w.deleted_at IS NULL AND w.work_item_type='requirement' AND w.workflow_publication_id IS NOT NULL", user).Joins("LEFT JOIN workflow_execution_instances i ON i.work_item_id=w.id AND i.round_no=(SELECT MAX(current_i.round_no) FROM workflow_execution_instances current_i WHERE current_i.work_item_id=w.id)").Joins("LEFT JOIN workflow_execution_steps s ON s.instance_id=i.id").Where("r.deleted_at IS NULL")
}
func researchTargetNames(db *gorm.DB, task string) *gorm.DB {
	return db.Table("work_items w").Select("w.id AS work_item_id,w.title AS work_item_name,r.id AS requirement_id,r.title AS requirement_name").Joins("JOIN requirements r ON r.id::text=w.requirement_id").Where("w.id=?", task)
}

func logResearchTargetFailure(r *http.Request, stage string, err error) {
	var dbErr interface{ SQLState() string }
	state := "unknown"
	if errors.As(err, &dbErr) {
		state = dbErr.SQLState()
	}
	logx.WithContext(r.Context()).Errorf("Cosignal target lookup failed: stage=%s sql_state=%s", stage, state)
}
