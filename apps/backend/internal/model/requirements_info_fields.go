package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// UpdateInfoReviewFields writes only supplied independent classification fields.
// Nil pointers preserve existing values; explicit empty strings/arrays are saved.
func (m *customRequirementsModel) UpdateInfoReviewFields(ctx context.Context, id string, requirementType, complexity *string, clientTypes *[]string) error {
	columns := []string{}
	args := []any{id}
	appendValue := func(column string, value any, cast string) {
		args = append(args, value)
		columns = append(columns, fmt.Sprintf("%s = $%d%s", column, len(args), cast))
	}
	if requirementType != nil {
		appendValue("info_review_requirement_type", *requirementType, "")
	}
	if complexity != nil {
		appendValue("info_review_complexity", *complexity, "")
	}
	if clientTypes != nil {
		appendValue("info_review_client_types", pq.Array(append([]string{}, (*clientTypes)...)), "::text[]")
	}
	if len(columns) == 0 {
		return nil
	}
	query := fmt.Sprintf("update %s set %s, updated_at = now() where id = $1 and deleted_at is null", m.table, strings.Join(columns, ", "))
	result, err := m.conn.ExecCtx(ctx, query, args...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}
