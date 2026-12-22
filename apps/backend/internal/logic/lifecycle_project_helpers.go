package logic

import (
	"database/sql"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

func nullableStringOrEmpty(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

func nullableStringOrNil(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	s := value.String
	return &s
}

func nullableDateString(value sql.NullTime) string {
	if !value.Valid {
		return ""
	}
	return value.Time.Format(time.DateOnly)
}

func pointerStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func dateTimeInputPtr(value *string) *types.LifecycleDateTimeInput {
	if value == nil {
		return nil
	}
	input := types.LifecycleDateTimeInput(*value)
	return &input
}
