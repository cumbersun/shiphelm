package columnresolver

import (
	"context"

	"gateai_aicp/apps/backend/internal/queryengine"
)

// IdentityResolver 原样回填字典（value → value）。
// 用于原始值本身就是展示文案的字段（如 current_visible_node 的状态文本）。
type IdentityResolver struct{}

var _ queryengine.DictResolver = (*IdentityResolver)(nil)

func (r *IdentityResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypeIdentity
}

func (r *IdentityResolver) Resolve(_ context.Context, values []string, _ queryengine.ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	for _, v := range values {
		if v == "" {
			continue
		}
		out[v] = v
	}
	return out, nil
}
