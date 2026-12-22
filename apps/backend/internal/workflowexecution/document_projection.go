package workflowexecution

import (
	"time"
)

type DocumentProjection struct {
	RunID          string        `gorm:"column:id;primaryKey" json:"runId"`
	InputRevision  int64         `gorm:"column:workflow_input_revision" json:"-"`
	Issues         []OutputIssue `gorm:"column:workflow_projection_issues;serializer:json" json:"issues"`
	SavedOutputIDs []string      `gorm:"column:workflow_saved_output_ids;serializer:json" json:"savedOutputIds"`
	RepairState    string        `gorm:"column:workflow_repair_state" json:"repairState"`
	RepairRunID    *string       `gorm:"column:workflow_repair_run_id" json:"repairRunId,omitempty"`
	RepairMessage  string        `gorm:"column:workflow_repair_message" json:"repairMessage,omitempty"`
	CreatedAt      time.Time     `json:"-"`
}

func (DocumentProjection) TableName() string { return "local_conversation_runs" }

type registrationError struct{ message string }

func (e *registrationError) Error() string { return e.message }

func outputName(n Node, id string) string {
	for _, d := range n.Outputs {
		if d.ID == id {
			return d.Name
		}
	}
	return ""
}
func documentUpdateErrorMessage(err error) string {
	switch err.Error() {
	case "update target missing":
		return "materialId 对应的更新目标不存在，请刷新后重新选择"
	case "stale or repeated update":
		return "expectedContentVersion 已过期或重复更新同一材料，请刷新后重试"
	case "protected file must be copied before editing":
		return "已确认或被引用的文件需复制到新路径，保留原文件历史"
	case "mutable update must reuse original file":
		return "更新当前文件必须复用原 localFileRef.relativePath"
	case "too many document versions":
		return "材料历史版本已达到 64 条上限"
	default:
		return "localFileRef.relativePath 已被占用，请检查新建或更新目标"
	}
}
