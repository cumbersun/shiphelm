/*
 * @file internal/logic/query_view_visibility.go
 * @module query-views
 * @description 查询视图的可见空间与指定团队读取校验，不授予工作项数据权限。
 * @owner hankin
 */
package logic

import (
	"gateai_aicp/apps/backend/internal/model"
	"slices"
	"strings"
)

func (l *QueryViewLogic) validateViewVisibleSpace(row *model.QueryView) error {
	var spaces []string
	if l.svcCtx.ViewSpacesModel != nil {
		var err error
		spaces, err = l.svcCtx.ViewSpacesModel.FindByViewID(l.ctx, row.Id)
		if err != nil {
			return err
		}
	}
	if len(spaces) == 0 && row.SpaceId.Valid {
		spaces = []string{row.SpaceId.String}
	}
	for _, space := range spaces {
		if l.validateSpaceAccess(space) == nil {
			return nil
		}
	}
	return ErrPermUserGroupSpace
}

func (l *QueryViewLogic) hasViewGroupReadAccess(viewID, userID string) (bool, error) {
	groups := l.getUserGroupIDs(userID)
	if len(groups) == 0 {
		return false, nil
	}
	members, err := l.loadMembersByViewID(viewID)
	if err != nil {
		return false, err
	}
	for _, member := range members {
		if member != nil && member.GroupId.Valid && slices.Contains(groups, member.GroupId.String) {
			permission := strings.ToLower(strings.TrimSpace(member.Permission))
			if permission == "read" || permission == "write" {
				return true, nil
			}
		}
	}
	return false, nil
}
