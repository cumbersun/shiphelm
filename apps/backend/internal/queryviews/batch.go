package queryviews

import "context"

// BatchSettings uses the same decoding and inherited grants as individual reads.
// Results belong to one list request; permission changes are never cached across requests.
func (s Store) BatchSettings(ctx context.Context, ids []string) (map[string]Settings, map[string]Folder, error) {
	settings := make(map[string]Settings, len(ids))
	folders := make(map[string]Folder)
	if len(ids) == 0 {
		return settings, folders, nil
	}
	for _, id := range ids {
		settings[id], _ = decodeSettings("", "", 0)
	}
	var rows []struct {
		ViewID, FolderID, Settings string
		Revision                   int64
	}
	db := s.DB.WithContext(ctx)
	if err := db.Raw(`SELECT view_id::text AS view_id,COALESCE(folder_id::text,'') AS folder_id,settings::text,revision FROM query_view_settings WHERE view_id IN ?`, ids).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	folderIDs := []string{}
	seen := map[string]bool{}
	for _, row := range rows {
		value, err := decodeSettings(row.FolderID, row.Settings, row.Revision)
		if err != nil {
			return nil, nil, err
		}
		settings[row.ViewID] = value
		if row.FolderID != "" && !seen[row.FolderID] {
			seen[row.FolderID] = true
			folderIDs = append(folderIDs, row.FolderID)
		}
	}
	if len(folderIDs) > 0 {
		var rows []Folder
		if err := db.Raw(folderSelect+` WHERE f.id IN ? AND f.deleted_at IS NULL`, folderIDs).Scan(&rows).Error; err != nil {
			return nil, nil, err
		}
		for _, row := range rows {
			folders[row.ID] = row
		}
	}
	return settings, folders, nil
}
