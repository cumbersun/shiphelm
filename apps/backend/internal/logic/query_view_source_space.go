/*
 * @file internal/logic/query_view_source_space.go
 * @module query-views
 * @description 数据源空间与所属、可见空间独立，创建时验证访问权限和空间存在性。
 * @owner hankin
 */
package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"strings"
)

func (l *QueryViewLogic) validateSourceSpace(settings *queryviews.Settings, owner string) error {
	ids := queryviews.SourceSpaces(*settings, []string{owner})
	seen := map[string]bool{}
	sources := []string{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			sources = append(sources, id)
			seen[id] = true
		}
	}
	if len(sources) == 0 {
		return fmt.Errorf("请至少选择一个数据源")
	}
	for _, id := range sources {
		if err := l.validateSpaceAccess(id); err != nil {
			return err
		}
	}
	for _, id := range sources {
		if err := l.validateSpaceExists(id); err != nil {
			return err
		}
	}
	settings.SourceSpaceID = sources[0]
	if settings.SourceSpaceIDs != nil {
		settings.SourceSpaceIDs = sources
	}
	return nil
}

// Validate the persisted query before moving it to another source space.
func (l *QueryViewLogic) validateSourceConfiguration(row *model.QueryView) error {
	resource, err := getQueryResource(row.Entity)
	if err != nil {
		return err
	}
	state := newQueryBuildState(resource)
	req := &QuerySearchRequest{Entity: row.Entity}
	for _, part := range []struct {
		raw    string
		target any
	}{{row.Filter, &req.Filter}, {row.Sort, &req.Sort}} {
		if strings.TrimSpace(part.raw) != "" {
			if err := json.Unmarshal([]byte(part.raw), part.target); err != nil {
				return fmt.Errorf("数据源切换失败：配置格式无效：%w", err)
			}
		}
	}
	state.request = req
	query := NewSearchQueryLogic(l.ctx, l.svcCtx)
	if err := query.validateRequestKeys(req, state); err != nil {
		return fmt.Errorf("数据源切换失败：筛选或排序配置不兼容：%w", err)
	}
	if _, _, err := query.buildFilterSQL(&req.Filter, state); err != nil {
		return fmt.Errorf("数据源切换失败：筛选配置不兼容：%w", err)
	}
	var rawGroups []json.RawMessage
	if err := json.Unmarshal([]byte(row.GroupBy), &rawGroups); err != nil {
		return fmt.Errorf("分组配置格式无效：%w", err)
	}
	groups := []QueryGroupBy{}
	for _, raw := range rawGroups {
		var group QueryGroupBy
		if err := json.Unmarshal(raw, &group); err != nil {
			if err := json.Unmarshal(raw, &group.Key); err != nil {
				return fmt.Errorf("分组配置格式无效：%w", err)
			}
		}
		groups = append(groups, group)
	}
	if err := query.validateGroupByKeys(groups, state); err != nil {
		return fmt.Errorf("数据源切换失败：分组配置不兼容：%w", err)
	}
	var columns []string
	if err := json.Unmarshal([]byte(row.Columns), &columns); err != nil {
		return fmt.Errorf("显示列配置格式无效：%w", err)
	}
	for _, key := range columns {
		field, ok := state.fieldMap[key]
		if !ok || !field.Capability.Columnable {
			return fmt.Errorf("数据源切换失败：显示列 %s 不兼容", key)
		}
	}
	return nil
}
