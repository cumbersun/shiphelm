package model

import (
	"context"
	"database/sql/driver"
	"gateai_aicp/apps/backend/internal/ctxkey"
)

// sqlx formats argument values for info/slow/error logs. database/sql still
// receives the real value through Valuer; logs only see the Stringer value.
type bugReadSQLString string

func (v bugReadSQLString) Value() (driver.Value, error) { return string(v), nil }
func (v bugReadSQLString) String() string               { return "'[redacted]'" }

func bugReadSQLArgs(ctx context.Context, args []any) []any {
	if !ctxkey.AgentBugReadAll(ctx) {
		return args
	}
	result := append([]any(nil), args...)
	for i, arg := range result {
		if value, ok := arg.(string); ok {
			result[i] = bugReadSQLString(value)
		}
	}
	return result
}
