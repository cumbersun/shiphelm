package project

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine"
)

// ProjectBusinessResolver 解析项目协作业务线（project_business）。
type ProjectBusinessResolver struct {
	Alias string `json:"alias"`
}

func (r ProjectBusinessResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "p"
	}
	linkAlias := strings.TrimSpace(r.Alias)
	if linkAlias == "" {
		linkAlias = "pb"
	}
	return &queryengine.ResolvedField{
		Expression: linkAlias + ".business_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "project_business",
				Alias: linkAlias,
				On:    fmt.Sprintf("%s.id = %s.project_id", alias, linkAlias),
			},
		},
	}, nil
}

// MineParticipatedProjectResolver 解析“我参与的项目”。
// 口径：project_members 中 member_type 为 PARTICIPANT 或 OWNER。
type MineParticipatedProjectResolver struct{}

func (MineParticipatedProjectResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "p"
	}
	return &queryengine.ResolvedField{
		Expression: "pm_part.user_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "project_members",
				Alias: "pm_part",
				On:    fmt.Sprintf("%s.id = pm_part.project_id AND pm_part.deleted_at IS NULL AND pm_part.member_type IN ('PARTICIPANT', 'OWNER')", alias),
			},
		},
	}, nil
}

// MineWatchingProjectResolver 解析“我关注的项目”。
// 口径：project_members 中 member_type 为 WATCHER。
type MineWatchingProjectResolver struct{}

func (MineWatchingProjectResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "p"
	}
	return &queryengine.ResolvedField{
		Expression: "pm_watch.user_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "project_members",
				Alias: "pm_watch",
				On:    fmt.Sprintf("%s.id = pm_watch.project_id AND pm_watch.deleted_at IS NULL AND pm_watch.member_type = 'WATCHER'", alias),
			},
		},
	}, nil
}

// RequirementCountResolver 统计项目关联需求数（已过滤软删除）。
type RequirementCountResolver struct{}

func (RequirementCountResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "p"
	}
	return &queryengine.ResolvedField{
		Expression: fmt.Sprintf("(SELECT COUNT(*) FROM requirements r WHERE r.project_id = %s.id AND r.deleted_at IS NULL)", alias),
	}, nil
}

// ProjectRoleMemberResolver 按 role_key 解析项目成员用户 ID，用于 pmo/pdo/to 等角色字段过滤。
type ProjectRoleMemberResolver struct {
	RoleKey string `json:"roleKey"`
}

func (r ProjectRoleMemberResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "p"
	}
	// 用标量子查询避免 LEFT JOIN 行放大，同时通过 roles 表关联 role_key。
	expr := fmt.Sprintf(
		"(SELECT pm.user_id FROM project_members pm "+
			"INNER JOIN roles rl ON pm.role_id = rl.id AND rl.role_key = '%s' AND rl.deleted_at IS NULL "+
			"WHERE pm.project_id = %s.id AND pm.deleted_at IS NULL AND pm.member_type = 'OWNER' "+
			"LIMIT 1)",
		r.RoleKey, alias,
	)
	return &queryengine.ResolvedField{Expression: expr}, nil
}
