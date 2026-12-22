/**
 * @file internal/queryengine/view_group_projection.go
 * @module query-views
 * @description 关联分组字段标记；实际 SQL 在逻辑层复用权限边界生成。
 * @owner hankin
 */
package queryengine

import "fmt"

type ViewGroupProjection struct {
	Entity string
	Key    string
}

func (p ViewGroupProjection) Resolve(ResolveContext) (*ResolvedField, error) {
	return nil, fmt.Errorf("关联字段仅支持视图组合分组")
}
