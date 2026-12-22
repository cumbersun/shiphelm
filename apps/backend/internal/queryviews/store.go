/*
 * @file internal/queryviews/store.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package queryviews

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrForbidden = errors.New("无权执行此操作")
var ErrConflict = errors.New("视图已被其他人修改，请刷新后重试")

type Store struct{ DB *gorm.DB }

// Child businesses belong to the spaces linked to their active root business.
const availableBusinessFrom = ` FROM business b
    LEFT JOIN business p ON p.id=b.parent_id
    JOIN space_business sb ON sb.business_id=COALESCE(b.parent_id,b.id) AND sb.deleted_at IS NULL
    WHERE sb.space_id=? AND b.deleted_at IS NULL AND b.status='ACTIVE'
    AND (b.parent_id IS NULL OR (p.parent_id IS NULL AND p.deleted_at IS NULL AND p.status='ACTIVE'))`

func (s Store) Catalog(ctx context.Context, space string, a Actor, visibleViewIDs ...string) (Catalog, error) {
	out := Catalog{Folders: []Folder{}, Businesses: []Business{}, Favorites: []Favorite{}, CanCreateRoot: CanCreateRootFolder(a, space), CanCreateSpaceView: CanCreateSpaceView(a, space)}
	db := s.DB.WithContext(ctx)
	if err := db.Raw(folderSelect+` WHERE f.space_id=? AND f.deleted_at IS NULL ORDER BY f.created_at,f.id`, space).Scan(&out.Folders).Error; err != nil {
		return out, err
	}
	// Only authorized view IDs from the logic layer may seed display-only paths.
	paths := map[string]bool{}
	if len(visibleViewIDs) > 0 {
		var folderIDs []string
		if err := db.Raw(`SELECT DISTINCT folder_id FROM query_view_settings WHERE view_id IN ? AND folder_id IS NOT NULL`, visibleViewIDs).Scan(&folderIDs).Error; err != nil {
			return out, err
		}
		byID := map[string]Folder{}
		for _, f := range out.Folders {
			byID[f.ID] = f
		}
		for _, id := range folderIDs {
			for id != "" && !paths[id] {
				f, ok := byID[id]
				if !ok {
					break
				}
				paths[id] = true
				id = f.ParentID
			}
		}
	}
	visible := []Folder{}
	for _, f := range out.Folders {
		f.DisplayOnly = !CanReadFolder(a, f)
		if f.DisplayOnly && !paths[f.ID] {
			continue
		}
		f.CanMaintain = CanMaintainFolder(a, f)
		f.CanCreateChild = f.ParentID == "" && f.CanMaintain
		if f.DisplayOnly {
			// Path disclosure does not disclose the folder's grants or confer operations.
			f.OwnerID = ""
			f.ReadUserIDs = []string{}
			f.WriteUserIDs = []string{}
			f.CanMaintain = false
			f.CanCreateChild = false
		}
		visible = append(visible, f)
	}
	out.Folders = visible
	if err := db.Raw(`SELECT DISTINCT b.id,b.name,COALESCE(b.parent_id::text,'') AS parent_id`+availableBusinessFrom+` ORDER BY b.name,b.id`, space).Scan(&out.Businesses).Error; err != nil {
		return out, err
	}
	if err := s.populateBusinessMembers(ctx, out.Businesses); err != nil {
		return out, err
	}
	err := db.Raw(`SELECT kind,target_id AS id FROM query_view_favorites WHERE user_id=?`, a.ID).Scan(&out.Favorites).Error
	return out, err
}
func (s Store) Folder(ctx context.Context, id string) (Folder, error) {
	return loadFolder(s.DB.WithContext(ctx), id, false)
}
func loadFolder(db *gorm.DB, id string, lock bool) (Folder, error) {
	var f Folder
	q := folderSelect + ` WHERE f.id=? AND f.deleted_at IS NULL`
	r := db.Raw(q, id).Scan(&f)
	if r.Error != nil {
		return f, r.Error
	}
	if r.RowsAffected == 0 {
		return f, gorm.ErrRecordNotFound
	}
	if lock && f.ParentID != "" {
		var parent string
		if err := db.Raw(`SELECT id FROM query_view_folders WHERE id=? AND deleted_at IS NULL FOR UPDATE`, f.ParentID).Scan(&parent).Error; err != nil {
			return f, err
		}
		if parent == "" {
			return f, gorm.ErrRecordNotFound
		}
	}
	if lock {
		parentID := f.ParentID
		// Parent before child matches directory deletion and grant updates.
		locked := db.Raw(q+` FOR UPDATE OF f`, id).Scan(&f)
		if locked.Error != nil {
			return f, locked.Error
		}
		if locked.RowsAffected == 0 {
			return f, gorm.ErrRecordNotFound
		}
		if f.ParentID != parentID {
			return f, ErrConflict
		}
	}
	return f, nil
}
func validateFolderName(name string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 20 {
		return fmt.Errorf("文件夹名称须为 1–20 字")
	}
	return nil
}
func (s Store) CreateFolder(ctx context.Context, f Folder, a Actor) (Folder, error) {
	f.Name = strings.TrimSpace(f.Name)
	f.ID = uuid.NewString()
	f.Scope = trimmedFolderScope(f.Scope)
	if f.Scope == "personal" {
		f.OwnerID = a.ID
		f.BusinessID = ""
	}
	if err := normalizeFolderGrants(&f); err != nil {
		return f, err
	}
	if err := validateFolderName(f.Name); err != nil {
		return f, err
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if f.ParentID != "" {
			p, e := loadFolder(tx, f.ParentID, true)
			if e != nil {
				return e
			}
			if p.ParentID != "" || p.SpaceID != f.SpaceID {
				return fmt.Errorf("文件夹最多两级，父级须属于当前空间")
			}
			f.BusinessID = p.BusinessID
			f.Scope = p.Scope
			f.OwnerID = p.OwnerID
			f.ReadUserIDs = p.ReadUserIDs
			f.WriteUserIDs = p.WriteUserIDs
		}
		if (f.ParentID == "" && f.Scope != "personal" && !CanCreateRootFolder(a, f.SpaceID)) || !CanMaintainFolder(a, f) {
			return ErrForbidden
		}
		if f.BusinessID != "" && f.Scope != "personal" {
			var count int64
			if e := tx.Raw(`SELECT count(DISTINCT b.id)`+availableBusinessFrom+` AND b.id=?`, f.SpaceID, f.BusinessID).Scan(&count).Error; e != nil {
				return e
			}
			if count != 1 {
				return fmt.Errorf("请选择当前空间有效的业务线")
			}
		}
		return insertFolder(tx, f)
	})
	if err != nil {
		return f, folderError(err)
	}
	f, err = s.Folder(ctx, f.ID)
	f.CanMaintain = CanMaintainFolder(a, f)
	f.CanCreateChild = f.ParentID == "" && f.CanMaintain
	return f, err
}
func folderError(err error) error {
	if err != nil && strings.Contains(err.Error(), "23505") {
		return fmt.Errorf("同级下已存在同名文件夹或该业务线已归档")
	}
	return err
}

// FolderUpdate keeps omitted placement fields unchanged for legacy rename requests.
type FolderUpdate struct {
	ReadUserIDs  *[]string `json:"readUserIds,omitempty"`
	WriteUserIDs *[]string `json:"writeUserIds,omitempty"`
	Name         string    `json:"name"`
	BusinessID   *string   `json:"businessId,omitempty"`
	ParentID     *string   `json:"parentId,omitempty"`
}

func (s Store) RenameFolder(ctx context.Context, id, name string, a Actor) error {
	_, err := s.UpdateFolder(ctx, id, FolderUpdate{Name: name}, a)
	return err
}
func (s Store) UpdateFolder(ctx context.Context, id string, patch FolderUpdate, a Actor) (Folder, error) {
	patch.Name = strings.TrimSpace(patch.Name)
	if err := validateFolderName(patch.Name); err != nil {
		return Folder{}, err
	}
	var result Folder
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := loadFolder(tx, id, true)
		if err != nil {
			return err
		}
		if !CanMaintainFolder(a, current) {
			return ErrForbidden
		}
		next := current
		next.Name = patch.Name
		if current.ParentID != "" && (patch.ReadUserIDs != nil || patch.WriteUserIDs != nil) {
			return fmt.Errorf("二级文件夹继承一级权限，请在一级文件夹调整授权")
		}
		if patch.ReadUserIDs != nil {
			next.ReadUserIDs = *patch.ReadUserIDs
		}
		if patch.WriteUserIDs != nil {
			next.WriteUserIDs = *patch.WriteUserIDs
		}
		if err := normalizeFolderGrants(&next); err != nil {
			return err
		}
		if patch.ParentID != nil {
			next.ParentID = strings.TrimSpace(*patch.ParentID)
		}
		if patch.BusinessID != nil {
			next.BusinessID = strings.TrimSpace(*patch.BusinessID)
		}
		if (current.ParentID == "") != (next.ParentID == "") {
			return fmt.Errorf("文件夹层级不可修改")
		}
		if next.ParentID != "" {
			parent, err := loadFolder(tx, next.ParentID, true)
			if err != nil {
				return err
			}
			if parent.ID == id || parent.ParentID != "" || parent.SpaceID != current.SpaceID {
				return fmt.Errorf("文件夹最多两级，父级须属于当前空间")
			}
			if !sameFolderScope(current, parent) {
				return fmt.Errorf("二级文件夹只能移动到同一归属的一级文件夹")
			}
			if patch.BusinessID != nil && next.BusinessID != parent.BusinessID {
				return fmt.Errorf("所属业务线须与上级文件夹一致")
			}
			next.BusinessID = parent.BusinessID
		}
		if !CanMaintainFolder(a, next) {
			return ErrForbidden
		}
		if next.BusinessID != "" && next.Scope != "personal" {
			var count int64
			if err := tx.Raw(`SELECT count(DISTINCT b.id)`+availableBusinessFrom+` AND b.id=?`, next.SpaceID, next.BusinessID).Scan(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return fmt.Errorf("请选择当前空间有效的业务线")
			}
		}
		readers, writers := "[]", "[]"
		if next.ParentID == "" {
			if err := validateFolderUsers(tx, next); err != nil {
				return err
			}
			readers, writers = folderGrantJSON(next.ReadUserIDs), folderGrantJSON(next.WriteUserIDs)
		}
		if err := tx.Exec(`UPDATE query_view_folders SET name=?,business_id=NULLIF(?,'')::uuid,parent_id=NULLIF(?,'')::uuid,read_user_ids=?::jsonb,write_user_ids=?::jsonb WHERE id=?`, next.Name, next.BusinessID, next.ParentID, readers, writers, id).Error; err != nil {
			return err
		}
		if next.BusinessID != current.BusinessID || next.ParentID != current.ParentID || patch.ReadUserIDs != nil || patch.WriteUserIDs != nil {
			if next.ParentID == "" {
				if err := tx.Exec(`UPDATE query_view_folders SET business_id=NULLIF(?,'')::uuid WHERE parent_id=? AND deleted_at IS NULL`, next.BusinessID, id).Error; err != nil {
					return err
				}
			}
		}
		next.CanMaintain = CanMaintainFolder(a, next)
		next.CanCreateChild = next.ParentID == "" && next.CanMaintain
		result = next
		return nil
	})
	return result, folderError(err)
}
func (s Store) DeleteFolder(ctx context.Context, id string, a Actor) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		f, e := loadFolder(tx, id, true)
		if e != nil {
			return e
		}
		if !CanMaintainFolder(a, f) {
			return ErrForbidden
		}
		if f.ParentID != "" {
			// A child folder only organizes views. Removing it moves both space
			// and personal views to the parent without touching ACL or navigation.
			if e = tx.Exec(`UPDATE query_view_settings SET folder_id=?,
				settings=jsonb_set(settings,'{folderId}',to_jsonb(?::text)),revision=revision+1
				WHERE folder_id=?`, f.ParentID, f.ParentID, id).Error; e != nil {
				return e
			}
			if e = tx.Exec(`DELETE FROM query_view_favorites WHERE kind='folder' AND target_id=?`, id).Error; e != nil {
				return e
			}
			return tx.Exec(`UPDATE query_view_folders SET deleted_at=now() WHERE id=? AND deleted_at IS NULL`, id).Error
		}
		var folders []string
		if e = tx.Raw(`SELECT id FROM query_view_folders WHERE (id=? OR parent_id=?) AND deleted_at IS NULL ORDER BY id FOR UPDATE`, id, id).Scan(&folders).Error; e != nil {
			return e
		}
		var views []struct{ ID, Scope, CreatedBy string }
		if e = tx.Raw(`SELECT v.id,v.scope,v.created_by FROM query_views v
			JOIN query_view_settings s ON s.view_id=v.id
			WHERE s.folder_id IN ? AND v.deleted_at IS NULL ORDER BY v.id FOR UPDATE OF v`, folders).Scan(&views).Error; e != nil {
			return e
		}
		ids := make([]string, 0, len(views))
		personalIDs := make([]string, 0)
		for _, view := range views {
			if f.Scope == "space" && view.Scope == "personal" {
				personalIDs = append(personalIDs, view.ID)
				continue
			}
			if !(f.Scope == "space" && view.Scope == "space") && !CanMaintainView(a, view.CreatedBy, view.Scope) {
				return fmt.Errorf("%w：文件夹包含无权删除的视图，请先移出这些视图或联系创建者", ErrForbidden)
			}
			ids = append(ids, view.ID)
		}
		// Removing a space directory never deletes personal views or changes their ACL.
		// Detach both representations of placement and invalidate outstanding drafts.
		if len(personalIDs) > 0 {
			if e = tx.Exec(`UPDATE query_view_settings SET folder_id=NULL,
				settings=jsonb_set(settings,'{folderId}','""'::jsonb),revision=revision+1
				WHERE view_id IN ? AND folder_id IN ?`, personalIDs, folders).Error; e != nil {
				return e
			}
		}
		// Match individual view deletion: retain configuration/ACL for soft-deleted
		// views, delete quick filters, and remove user navigation references atomically.
		if len(ids) > 0 {
			for _, query := range []string{
				`UPDATE query_views SET deleted_at=now(),updated_at=now() WHERE id IN ? AND deleted_at IS NULL`,
				`UPDATE query_view_quick_filters SET deleted_at=now(),updated_at=now() WHERE view_id IN ? AND deleted_at IS NULL`,
				`DELETE FROM query_view_favorites WHERE kind='view' AND target_id IN ?`,
				`DELETE FROM user_view_pins WHERE view_id IN ?`,
			} {
				if e = tx.Exec(query, ids).Error; e != nil {
					return e
				}
			}
		}
		if e = tx.Exec(`DELETE FROM query_view_favorites WHERE kind='folder' AND target_id IN ?`, folders).Error; e != nil {
			return e
		}
		return tx.Exec(`UPDATE query_view_folders SET deleted_at=now() WHERE id IN ? AND deleted_at IS NULL`, folders).Error
	})
}
func (s Store) Settings(ctx context.Context, id string) (Settings, error) {
	return readSettings(s.DB.WithContext(ctx), id)
}
func readSettings(db *gorm.DB, id string) (Settings, error) {
	var row struct {
		FolderID string
		Settings string
		Revision int64
	}
	r := db.Raw(`SELECT COALESCE(folder_id::text,'') AS folder_id,settings::text,revision FROM query_view_settings WHERE view_id=?`, id).Scan(&row)
	if r.Error != nil {
		return Settings{}, r.Error
	}
	return decodeSettings(row.FolderID, row.Settings, row.Revision)
}
func decodeSettings(folderID, raw string, revision int64) (Settings, error) {
	out := Settings{ViewType: "condition", Color: "none", ItemIDs: []string{}, ColumnWidths: map[string]int{}, ColumnNames: map[string]string{}, FixedLeft: []string{}}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return out, err
		}
	}
	out.initializeCollections()
	out.FolderID, out.Revision = folderID, revision
	return out, nil
}

func writeSettings(db *gorm.DB, id string, v Settings) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return db.Exec(`INSERT INTO query_view_settings(view_id,folder_id,settings,revision) VALUES(?,NULLIF(?,'')::uuid,?::jsonb,1) ON CONFLICT(view_id) DO UPDATE SET folder_id=excluded.folder_id,settings=excluded.settings,revision=query_view_settings.revision+1`, id, v.FolderID, string(raw)).Error
}
func (s Store) SaveSettings(ctx context.Context, id, space string, v Settings, a Actor, canEditInfo bool) (Settings, error) {
	return s.SaveSettingsWithMutation(ctx, id, space, v, a, canEditInfo, nil)
}

// SaveSettingsWithMutation guards all view changes with the same revision lock and transaction.
func (s Store) SaveSettingsWithMutation(ctx context.Context, id, space string, v Settings, a Actor, canEditInfo bool, mutate func(*gorm.DB) error) (Settings, error) {
	if e := v.Validate(); e != nil {
		return v, e
	}
	e := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Folder grants/deletion lock roots before touching views. Use the same
		// order here so revocation cannot deadlock a configuration save.
		before, err := readSettings(tx, id)
		if err != nil {
			return err
		}
		roots := []string{}
		for _, folderID := range []string{before.FolderID, v.FolderID} {
			if folderID == "" {
				continue
			}
			folder, err := loadFolder(tx, folderID, false)
			if err != nil {
				return err
			}
			rootID := folder.ID
			if folder.ParentID != "" {
				rootID = folder.ParentID
			}
			if !slices.Contains(roots, rootID) {
				roots = append(roots, rootID)
			}
		}
		slices.Sort(roots)
		for _, rootID := range roots {
			if _, err := loadFolder(tx, rootID, true); err != nil {
				return err
			}
		}
		var locked string
		if e := tx.Raw(`SELECT id FROM query_views WHERE id=? AND deleted_at IS NULL FOR UPDATE`, id).Scan(&locked).Error; e != nil {
			return e
		}
		if locked == "" {
			return gorm.ErrRecordNotFound
		}
		current, e := readSettings(tx, id)
		if e != nil {
			return e
		}
		if current.Revision != v.Revision {
			return ErrConflict
		}
		if v.ReadBusinessIDs == nil {
			v.ReadBusinessIDs = current.ReadBusinessIDs
		}
		if !slices.Equal(v.ReadBusinessIDs, current.ReadBusinessIDs) {
			if !canEditInfo {
				return ErrForbidden
			}
			if err := validateReadBusinesses(tx, space, v.ReadBusinessIDs); err != nil {
				return err
			}
		}
		PreserveSourceSpaces(&v, current)
		// Sources are view information, not collaborator-editable query configuration.
		if !canEditInfo && !slices.Equal(SourceSpaces(v, nil), SourceSpaces(current, nil)) {
			return ErrForbidden
		}
		if current.Revision > 0 && current.ViewType != v.ViewType {
			return fmt.Errorf("视图类型创建后不可修改")
		}
		if v.FolderID != "" {
			folder, e := loadFolder(tx, v.FolderID, true)
			if e != nil {
				return e
			}
			if folder.SpaceID != space {
				return fmt.Errorf("所属文件夹必须位于视图所属空间")
			}
			if current.FolderID != v.FolderID && !CanReadFolder(a, folder) {
				return ErrForbidden
			}
		}
		if current.FolderID != v.FolderID {
			if !canEditInfo {
				return ErrForbidden
			}
			if v.FolderID != "" {
				f, e := loadFolder(tx, v.FolderID, true)
				if e != nil {
					return e
				}
				if f.SpaceID != space {
					return fmt.Errorf("所属文件夹必须位于视图所属空间")
				}
				if !CanReadFolder(a, f) {
					return ErrForbidden
				}
			}
		}
		if !canEditInfo && current.Description != v.Description {
			return ErrForbidden
		}
		if err := writeSettings(tx, id, v); err != nil {
			return err
		}
		if mutate != nil {
			return mutate(tx)
		}
		return nil
	})
	if e != nil {
		return v, e
	}
	return s.Settings(ctx, id)
}
func (s Store) SetFavorite(ctx context.Context, kind, id string, on bool, a Actor) error {
	if kind != "view" && kind != "folder" {
		return fmt.Errorf("无效的收藏类型")
	}

	db := s.DB.WithContext(ctx)
	if kind == "view" {
		if on {
			return db.Exec(`INSERT INTO query_view_favorites(user_id,kind,target_id) VALUES(?,?,?) ON CONFLICT DO NOTHING`, a.ID, kind, id).Error
		}
		return db.Exec(`DELETE FROM query_view_favorites WHERE user_id=? AND kind=? AND target_id=?`, a.ID, kind, id).Error
	}
	// Both operations are one atomic statement and include only current live descendants.
	targets := `WITH target_folders AS (
        SELECT id FROM query_view_folders WHERE deleted_at IS NULL AND (id=? OR parent_id=?)
    ), targets AS (
        SELECT 'folder' AS kind,id AS target_id FROM target_folders
        UNION ALL
        SELECT 'view',s.view_id FROM query_view_settings s
        JOIN query_views v ON v.id=s.view_id AND v.deleted_at IS NULL
        JOIN target_folders f ON f.id=s.folder_id
    ) `
	if on {
		return db.Exec(targets+`INSERT INTO query_view_favorites(user_id,kind,target_id)
            SELECT ?,kind,target_id FROM targets ON CONFLICT DO NOTHING`, id, id, a.ID).Error
	}
	return db.Exec(targets+`DELETE FROM query_view_favorites fav USING targets t
        WHERE fav.user_id=? AND fav.kind=t.kind AND fav.target_id=t.target_id`, id, id, a.ID).Error
}
