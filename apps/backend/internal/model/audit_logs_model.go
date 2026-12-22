package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ AuditLogsModel = (*customAuditLogsModel)(nil)

type (
	AuditLogsModel interface {
		auditLogsModel
		FindList(ctx context.Context, filter AuditLogsFilter, offset, limit int) ([]*AuditLogs, error)
		Count(ctx context.Context, filter AuditLogsFilter) (int64, error)
		FindByAgentActionID(ctx context.Context, actionID, actorID string) (*AuditLogs, error)
		// FindByAgentIdempotencyKey T57（P0-2）：单条写路径的内容哈希幂等键查重，
		// 与 FindByAgentActionID 同一手法（JSON 字段等值查询 + actor 域隔离），
		// 只是查的键不同——批量工具已有 import_batch_id 走的是 resource_id 精确列，
		// 单条写工具没有专属列，复用 context JSON 字段是这份代码里已验证过的既有模式。
		//
		// since 是时间下界（created_at > since）；传零值表示不设下界。改状态类工具靠它把
		// "永久重放"收成窗口重放，创建类工具传零值维持原语义。
		FindByAgentIdempotencyKey(ctx context.Context, idempotencyKey, actorID string, since time.Time) (*AuditLogs, error)
		// HasResourceAuditAfter 判断某个资源在 after 之后有没有任何审计记录（不限来源：
		// UI 写入、Agent 写入、失败尝试都算）。幂等重放前用它判断"原记录之后这个对象
		// 有没有被动过"——动过就说明重放的那份结果已经不代表当前状态。
		HasResourceAuditAfter(ctx context.Context, resourceType, resourceID string, after time.Time) (bool, error)
		// FindAgentActionsByBatchToken F28：按批次票捞回这一批已落库的写动作，供整批
		// 收口时凑汇总通知的清单（F25 改成 subagent 逐条建单后，后端一次只看得到一条）。
		FindAgentActionsByBatchToken(ctx context.Context, batchToken, actorID string, limit int) ([]*AuditLogs, error)
	}

	customAuditLogsModel struct {
		*defaultAuditLogsModel
	}

	AuditLogsFilter struct {
		ResourceType string
		ResourceID   string
		// ResourceIDPrefix：按 resource_id 前缀匹配（T28 批次号前缀召回）。resource_id 是 uuid 列，
		// 必须转成 text 再 LIKE。调用方只允许传 hex/连字符，不含 LIKE 通配符。
		ResourceIDPrefix string
		RequirementID    string
		ActionID         string
		ActionType       string
		ActorID          string
		CreatedAtStart   int64
		CreatedAtEnd     int64
	}
)

func NewAuditLogsModel(conn sqlx.SqlConn) AuditLogsModel {
	return &customAuditLogsModel{
		defaultAuditLogsModel: newAuditLogsModel(conn),
	}
}

