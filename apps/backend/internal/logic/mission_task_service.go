package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

// missionTaskInserter 只暴露 requirement_tasks 的插入能力。
// 避免测试去实现 RequirementTasksModel 里未导出的 withSession。
type missionTaskInserter interface {
	Insert(ctx context.Context, data *model.RequirementTasks) (sql.Result, error)
}

// MissionTaskService 给临时任务创建本地执行任务。
// 新入口：POST /api/missions/:id/tasks。不改历史 POST /api/tasks。
type MissionTaskService struct {
	ctx          context.Context
	svcCtx       *svc.ServiceContext
	taskInserter missionTaskInserter
}

func NewMissionTaskService(ctx context.Context, svcCtx *svc.ServiceContext) *MissionTaskService {
	return &MissionTaskService{ctx: ctx, svcCtx: svcCtx}
}

func (s *MissionTaskService) withTaskInserter(inserter missionTaskInserter) *MissionTaskService {
	s.taskInserter = inserter
	return s
}

func (s *MissionTaskService) requirementTaskInserter() missionTaskInserter {
	if s.taskInserter != nil {
		return s.taskInserter
	}
	if s.svcCtx == nil {
		return nil
	}
	return s.svcCtx.RequirementTasksModel
}

func (s *MissionTaskService) Create(missionID string, req types.CreateMissionTaskRequest) (*types.CreateTaskData, error) {
	missionID = strings.TrimSpace(missionID)
	if missionID == "" {
		return nil, fmt.Errorf("%w: mission id is required", ErrMissionInvalidInput)
	}
	if s.svcCtx == nil || s.svcCtx.TaskOwnerBindingModel == nil {
		return nil, fmt.Errorf("task owner binding model not configured")
	}
	inserter := s.requirementTaskInserter()
	if inserter == nil {
		return nil, fmt.Errorf("requirement tasks model not configured")
	}
	if err := NewMissionArtifactService(s.ctx, s.svcCtx).ensureMissionReadable(missionID); err != nil {
		return nil, err
	}

	agentIDs := normalizeOrderedAgentIDs(req.AgentIDs)
	skillIDs := []string{}
	if len(agentIDs) == 0 && len(req.SkillIDs) > 0 {
		skillIDs = append([]string(nil), req.SkillIDs...)
	}

	now := time.Now()
	taskID := uuid.New().String()
	taskNo := fmt.Sprintf("TASK-M-%s-%s", now.Format("20060102"), uuid.New().String()[:6])

	inputPayload := map[string]any{
		"skillIds": skillIDs,
		"agentIds": agentIDs,
	}
	if len(agentIDs) > 0 {
		delete(inputPayload, "skillIds")
	}
	inputPayloadText := "{}"
	if b, err := json.Marshal(inputPayload); err == nil {
		inputPayloadText = string(b)
	}

	extraMap := map[string]any{
		"skillIds":       skillIDs,
		"agentIds":       agentIDs,
		"launchPlatform": strings.TrimSpace(req.LaunchPlatform),
	}
	extraText := "{}"
	if b, err := json.Marshal(extraMap); err == nil {
		extraText = string(b)
	}

	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		if len(skillIDs) > 0 {
			prompt = fmt.Sprintf("run skills %s for mission %s", strings.Join(skillIDs, ","), missionID)
		} else if len(agentIDs) > 0 {
			prompt = fmt.Sprintf("run agents %s for mission %s", strings.Join(agentIDs, ","), missionID)
		} else {
			prompt = fmt.Sprintf("run task for mission %s", missionID)
		}
	}
	triggerSource := strings.TrimSpace(req.TriggerSource)
	if triggerSource == "" {
		triggerSource = "USER"
	}
	actorID, _ := GetUserIDFromCtx(s.ctx)
	actorID = strings.TrimSpace(actorID)

	// requirement / work_item / node 全部留空：执行实体仍用 requirement_tasks，
	// 业务归属只写 task_owner_bindings，不往该表加 mission_id。
	task := &model.RequirementTasks{
		Id:                taskID,
		TaskNo:            taskNo,
		RequirementId:     sql.NullString{},
		RequirementNodeId: sql.NullString{},
		WorkItemId:        sql.NullString{},
		TaskType:          "EXECUTE_SKILL",
		Prompt:            prompt,
		InputPayload:      inputPayloadText,
		ResultSummary:     "{}",
		GeneratedMaterial: "[]",
		Status:            "pending",
		TriggerSource:     triggerSource,
		CreatedAt:         now,
		UpdatedAt:         now,
		Extra:             extraText,
	}
	if actorID != "" {
		task.CreatedBy = sql.NullString{String: actorID, Valid: true}
		task.UpdatedBy = sql.NullString{String: actorID, Valid: true}
		task.TriggeredByUserId = sql.NullString{String: actorID, Valid: true}
		task.AssigneeUserId = sql.NullString{String: actorID, Valid: true}
	}
	if _, err := inserter.Insert(s.ctx, task); err != nil {
		return nil, err
	}

	// 创建执行任务只写 task 归属，不写 artifacts_owner_bindings（此时还没有物料）。
	if err := ensureTaskOwnerBinding(s.ctx, s.svcCtx, task.Id, taskOwnerTypeMission, missionID); err != nil {
		return nil, err
	}

	return &types.CreateTaskData{
		Id:     taskID,
		TaskNo: taskNo,
		Status: "pending",
	}, nil
}
