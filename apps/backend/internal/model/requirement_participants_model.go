package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ RequirementParticipantsModel = (*customRequirementParticipantsModel)(nil)

type (
	RequirementParticipantsModel interface {
		requirementParticipantsModel
		withSession(session sqlx.Session) RequirementParticipantsModel
		FindByRequirement(ctx context.Context, requirementID string) ([]*RequirementParticipants, error)
		FindByRequirements(ctx context.Context, requirementIDs []string) ([]*RequirementParticipants, error)
		FindByRequirementAndMemberType(ctx context.Context, requirementID, memberType string) ([]*RequirementParticipants, error)
		FindOneByRequirementIdUserIdRoleIdMemberType(ctx context.Context, requirementID, userID, roleID, memberType string) (*RequirementParticipants, error)
	}

	customRequirementParticipantsModel struct {
		*defaultRequirementParticipantsModel
	}
)

func NewRequirementParticipantsModel(conn sqlx.SqlConn) RequirementParticipantsModel {
	return &customRequirementParticipantsModel{
		defaultRequirementParticipantsModel: newRequirementParticipantsModel(conn),
	}
}

func (m *customRequirementParticipantsModel) withSession(session sqlx.Session) RequirementParticipantsModel {
	return NewRequirementParticipantsModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customRequirementParticipantsModel) FindByRequirement(ctx context.Context, requirementID string) ([]*RequirementParticipants, error) {
	query := fmt.Sprintf("select %s from %s where requirement_id = $1 and deleted_at is null order by sort_order asc, created_at asc",
		requirementParticipantsRows, m.table)

	var rows []*RequirementParticipants
	err := m.conn.QueryRowsCtx(ctx, &rows, query, requirementID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementParticipantsModel) FindByRequirements(ctx context.Context, requirementIDs []string) ([]*RequirementParticipants, error) {
	if len(requirementIDs) == 0 {
		return []*RequirementParticipants{}, nil
	}
	placeholders := make([]string, 0, len(requirementIDs))
	args := make([]any, 0, len(requirementIDs))
	for i, id := range requirementIDs {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where requirement_id in (%s) and deleted_at is null order by requirement_id asc, sort_order asc, created_at asc",
		requirementParticipantsRows, m.table, strings.Join(placeholders, ","))

	var rows []*RequirementParticipants
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementParticipantsModel) FindByRequirementAndMemberType(ctx context.Context, requirementID, memberType string) ([]*RequirementParticipants, error) {
	memberType = strings.ToUpper(strings.TrimSpace(memberType))
	if memberType == "" {
		return m.FindByRequirement(ctx, requirementID)
	}
	query := fmt.Sprintf("select %s from %s where requirement_id = $1 and upper(member_type) = $2 and deleted_at is null order by sort_order asc, created_at asc",
		requirementParticipantsRows, m.table)
	var rows []*RequirementParticipants
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, requirementID, memberType); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementParticipantsModel) FindOneByRequirementIdUserIdRoleIdMemberType(ctx context.Context, requirementID, userID, roleID, memberType string) (*RequirementParticipants, error) {
	var resp RequirementParticipants
	query := fmt.Sprintf(
		"select %s from %s where requirement_id = $1 and user_id = $2 and role_id = $3 and upper(member_type) = $4 limit 1",
		requirementParticipantsRows, m.table,
	)
	err := m.conn.QueryRowCtx(ctx, &resp, query, requirementID, userID, roleID, strings.ToUpper(strings.TrimSpace(memberType)))
	switch err {
	case nil:
		return &resp, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}
