package model

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ MCPServerConfigsModel = (*customMCPServerConfigsModel)(nil)

type (
	MCPServerConfigsModel interface {
		mcpServerConfigsModel
		withSession(session sqlx.Session) MCPServerConfigsModel
		FindByScope(ctx context.Context, scope string) ([]*MCPServerConfigs, error)
		FindByScopeAndSkillIDs(ctx context.Context, scope string, skillIDs []string) ([]*MCPServerConfigs, error)
	}

	customMCPServerConfigsModel struct {
		*defaultMCPServerConfigsModel
	}
)

func NewMCPServerConfigsModel(conn sqlx.SqlConn) MCPServerConfigsModel {
	return &customMCPServerConfigsModel{
		defaultMCPServerConfigsModel: newMCPServerConfigsModel(conn),
	}
}

func (m *customMCPServerConfigsModel) withSession(session sqlx.Session) MCPServerConfigsModel {
	return NewMCPServerConfigsModel(sqlx.NewSqlConnFromSession(session))
}

// FindByScope returns all enabled MCP server configs for a given scope (e.g. "GLOBAL")
func (m *customMCPServerConfigsModel) FindByScope(ctx context.Context, scope string) ([]*MCPServerConfigs, error) {
	query := fmt.Sprintf("select %s from %s where scope = $1 and enabled = true order by sort_order asc, created_at desc", mcpServerConfigsRows, m.table)
	var rows []*MCPServerConfigs
	err := m.conn.QueryRowsCtx(ctx, &rows, query, scope)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// FindByScopeAndSkillIDs returns GLOBAL configs plus SKILL_SPECIFIC configs for the given skill IDs
func (m *customMCPServerConfigsModel) FindByScopeAndSkillIDs(ctx context.Context, scope string, skillIDs []string) ([]*MCPServerConfigs, error) {
	if len(skillIDs) == 0 {
		return m.FindByScope(ctx, scope)
	}

	query := fmt.Sprintf("select %s from %s where enabled = true and (scope = $1 or (scope = $2 and skill_id = any($3))) order by sort_order asc, created_at desc", mcpServerConfigsRows, m.table)
	var rows []*MCPServerConfigs
	err := m.conn.QueryRowsCtx(ctx, &rows, query, scope, "SKILL_SPECIFIC", pqStringArray(skillIDs))
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// ToMCPEnv parses the env JSONB field into a map
func (c *MCPServerConfigs) ToMCPEnv() map[string]string {
	env := make(map[string]string)
	if c.Env != "" {
		_ = json.Unmarshal([]byte(c.Env), &env)
	}
	return env
}

// ToMCPArgs parses the args JSONB field into a slice
func (c *MCPServerConfigs) ToMCPArgs() []string {
	args := make([]string, 0)
	if c.Args != "" {
		_ = json.Unmarshal([]byte(c.Args), &args)
	}
	return args
}

func pqStringArray(ids []string) string {
	cleanIDs := make([]string, 0, len(ids))
	seen := make(map[string]struct{})
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleanIDs = append(cleanIDs, id)
	}
	return "{" + strings.Join(cleanIDs, ",") + "}"
}
