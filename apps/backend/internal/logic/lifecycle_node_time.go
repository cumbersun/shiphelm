package logic

import (
	"database/sql"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

func ensureRequirementNodeLifecycleTimes(node *model.RequirementNodes, status string, now time.Time) {
	if node == nil {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	switch strings.TrimSpace(status) {
	case string(types.LifecycleCardStatusActive):
		if !node.StartedAt.Valid {
			node.StartedAt = sql.NullTime{Time: now, Valid: true}
		}
	case string(types.LifecycleCardStatusDone), string(types.LifecycleCardStatusSkipped):
		if !node.CompletedAt.Valid {
			node.CompletedAt = sql.NullTime{Time: now, Valid: true}
		}
		if !node.StartedAt.Valid {
			node.StartedAt = sql.NullTime{Time: node.CompletedAt.Time, Valid: true}
		}
	}
}