func (m *customAuditLogsModel) FindByAgentActionID(ctx context.Context, actionID, actorID string) (*AuditLogs, error) {
	query := fmt.Sprintf("select %s from %s where context ->> 'actionId' = $1 and actor_id = $2 order by created_at desc limit 1", auditLogsRows, m.table)
	var row AuditLogs
	err := m.conn.QueryRowCtx(ctx, &row, query, actionID, actorID)
	switch err {
	case nil:
		return &row, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customAuditLogsModel) FindByAgentIdempotencyKey(ctx context.Context, idempotencyKey, actorID string, since time.Time) (*AuditLogs, error) {
	query := fmt.Sprintf("select %s from %s where context ->> 'idempotencyKey' = $1 and actor_id = $2 and created_at > $3 order by created_at desc limit 1", auditLogsRows, m.table)
	var row AuditLogs
	err := m.conn.QueryRowCtx(ctx, &row, query, idempotencyKey, actorID, since)
	switch err {
	case nil:
		return &row, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customAuditLogsModel) HasResourceAuditAfter(ctx context.Context, resourceType, resourceID string, after time.Time) (bool, error) {
	query := fmt.Sprintf("select exists(select 1 from %s where resource_type = $1 and resource_id = $2 and created_at > $3)", m.table)
	var found bool
	if err := m.conn.QueryRowCtx(ctx, &found, query, resourceType, resourceID, after); err != nil {
		return false, err
	}
	return found, nil
}

// FindAgentActionsByBatchToken F28：按批次票捞出这一批里已经落库的 Agent 写动作，
// 供整批收口时凑出汇总通知的清单。按 created_at 升序返回，让汇总里的顺序与建单顺序一致。
//
// 与 FindByAgentIdempotencyKey 同一套写法（JSONB ->> 取 context 字段），不另起一种查询风格。
// actor_id 一并过滤：批次票本来就绑用户，这里再收一道，防止串批。
func (m *customAuditLogsModel) FindAgentActionsByBatchToken(ctx context.Context, batchToken, actorID string, limit int) ([]*AuditLogs, error) {
	if limit <= 0 {
		limit = 100
	}
	query := fmt.Sprintf("select %s from %s where context ->> 'batchToken' = $1 and actor_id = $2 order by created_at asc limit %d", auditLogsRows, m.table, limit)
	var rows []*AuditLogs
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, batchToken, actorID); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customAuditLogsModel) FindList(ctx context.Context, filter AuditLogsFilter, offset, limit int) ([]*AuditLogs, error) {
	conditions := []string{"1=1"}
	args := []any{}
	argIdx := 1

	if filter.ResourceType != "" {
		conditions = append(conditions, fmt.Sprintf("resource_type = $%d", argIdx))
		args = append(args, filter.ResourceType)
		argIdx++
	}
	if filter.ResourceID != "" {
		conditions = append(conditions, fmt.Sprintf("resource_id = $%d", argIdx))
		args = append(args, filter.ResourceID)
		argIdx++
	}
	if filter.ResourceIDPrefix != "" {
		conditions = append(conditions, fmt.Sprintf("resource_id::text LIKE $%d", argIdx))
		args = append(args, filter.ResourceIDPrefix+"%")
		argIdx++
	}
	if filter.RequirementID != "" {
		conditions = append(conditions, fmt.Sprintf("(context ->> 'requirementId' = $%d OR (resource_type = 'REQUIREMENT' AND resource_id::text = $%d) OR (resource_type = 'NODE' AND resource_id::text IN (SELECT id::text FROM requirement_nodes WHERE requirement_id::text = $%d AND deleted_at IS NULL)) OR (resource_type = 'WORK_ITEM' AND resource_id::text IN (SELECT id::text FROM work_items WHERE requirement_id::text = $%d AND deleted_at IS NULL)) OR (resource_type = 'BUG' AND resource_id::text IN (SELECT id::text FROM bugs WHERE requirement_id::text = $%d AND deleted_at IS NULL)))", argIdx, argIdx, argIdx, argIdx, argIdx))
		args = append(args, filter.RequirementID)
		argIdx++
	}
	if filter.ActionID != "" {
		conditions = append(conditions, fmt.Sprintf("context ->> 'actionId' = $%d", argIdx))
		args = append(args, filter.ActionID)
		argIdx++
	}
	if filter.ActionType != "" {
		conditions = append(conditions, fmt.Sprintf("action_type = $%d", argIdx))
		args = append(args, filter.ActionType)
		argIdx++
	}
	if filter.ActorID != "" {
		conditions = append(conditions, fmt.Sprintf("actor_id = $%d", argIdx))
		args = append(args, filter.ActorID)
		argIdx++
	}
	if filter.CreatedAtStart > 0 {
		conditions = append(conditions, fmt.Sprintf("created_at >= to_timestamp($%d)", argIdx))
		args = append(args, filter.CreatedAtStart)
		argIdx++
	}
	if filter.CreatedAtEnd > 0 {
		conditions = append(conditions, fmt.Sprintf("created_at <= to_timestamp($%d)", argIdx))
		args = append(args, filter.CreatedAtEnd)
		argIdx++
	}

	where := strings.Join(conditions, " AND ")
	query := fmt.Sprintf("select %s from %s where %s order by created_at desc limit %d offset %d", auditLogsRows, m.table, where, limit, offset)

	var rows []*AuditLogs
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customAuditLogsModel) Count(ctx context.Context, filter AuditLogsFilter) (int64, error) {
	conditions := []string{"1=1"}
	args := []any{}
	argIdx := 1

	if filter.ResourceType != "" {
		conditions = append(conditions, fmt.Sprintf("resource_type = $%d", argIdx))
		args = append(args, filter.ResourceType)
		argIdx++
	}
	if filter.ResourceID != "" {
		conditions = append(conditions, fmt.Sprintf("resource_id = $%d", argIdx))
		args = append(args, filter.ResourceID)
		argIdx++
	}
	if filter.ResourceIDPrefix != "" {
		conditions = append(conditions, fmt.Sprintf("resource_id::text LIKE $%d", argIdx))
		args = append(args, filter.ResourceIDPrefix+"%")
		argIdx++
	}
	if filter.RequirementID != "" {
		conditions = append(conditions, fmt.Sprintf("(context ->> 'requirementId' = $%d OR (resource_type = 'REQUIREMENT' AND resource_id::text = $%d) OR (resource_type = 'NODE' AND resource_id::text IN (SELECT id::text FROM requirement_nodes WHERE requirement_id::text = $%d AND deleted_at IS NULL)) OR (resource_type = 'WORK_ITEM' AND resource_id::text IN (SELECT id::text FROM work_items WHERE requirement_id::text = $%d AND deleted_at IS NULL)) OR (resource_type = 'BUG' AND resource_id::text IN (SELECT id::text FROM bugs WHERE requirement_id::text = $%d AND deleted_at IS NULL)))", argIdx, argIdx, argIdx, argIdx, argIdx))
		args = append(args, filter.RequirementID)
		argIdx++
	}
	if filter.ActionID != "" {
		conditions = append(conditions, fmt.Sprintf("context ->> 'actionId' = $%d", argIdx))
		args = append(args, filter.ActionID)
		argIdx++
	}
	if filter.ActionType != "" {
		conditions = append(conditions, fmt.Sprintf("action_type = $%d", argIdx))
		args = append(args, filter.ActionType)
		argIdx++
	}
	if filter.ActorID != "" {
		conditions = append(conditions, fmt.Sprintf("actor_id = $%d", argIdx))
		args = append(args, filter.ActorID)
		argIdx++
	}
	if filter.CreatedAtStart > 0 {
		conditions = append(conditions, fmt.Sprintf("created_at >= to_timestamp($%d)", argIdx))
		args = append(args, filter.CreatedAtStart)
		argIdx++
	}
	if filter.CreatedAtEnd > 0 {
		conditions = append(conditions, fmt.Sprintf("created_at <= to_timestamp($%d)", argIdx))
		args = append(args, filter.CreatedAtEnd)
		argIdx++
	}

	where := strings.Join(conditions, " AND ")
	query := fmt.Sprintf("select count(*) from %s where %s", m.table, where)

	var count int64
	if err := m.conn.QueryRowCtx(ctx, &count, query, args...); err != nil {
		return 0, err
	}
	return count, nil
}
