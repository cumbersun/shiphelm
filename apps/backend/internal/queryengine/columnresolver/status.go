package columnresolver

import (
	"context"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
)

// StatusResolver 将状态码批量解析为展示名。
// DictResolver.Type = DictResolverTypeStatus；按 ResolveArgs.Entity 选择码表。
type StatusResolver struct{}

var _ queryengine.DictResolver = (*StatusResolver)(nil)

func (r *StatusResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypeStatus
}

func (r *StatusResolver) Resolve(_ context.Context, values []string, args queryengine.ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	if len(values) == 0 {
		return out, nil
	}
	table := statusLabels(args.Entity)
	for _, v := range values {
		if label, ok := table[v]; ok {
			out[v] = label
		}
	}
	return out, nil
}

func statusLabels(entity string) map[string]string {
	var opts []enums.EnumOption
	switch entity {
	case "requirement":
		opts = enums.RequirementStatusOptions
	case "project":
		opts = enums.ProjectStatusOptions
	case "bug", "requirement_bug":
		opts = enums.BugStatusOptions
	case "mission":
		opts = enums.MissionStatusOptions
	default:
		opts = enums.RequirementStatusOptions
	}
	out := make(map[string]string, len(opts))
	for _, opt := range opts {
		out[opt.Value] = opt.DisplayName
	}
	return out
}
