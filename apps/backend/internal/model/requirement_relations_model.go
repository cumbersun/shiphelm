package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ RequirementRelationsModel = (*customRequirementRelationsModel)(nil)

type (
	RequirementRelationsModel interface {
		requirementRelationsModel
		InsertRelation(ctx context.Context, requirementID, targetID, createdBy string) error
		DeleteRelation(ctx context.Context, requirementID, targetID string) error
		FindRelatedIDs(ctx context.Context, requirementID string) ([]string, error)
		FindRelationBatch(ctx context.Context, requirementIDs []string) (map[string][]string, error)
		// FindConnectedComponentIDs 从种子需求 ID 出发，通过关联表递归查找连通分量内的所有需求 ID。
		// maxDepth 控制递归深度（建议 2-5），返回去重后的需求 ID 集合。
		FindConnectedComponentIDs(ctx context.Context, seedIDs []string, maxDepth int) ([]string, error)
	}

	customRequirementRelationsModel struct {
		*defaultRequirementRelationsModel
	}
)

func NewRequirementRelationsModel(conn sqlx.SqlConn) RequirementRelationsModel {
	return &customRequirementRelationsModel{
		defaultRequirementRelationsModel: newRequirementRelationsModel(conn),
	}
}

// InsertRelation 写入一条关系记录。requirementID 为发起关联的需求，targetID 为被关联需求。
// 保持方向语义。如果同方向存在软删除记录，则恢复它（UPDATE 而非 INSERT），避免唯一约束冲突。
func (m *customRequirementRelationsModel) InsertRelation(ctx context.Context, requirementID, targetID, createdBy string) error {
	requirementID = strings.TrimSpace(requirementID)
	targetID = strings.TrimSpace(targetID)
	if requirementID == "" || targetID == "" || requirementID == targetID {
		return nil
	}
	// 先查未软删除的活跃记录，存在则幂等跳过
	if _, err := m.FindOneByPair(ctx, requirementID, targetID); err == nil {
		return nil
	} else if err != ErrNotFound {
		return err
	}
	// 活跃记录不存在，但可能存在软删除记录（同方向），恢复它
	existing, _ := m.findDeletedByPair(ctx, requirementID, targetID)
	if existing != nil {
		return m.restoreDeletedRelation(ctx, existing.Id, createdBy)
	}
	// 不存在任何记录，直接插入
	data := &RequirementRelations{
		Id:            uuid.New().String(),
		RequirementId: requirementID,
		TargetId:      targetID,
		RelationType:  pq.StringArray{},
	}
	if createdBy != "" {
		data.CreatedBy = sql.NullString{String: createdBy, Valid: true}
	}
	_, err := m.Insert(ctx, data)
	return err
}

// findDeletedByPair 查找同方向已软删除的记录（不含活跃记录）。
func (m *customRequirementRelationsModel) findDeletedByPair(ctx context.Context, requirementID, targetID string) (*RequirementRelations, error) {
	query := fmt.Sprintf("select %s from %s where requirement_id = $1 and target_id = $2 and deleted_at is not null order by deleted_at desc limit 1", requirementRelationsRows, m.tableName())
	var resp RequirementRelations
	err := m.conn.QueryRowCtx(ctx, &resp, query, requirementID, targetID)
	switch err {
	case nil:
		return &resp, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

// restoreDeletedRelation 将已软删除的记录恢复为活跃状态。
func (m *customRequirementRelationsModel) restoreDeletedRelation(ctx context.Context, id, createdBy string) error {
	query := fmt.Sprintf("update %s set deleted_at = $1 where id = $2", m.tableName())
	var nullTime sql.NullTime
	_, err := m.conn.ExecCtx(ctx, query, nullTime, id)
	return err
}

// DeleteRelation 软删除一条关系记录（双向查找，任意方向都能删除）。
func (m *customRequirementRelationsModel) DeleteRelation(ctx context.Context, requirementID, targetID string) error {
	requirementID = strings.TrimSpace(requirementID)
	targetID = strings.TrimSpace(targetID)
	if requirementID == "" || targetID == "" {
		return nil
	}
	query := fmt.Sprintf(`
		UPDATE %s SET deleted_at = now()
		WHERE deleted_at IS NULL
		  AND (
			(requirement_id = $1 AND target_id = $2)
			OR (requirement_id = $2 AND target_id = $1)
		  )
	`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, requirementID, targetID)
	return err
}

// FindRelatedIDs 返回与指定需求关联的所有需求 ID（不含自身）。
func (m *customRequirementRelationsModel) FindRelatedIDs(ctx context.Context, requirementID string) ([]string, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return []string{}, nil
	}
	query := fmt.Sprintf(`
		SELECT CASE WHEN requirement_id = $1 THEN target_id ELSE requirement_id END
		FROM %s
		WHERE (requirement_id = $1 OR target_id = $1) AND deleted_at IS NULL
	`, m.table)
	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, requirementID); err != nil {
		return nil, err
	}
	return ids, nil
}

