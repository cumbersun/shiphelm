/*
 * @file internal/queryviews/copy.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package queryviews

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CopyView duplicates configuration, ACL, quick filters and fixed membership atomically.
// Favorites and pins belong to the user and are intentionally not copied.
func (s Store) CopyView(ctx context.Context, id, name, folderID string, a Actor) (string, error) {
	target := uuid.NewString()
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return copyView(tx, id, target, name, folderID, a) })
	return target, err
}
func copyView(tx *gorm.DB, source, target, name, folderID string, a Actor) error {
	user := a.ID
	var locked struct{ ID, SpaceID, Scope string }
	if e := tx.Raw(`SELECT id,scope,COALESCE(space_id::text,'') AS space_id FROM query_views WHERE id=? AND deleted_at IS NULL FOR UPDATE`, source).Scan(&locked).Error; e != nil {
		return e
	}
	if locked.ID == "" {
		return gorm.ErrRecordNotFound
	}
	if name == "" {
		if e := tx.Raw(`SELECT left(name,47)||' 副本' FROM query_views WHERE id=?`, source).Scan(&name).Error; e != nil {
			return e
		}
	}
	if e := tx.Exec(`INSERT INTO query_views(id,name,entity,scope,visibility,space_id,filter,group_by,sort,columns,page_size,created_by,created_at,updated_at) SELECT ?,?,entity,scope,visibility,space_id,filter,group_by,sort,columns,page_size,?,now(),now() FROM query_views WHERE id=?`, target, name, user, source).Error; e != nil {
		return e
	}
	if e := tx.Exec(`INSERT INTO query_view_members(id,view_id,user_id,group_id,permission,created_at,created_by,updated_by) SELECT gen_random_uuid(),?,user_id,group_id,permission,now(),?,? FROM query_view_members WHERE view_id=? AND deleted_at IS NULL`, target, user, user, source).Error; e != nil {
		return e
	}
	if e := tx.Exec(`INSERT INTO view_spaces(view_id,space_id,created_at) SELECT ?,space_id,now() FROM view_spaces WHERE view_id=?`, target, source).Error; e != nil {
		return e
	}
	if e := tx.Exec(`INSERT INTO query_view_quick_filters(id,view_id,name,combine_logic,filter,created_by,created_at,updated_at) SELECT gen_random_uuid(),?,name,combine_logic,filter,?,now(),now() FROM query_view_quick_filters WHERE view_id=? AND deleted_at IS NULL`, target, user, source).Error; e != nil {
		return e
	}
	settings, e := readSettings(tx, source)
	if e != nil {
		return e
	}
	if folderID != "" {
		settings.FolderID = folderID
	}
	if settings.FolderID != "" {
		folder, err := loadFolder(tx, settings.FolderID, false)
		if err != nil {
			return err
		}
		if !CanReadFolder(a, folder) {
			if folderID != "" {
				return ErrForbidden
			}
			// Copying a readable view never grants permission to add to its folder.
			settings.FolderID = ""
		} else if folder.SpaceID != locked.SpaceID {
			return fmt.Errorf("所属文件夹必须位于视图所属空间")
		}
	}
	return writeSettings(tx, target, settings)
}
func (s Store) CopyFolder(ctx context.Context, id string, a Actor) (Folder, error) {
	var result Folder
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		source, e := loadFolder(tx, id, true)
		if e != nil {
			return e
		}
		if source.ParentID == "" {
			return fmt.Errorf("仅支持复制二级文件夹")
		}
		if !CanMaintainFolder(a, source) {
			return ErrForbidden
		}
		// Lock the common parent to serialize sibling name allocation and deletion.
		if _, e = loadFolder(tx, source.ParentID, true); e != nil {
			return e
		}
		base := []rune(source.Name)
		if len(base) > 15 {
			base = base[:15]
		}
		name := string(base) + " 副本"
		for n := 2; ; n++ {
			var count int64
			if e = tx.Raw(`SELECT count(*) FROM query_view_folders WHERE parent_id=? AND name=? AND deleted_at IS NULL`, source.ParentID, name).Scan(&count).Error; e != nil {
				return e
			}
			if count == 0 {
				break
			}
			suffix := fmt.Sprintf(" 副本 %d", n)
			stem := base
			if len(stem)+len([]rune(suffix)) > 20 {
				stem = stem[:20-len([]rune(suffix))]
			}
			name = string(stem) + suffix
		}
		result = source
		result.ID = uuid.NewString()
		result.Name = name
		result.CanMaintain = true
		if e = insertFolder(tx, result); e != nil {
			return e
		}

		return nil
	})
	return result, folderError(err)
}
