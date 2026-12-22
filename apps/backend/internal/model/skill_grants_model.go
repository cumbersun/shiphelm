package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ SkillGrantsModel = (*customSkillGrantsModel)(nil)

type (
	SkillGrantsModel interface {
		skillGrantsModel
		withSession(session sqlx.Session) SkillGrantsModel
		FindBySkillID(ctx context.Context, skillID string) ([]*SkillGrants, error)
		HitAny(ctx context.Context, skillID, spaceID, businessID, userID string) (bool, error)
		FindGrantedSkillIDs(ctx context.Context, spaceIDs, businessIDs []string, userID string) ([]string, error)
		BatchReplace(ctx context.Context, skillID string, grants []GrantInput) error
		DeleteBySkillID(ctx context.Context, skillID string) error
	}

	GrantInput struct {
		SpaceID    string // 空字符串 = NULL = ALL
		BusinessID string // 空字符串 = NULL = ALL
		UserID     string // 空字符串 = NULL = ALL
	}

	customSkillGrantsModel struct {
		*defaultSkillGrantsModel
	}
)

func NewSkillGrantsModel(conn sqlx.SqlConn) SkillGrantsModel {
	return &customSkillGrantsModel{
		defaultSkillGrantsModel: newSkillGrantsModel(conn),
	}
}

func (m *customSkillGrantsModel) withSession(session sqlx.Session) SkillGrantsModel {
	return NewSkillGrantsModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customSkillGrantsModel) FindBySkillID(ctx context.Context, skillID string) ([]*SkillGrants, error) {
	query := fmt.Sprintf("select %s from %s where skill_id = $1 order by created_at desc", skillGrantsRows, m.table)
	var rows []*SkillGrants
	err := m.conn.QueryRowsCtx(ctx, &rows, query, skillID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customSkillGrantsModel) HitAny(ctx context.Context, skillID, spaceID, businessID, userID string) (bool, error) {
	// 任意一条规则满足即有权限
	// space_id IS NULL OR space_id = :spaceID
	// business_id IS NULL OR business_id = :businessID
	// user_id IS NULL OR user_id = :userID
	query := fmt.Sprintf(`
		SELECT COUNT(*) > 0 FROM %s
		WHERE skill_id = $1
		  AND (space_id IS NULL OR space_id = $2)
		  AND (business_id IS NULL OR business_id = $3)
		  AND (user_id IS NULL OR user_id = $4)`, m.table)

	var hit bool
	err := m.conn.QueryRowCtx(ctx, &hit, query, skillID, nullIfEmpty(spaceID), nullIfEmpty(businessID), nullIfEmpty(userID))
	if err != nil {
		return false, err
	}
	return hit, nil
}

func (m *customSkillGrantsModel) FindGrantedSkillIDs(ctx context.Context, spaceIDs, businessIDs []string, userID string) ([]string, error) {
	// 返回当前用户有权限的 skill_id 列表
	// 规则：一行内 space_id + business_id + user_id 同时满足（空=ALL），多行之间 OR
	query := fmt.Sprintf(`
		SELECT DISTINCT skill_id FROM %s
		WHERE (space_id IS NULL OR space_id = ANY($1))
		  AND (business_id IS NULL OR business_id = ANY($2))
		  AND (user_id IS NULL OR user_id = $3)
		ORDER BY skill_id`, m.table)

	var rows []string
	err := m.conn.QueryRowsCtx(ctx, &rows, query, spaceIDs, businessIDs, userID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customSkillGrantsModel) BatchReplace(ctx context.Context, skillID string, grants []GrantInput) error {
	return m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		conn := sqlx.NewSqlConnFromSession(session)
		// 先删除
		delQuery := fmt.Sprintf("delete from %s where skill_id = $1", m.table)
		if _, err := conn.ExecCtx(ctx, delQuery, skillID); err != nil {
			return err
		}
		// 再插入
		if len(grants) == 0 {
			return nil
		}
		for _, g := range grants {
			insertQuery := fmt.Sprintf(
				"insert into %s (id, skill_id, space_id, business_id, user_id) values ($1, $2, $3, $4, $5)",
				m.table,
			)
			if _, err := conn.ExecCtx(ctx, insertQuery,
				uuid.New().String(),
				skillID,
				nullIfEmpty(g.SpaceID),
				nullIfEmpty(g.BusinessID),
				nullIfEmpty(g.UserID),
			); err != nil {
				return err
			}
		}
		return nil
	})
}

func (m *customSkillGrantsModel) DeleteBySkillID(ctx context.Context, skillID string) error {
	query := fmt.Sprintf("delete from %s where skill_id = $1", m.table)
	_, err := m.conn.ExecCtx(ctx, query, skillID)
	return err
}

func nullIfEmpty(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return s
}
