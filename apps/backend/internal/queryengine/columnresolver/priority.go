package columnresolver

import (
	"context"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
)

// PriorityResolver 将优先级码批量解析为展示名。
// DictResolver.Type = DictResolverTypePriority；按 ResolveArgs.Entity 选择对应枚举表。
type PriorityResolver struct{}

var _ queryengine.DictResolver = (*PriorityResolver)(nil)

func (r *PriorityResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypePriority
}

func (r *PriorityResolver) Resolve(_ context.Context, values []string, args queryengine.ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	if len(values) == 0 {
		return out, nil
	}

	table := priorityLabels(args.Entity)
	for _, v := range values {
		if label, ok := table[v]; ok {
			out[v] = label
		}
	}
	return out, nil
}

func priorityLabels(entity string) map[string]string {
	var opts []enums.EnumOption
	switch entity {
	case "project":
		opts = enums.ProjectPriorityOptions
	case "requirement":
		opts = enums.RequirementPriorityOptions
	case "mission":
		opts = enums.MissionPriorityOptions
	default:
		// 未识别 entity 时合并已知优先级码表，避免空字典。
		opts = append(append(append([]enums.EnumOption{}, enums.RequirementPriorityOptions...), enums.ProjectPriorityOptions...), enums.MissionPriorityOptions...)
	}
	out := make(map[string]string, len(opts))
	for _, opt := range opts {
		out[opt.Value] = opt.DisplayName
	}
	return out
}