// FindRelationBatch 批量查出多个需求各自的关联目标 ID 列表（双向查询，返回对方的 ID）。
func (m *customRequirementRelationsModel) FindRelationBatch(ctx context.Context, requirementIDs []string) (map[string][]string, error) {
	if len(requirementIDs) == 0 {
		return map[string][]string{}, nil
	}
	placeholders := make([]string, 0, len(requirementIDs))
	args := make([]any, 0, len(requirementIDs))
	for i, id := range requirementIDs {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf(`
		SELECT requirement_id, target_id FROM %s
		WHERE (requirement_id IN (%s) OR target_id IN (%s)) AND deleted_at IS NULL
		ORDER BY requirement_id, target_id
	`, m.table, strings.Join(placeholders, ","), strings.Join(placeholders, ","))

	type pair struct{ ReqID, TargetID string }
	var rows []pair
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, append(args, args...)...); err != nil {
		return nil, err
	}

	result := make(map[string][]string)
	for _, r := range rows {
		// 对每个输入的需求，返回对方的 ID
		for _, inputID := range requirementIDs {
			if r.ReqID == inputID {
				result[inputID] = append(result[inputID], r.TargetID)
			} else if r.TargetID == inputID {
				result[inputID] = append(result[inputID], r.ReqID)
			}
		}
	}
	return result, nil
}

// FindConnectedComponentIDs 从种子需求 ID 出发，通过关联表递归查找连通分量内的所有需求 ID。
// 使用递归 CTE，maxDepth 控制递归深度（建议 2-5）。
func (m *customRequirementRelationsModel) FindConnectedComponentIDs(ctx context.Context, seedIDs []string, maxDepth int) ([]string, error) {
	if len(seedIDs) == 0 {
		return []string{}, nil
	}
	if maxDepth < 1 {
		maxDepth = 1
	}
	if maxDepth > 10 {
		maxDepth = 10 // 安全上限
	}
	placeholders := make([]string, 0, len(seedIDs))
	args := make([]any, 0, len(seedIDs))
	for i, id := range seedIDs {
		placeholders = append(placeholders, fmt.Sprintf("$%d::uuid", i+1))
		args = append(args, id)
	}
	inClause := strings.Join(placeholders, ",")
	query := fmt.Sprintf(`
		WITH RECURSIVE connected AS (
			SELECT unnest(ARRAY[%s]) AS req_id, 0 AS depth
			UNION
			SELECT CASE WHEN r.requirement_id = c.req_id THEN r.target_id ELSE r.requirement_id END,
			       c.depth + 1
			FROM %s r
			JOIN connected c ON (r.requirement_id = c.req_id OR r.target_id = c.req_id)
			WHERE r.deleted_at IS NULL
			  AND c.depth < %d
		)
		SELECT DISTINCT req_id FROM connected
	`, inClause, m.table, maxDepth)

	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, args...); err != nil {
		return nil, err
	}
	return ids, nil
}
