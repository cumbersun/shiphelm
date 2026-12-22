package queryviews

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
)

// A child always reads its root's grants; no duplicated ACL can become stale.
const folderSelect = `SELECT f.id,f.space_id,COALESCE(f.business_id::text,'') AS business_id,COALESCE(f.parent_id::text,'') AS parent_id,f.name,
    COALESCE(p.scope,f.scope) AS scope,COALESCE(p.owner_id::text,f.owner_id::text,'') AS owner_id,
    COALESCE(p.read_user_ids,f.read_user_ids) AS read_user_ids,COALESCE(p.write_user_ids,f.write_user_ids) AS write_user_ids
    FROM query_view_folders f LEFT JOIN query_view_folders p ON p.id=f.parent_id AND p.deleted_at IS NULL`

func normalizeFolderGrants(f *Folder) error {
	if f.Scope == "" {
		f.Scope = "space"
	}
	if f.Scope != "space" && f.Scope != "personal" {
		return fmt.Errorf("无效的文件夹归属")
	}
	for _, ids := range [][]string{f.ReadUserIDs, f.WriteUserIDs} {
		for _, id := range ids {
			if _, err := uuid.Parse(id); err != nil {
				return fmt.Errorf("文件夹仅支持指定人员授权")
			}
		}
	}
	if f.ReadUserIDs == nil {
		f.ReadUserIDs = []string{}
	}
	if f.WriteUserIDs == nil {
		f.WriteUserIDs = []string{}
	}
	if f.Scope == "space" {
		f.OwnerID = ""
		f.ReadUserIDs = []string{}
		f.WriteUserIDs = []string{}
	}
	return nil
}

func validateFolderUsers(tx *gorm.DB, f Folder) error {
	ids := []string{}
	seen := map[string]bool{}
	for _, id := range append(append([]string{}, f.ReadUserIDs...), f.WriteUserIDs...) {
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var count int64
	if err := tx.Raw(`SELECT count(*) FROM users WHERE id IN ?`, ids).Scan(&count).Error; err != nil {
		return err
	}
	if count != int64(len(ids)) {
		return fmt.Errorf("授权人员不存在")
	}
	return nil
}

func insertFolder(tx *gorm.DB, f Folder) error {
	readers, writers := "[]", "[]"
	if f.ParentID == "" {
		if err := validateFolderUsers(tx, f); err != nil {
			return err
		}
		readers, writers = folderGrantJSON(f.ReadUserIDs), folderGrantJSON(f.WriteUserIDs)
	}
	return tx.Exec(`INSERT INTO query_view_folders(id,space_id,business_id,parent_id,name,scope,owner_id,read_user_ids,write_user_ids)
        VALUES(?,?,NULLIF(?,'')::uuid,NULLIF(?,'')::uuid,?,?,NULLIF(?,'')::uuid,?::jsonb,?::jsonb)`,
		f.ID, f.SpaceID, f.BusinessID, f.ParentID, f.Name, f.Scope, f.OwnerID, readers, writers).Error
}

func (s Store) ReadableFolderViewIDs(ctxDB *gorm.DB, space string, a Actor) ([]string, error) {
	var folders []Folder
	if err := ctxDB.Raw(folderSelect+` WHERE f.space_id=? AND f.deleted_at IS NULL`, space).Scan(&folders).Error; err != nil {
		return nil, err
	}
	ids := []string{}
	for _, f := range folders {
		if CanReadFolder(a, f) {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return []string{}, nil
	}
	var views []string
	err := ctxDB.Raw(`SELECT view_id FROM query_view_settings WHERE folder_id IN ?`, ids).Scan(&views).Error
	return views, err
}

func (s Store) HiddenFolderViewIDs(db *gorm.DB, space string, a Actor) ([]string, error) {
	var folders []Folder
	if err := db.Raw(folderSelect+` WHERE f.space_id=? AND f.deleted_at IS NULL`, space).Scan(&folders).Error; err != nil {
		return nil, err
	}
	ids := []string{}
	for _, f := range folders {
		if !CanReadFolder(a, f) {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return []string{}, nil
	}
	var views []string
	err := db.Raw(`SELECT view_id FROM query_view_settings WHERE folder_id IN ?`, ids).Scan(&views).Error
	return views, err
}

func sameFolderScope(a, b Folder) bool { return a.Scope == b.Scope && a.OwnerID == b.OwnerID }

func folderGrantJSON(ids []string) string {
	if ids == nil {
		ids = []string{}
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

func trimmedFolderScope(scope string) string {
	if strings.TrimSpace(scope) == "" {
		return "space"
	}
	return strings.TrimSpace(scope)
}
