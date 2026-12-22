/*
 * @file internal/logic/query_view_management.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/repo"
)

func (l *QueryViewLogic) managementStore() queryviews.Store {
	return queryviews.Store{DB: l.svcCtx.DefaultDB}
}
func (l *QueryViewLogic) managementActor() (queryviews.Actor, error) {
	l.managementOnce.Do(func() {
		id, _, err := l.resolveCurrentUser()
		if err != nil {
			l.managementErr = err
			return
		}
		a := queryviews.Actor{ID: id, Admin: IsSystemAdminFromCtx(l.ctx)}
		if !a.Admin && l.svcCtx.DefaultDB != nil {
			a.Member, err = repo.NewBusinessScopeRepo(l.svcCtx.DefaultDB).GetBusinessIDsByUserID(l.ctx, id)
			if err != nil {
				l.managementErr = err
				return
			}
			if l.svcCtx.UserRolesModel != nil {
				roles, e := l.svcCtx.UserRolesModel.FindActiveRoleListByUserID(l.ctx, id)
				if e != nil {
					l.managementErr = e
					return
				}
				for _, r := range roles {
					if strings.EqualFold(r.RoleKey, "PMO") {
						a.Managed = append([]string{}, a.Member...)
						break
					}
				}
			}
		}
		if !a.Admin && l.svcCtx.RoleAssignmentsModel != nil {
			a.ManagedSpaces, err = l.svcCtx.RoleAssignmentsModel.ListSpaceAdminSpaceIDs(l.ctx, id)
			if err != nil {
				l.managementErr = err
				return
			}
		}
		if len(a.Managed) > 0 && l.svcCtx.DefaultDB != nil {
			var spaces []string
			if err = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT DISTINCT space_id FROM space_business WHERE business_id IN ? AND deleted_at IS NULL`, a.Managed).Scan(&spaces).Error; err != nil {
				l.managementErr = err
				return
			}
			a.PMOSpaces = spaces
		}
		l.managementActorValue = a
	})
	return l.managementActorValue, l.managementErr
}
func (l *QueryViewLogic) managedPermissions(row *model.QueryView, members []*model.QueryViewMembers) (*queryviews.Settings, *queryviews.Permissions, error) {
	if l.svcCtx.DefaultDB == nil {
		return nil, nil, nil
	}
	settings, e := l.listSettings(row.Id)
	if e != nil {
		return nil, nil, e
	}
	a, e := l.managementActor()
	if e != nil {
		return nil, nil, e
	}
	settings.Ownership = trimFolderScope(row.Scope)
	if pins := decodeViewFixedLeft(row.FixedLeft); pins != nil {
		settings.FixedLeft = *pins
	}
	maintain := queryviews.CanMaintainView(a, row.CreatedBy, row.Scope)
	canEdit := maintain || l.canWriteView(row, members, a.ID)
	p := queryviews.Permissions{CanEdit: canEdit, CanEditInfo: canEdit, CanDelete: maintain, CanCopy: true, CanChangeVisibility: canEdit}
	return &settings, &p, nil
}
func (l *QueryViewLogic) enrichManagement(dto *QueryViewEntity, row *model.QueryView, members []*model.QueryViewMembers) error {
	settings, p, e := l.managedPermissions(row, members)
	if e != nil {
		return e
	}
	dto.Management = settings
	if dto.FixedLeft == nil && settings != nil && settings.FixedLeft != nil {
		dto.FixedLeft = &settings.FixedLeft
	}
	if p != nil {
		dto.Permissions = p
		dto.EnableWrite = p.CanEdit
	} else {
		dto.Permissions = &queryviews.Permissions{CanEdit: dto.EnableWrite, CanEditInfo: dto.EnableWrite, CanDelete: dto.EnableWrite, CanCopy: true, CanChangeVisibility: dto.EnableWrite}
	}
	return nil
}
func (l *QueryViewLogic) validateViewCreation(scope, space string, settings *queryviews.Settings) error {
	if scope != "space" {
		return nil
	}
	if settings == nil || settings.FolderID == "" || l.svcCtx.DefaultDB == nil {
		return queryviews.ErrForbidden
	}
	a, err := l.managementActor()
	if err != nil {
		return err
	}
	if !queryviews.CanCreateSpaceView(a, space) {
		return queryviews.ErrForbidden
	}
	folder, err := l.managementStore().Folder(l.ctx, settings.FolderID)
	if err != nil {
		return err
	}
	return queryviews.ValidateViewCreation(a, scope, space, folder)
}

func (l *QueryViewLogic) validateManagementCreate(settings *queryviews.Settings, space string) error {
	if settings == nil {
		return nil
	}
	if e := settings.Validate(); e != nil {
		return e
	}
	if e := l.managementStore().ValidateReadBusinesses(l.ctx, space, settings.ReadBusinessIDs); e != nil {
		return e
	}
	if e := l.validateSourceSpace(settings, space); e != nil {
		return e
	}
	if settings.FolderID == "" {
		return fmt.Errorf("请选择所属文件夹")
	}
	f, e := l.managementStore().Folder(l.ctx, settings.FolderID)
	if e != nil {
		return e
	}
	if f.SpaceID != space {
		return fmt.Errorf("所属文件夹必须位于视图所属空间")
	}
	a, e := l.managementActor()
	if e != nil {
		return e
	}
	if !queryviews.CanReadFolder(a, f) {
		return queryviews.ErrForbidden
	}
	if len(settings.ItemIDs) > 0 {
		return fmt.Errorf("请创建固定视图后再添加工作项")
	}
	return nil
}

// Both discovery surfaces must use the same view authorization rules.
func (l *QueryViewLogic) applyReadableListFilter(filter *model.QueryViewListFilter, userID string) error {
	ids, err := l.resolveReadableViewIDs(userID)
	if err != nil {
		return err
	}
	filter.ReadableViewIDs = ids
	if !IsSystemAdminFromCtx(l.ctx) {
		filter.ReadableOwnerID = userID
	}
	return nil
}

func (l *QueryViewLogic) ManagementCatalog(space string) (queryviews.Catalog, error) {
	if e := l.validateSpaceAccess(space); e != nil {
		return queryviews.Catalog{}, e
	}
	a, e := l.managementActor()
	if e != nil {
		return queryviews.Catalog{}, e
	}
	// Reuse the view list ACL, including personal views, groups and dynamic business grants.
	filter := model.QueryViewListFilter{SpaceID: space, PersonalOwnerID: a.ID, Page: 1, PageSize: 100}
	if e := l.applyReadableListFilter(&filter, a.ID); e != nil {
		return queryviews.Catalog{}, e
	}
	ids := []string{}
	for {
		rows, total, err := l.svcCtx.QueryViewModel.List(l.ctx, filter)
		if err != nil {
			return queryviews.Catalog{}, err
		}
		for _, row := range rows {
			ids = append(ids, row.Id)
		}
		if len(rows) == 0 || int64(filter.Page*filter.PageSize) >= total {
			break
		}
		filter.Page++
	}
	return l.managementStore().Catalog(l.ctx, space, a, ids...)
}
func (l *QueryViewLogic) ManagementFolder(action, id string, f queryviews.Folder) (queryviews.Folder, error) {
	a, e := l.managementActor()
	if e != nil {
		return f, e
	}
	if action != "create" {
		f, e = l.managementStore().Folder(l.ctx, id)
		if e != nil {
			return f, e
		}
	}
	if e = l.validateSpaceAccess(f.SpaceID); e != nil {
		return f, e
	}
	switch action {
	case "create":
		return l.managementStore().CreateFolder(l.ctx, f, a)
	case "copy":
		return l.managementStore().CopyFolder(l.ctx, id, a)
	case "delete":
		return f, l.managementStore().DeleteFolder(l.ctx, id, a)
	}
	return f, fmt.Errorf("无效的文件夹操作")
}
func (l *QueryViewLogic) UpdateManagementFolder(id string, patch queryviews.FolderUpdate) (queryviews.Folder, error) {
	f, e := l.managementStore().Folder(l.ctx, id)
	if e != nil {
		return queryviews.Folder{}, e
	}
	if e = l.validateSpaceAccess(f.SpaceID); e != nil {
		return queryviews.Folder{}, e
	}
	a, e := l.managementActor()
	if e != nil {
		return queryviews.Folder{}, e
	}
	return l.managementStore().UpdateFolder(l.ctx, id, patch, a)
}
func (l *QueryViewLogic) SetManagementFavorite(kind, id string, on bool) error {
	a, e := l.managementActor()
	if e != nil {
		return e
	}
	if kind == "view" {
		if _, e = l.Get(id); e != nil {
			return e
		}
	} else if kind == "folder" {
		f, e := l.managementStore().Folder(l.ctx, id)
		if e != nil {
			return e
		}
		if e = l.validateSpaceAccess(f.SpaceID); e != nil {
			return e
		}
		if !queryviews.CanReadFolder(a, f) {
			return queryviews.ErrForbidden
		}
	} else {
		return fmt.Errorf("无效的收藏类型")
	}
	return l.managementStore().SetFavorite(l.ctx, kind, id, on, a)
}
func (l *QueryViewLogic) SaveManagement(id string, v queryviews.Settings) (queryviews.Settings, error) {
	row, e := l.svcCtx.QueryViewModel.FindOne(l.ctx, id)
	if e != nil {
		return v, e
	}
	a, e := l.managementActor()
	if e != nil {
		return v, e
	}
	if e = l.ensureReadable(row, a.ID); e != nil {
		return v, e
	}
	if e = l.ensureWritable(row, a.ID); e != nil {
		return v, e
	}
	members, e := l.loadMembersByViewID(id)
	if e != nil {
		return v, e
	}
	_, p, e := l.managedPermissions(row, members)
	if e != nil {
		return v, e
	}
	info := p == nil || p.CanEditInfo
	current, e := l.managementStore().Settings(l.ctx, id)
	if e != nil {
		return v, e
	}
	if e = l.validateAddedManagementItems(row, current, v); e != nil {
		return v, e
	}
	var columns []string
	if e = json.Unmarshal([]byte(row.Columns), &columns); e != nil {
		return v, e
	}
	rawPins := resolveManagedFixedLeft(nil, &v, row.FixedLeft, columns)
	return l.managementStore().SaveSettingsWithMutation(l.ctx, id, row.SpaceId.String, v, a, info, func(tx *gorm.DB) error {
		return tx.Table("query_views").Where("id=? AND deleted_at IS NULL", id).Update("fixed_left", gorm.Expr("?::jsonb", rawPins)).Error
	})
}
func (l *QueryViewLogic) validateAddedManagementItems(row *model.QueryView, current, v queryviews.Settings) error {
	queryviews.PreserveSourceSpaces(&v, current)
	sourceChanged := !slices.Equal(queryviews.SourceSpaces(current, nil), queryviews.SourceSpaces(v, nil))
	if sourceChanged {
		if err := l.validateSourceSpace(&v, row.SpaceId.String); err != nil {
			return err
		}
		if err := l.validateSourceConfiguration(row); err != nil {
			return err
		}
		if l.svcCtx.QueryViewQuickFilterModel != nil {
			filters, err := l.svcCtx.QueryViewQuickFilterModel.ListByViewID(l.ctx, row.Id)
			if err != nil {
				return err
			}
			for _, filter := range filters {
				quick := *row
				quick.Filter = filter.Filter
				if err := l.validateSourceConfiguration(&quick); err != nil {
					return fmt.Errorf("快捷筛选「%s」不兼容：%w", filter.Name, err)
				}
			}
		}
	}
	// A source switch must revalidate every fixed item, including existing IDs.
	added := []string{}
	for _, item := range v.ItemIDs {
		if sourceChanged || !slices.Contains(current.ItemIDs, item) {
			added = append(added, item)
		}
	}
	if len(added) > 0 {
		if v.ViewType != "fixed" {
			return fmt.Errorf("仅固定视图可添加工作项")
		}
		spaces := []string{}
		if l.svcCtx.ViewSpacesModel != nil {
			var e error
			spaces, e = l.svcCtx.ViewSpacesModel.FindByViewID(l.ctx, row.Id)
			if e != nil {
				return e
			}
		}
		if len(spaces) == 0 && row.SpaceId.Valid {
			spaces = []string{row.SpaceId.String}
		}
		spaces = queryviews.SourceSpaces(v, spaces)
		filter := QueryFilterNode{Logic: "and", Children: []QueryFilterNode{{Field: "id", Operator: "in", Value: added}}}
		found, e := NewSearchQueryLogic(l.ctx, l.svcCtx).Search(&QuerySearchRequest{Entity: row.Entity, SpaceIDs: spaces, Filter: filter, PageSize: 1})
		if e != nil {
			return e
		}
		if found.Pagination.Total != int64(len(added)) {
			return fmt.Errorf("部分工作项不属于数据源或没有访问权限")
		}
	}
	return nil
}
func (l *QueryViewLogic) CopyManagementView(id string) (*QueryViewEntity, error) {
	source, e := l.Get(id)
	if e != nil {
		return nil, e
	}
	if source.Permissions != nil && !source.Permissions.CanCopy {
		return nil, queryviews.ErrForbidden
	}
	a, e := l.managementActor()
	if e != nil {
		return nil, e
	}
	target, e := l.managementStore().CopyView(l.ctx, id, "", "", a)
	if e != nil {
		return nil, e
	}
	return l.Get(target)
}

type managedViewWriter interface {
	CreateManagedWithMembersAndQuickFilters(context.Context, *model.QueryView, []*model.QueryViewMembers, []*model.QueryViewQuickFilter, string, string, []string) error
}

func (l *QueryViewLogic) createManaged(view *model.QueryView, members []*model.QueryViewMembers, v *queryviews.Settings, spaces []string) error {
	writer, ok := l.svcCtx.QueryViewModel.(managedViewWriter)
	if !ok {
		return fmt.Errorf("managed view storage is not configured")
	}
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return writer.CreateManagedWithMembersAndQuickFilters(l.ctx, view, members, nil, v.FolderID, string(raw), spaces)
}

// patchManagedAtomically keeps query configuration, ACL, spaces and presentation on one revision.
func (l *QueryViewLogic) patchManagedAtomically(row *model.QueryView, members []*model.QueryViewMembers, req *PatchQueryViewRequest, replaceMembers bool) error {
	a, e := l.managementActor()
	if e != nil {
		return e
	}
	current, e := l.managementStore().Settings(l.ctx, row.Id)
	if e != nil {
		return e
	}
	if e = l.validateAddedManagementItems(row, current, *req.Management); e != nil {
		return e
	}
	existing, e := l.loadMembersByViewID(row.Id)
	if e != nil {
		return e
	}
	_, p, e := l.managedPermissions(row, existing)
	if e != nil {
		return e
	}
	canInfo := p == nil || p.CanEditInfo
	_, e = l.managementStore().SaveSettingsWithMutation(l.ctx, row.Id, row.SpaceId.String, *req.Management, a, canInfo, func(tx *gorm.DB) error {
		updates := map[string]any{"name": row.Name, "entity": row.Entity, "scope": row.Scope, "visibility": row.Visibility, "space_id": row.SpaceId,
			"filter": gorm.Expr("?::jsonb", row.Filter), "group_by": gorm.Expr("?::jsonb", row.GroupBy), "sort": gorm.Expr("?::jsonb", row.Sort), "columns": gorm.Expr("?::jsonb", row.Columns), "fixed_left": gorm.Expr("?::jsonb", row.FixedLeft), "page_size": row.PageSize, "updated_at": row.UpdatedAt}
		if e := tx.Table("query_views").Where("id=? AND deleted_at IS NULL", row.Id).Updates(updates).Error; e != nil {
			return e
		}
		if replaceMembers {
			if e := tx.Table("query_view_members").Where("view_id=? AND deleted_at IS NULL", row.Id).Updates(map[string]any{"deleted_at": time.Now().UTC()}).Error; e != nil {
				return e
			}
			if len(members) > 0 {
				if e := tx.Table("query_view_members").Create(members).Error; e != nil {
					return e
				}
			}
		}
		if req.SpaceIDs != nil {
			if e := tx.Exec(`DELETE FROM view_spaces WHERE view_id=?`, row.Id).Error; e != nil {
				return e
			}
			for _, space := range *req.SpaceIDs {
				if space = strings.TrimSpace(space); space != "" {
					if e := tx.Exec(`INSERT INTO view_spaces(view_id,space_id,created_at) VALUES(?,?,now())`, row.Id, space).Error; e != nil {
						return e
					}
				}
			}
		}
		return nil
	})
	return e
}

func trimFolderScope(scope string) string {
	if scope == "personal" {
		return "personal"
	}
	return "space"
}

func readBusinessIDs(settings *queryviews.Settings) []string {
	if settings == nil {
		return nil
	}
	return settings.ReadBusinessIDs
}

func (l *QueryViewLogic) hasBusinessReadMembers(viewID string, settings *queryviews.Settings) (bool, error) {
	if settings != nil && settings.ReadBusinessIDs != nil {
		return len(settings.ReadBusinessIDs) > 0, nil
	}
	if l.svcCtx.DefaultDB == nil {
		return false, nil
	}
	current, err := l.listSettings(viewID)
	return len(current.ReadBusinessIDs) > 0, err
}
