package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gorm.io/gorm"
)

type queryViewListManagement struct {
	settings map[string]queryviews.Settings
	folders  map[string]queryviews.Folder
	spaces   map[string][]string
}

func (l *QueryViewLogic) preloadListManagement(ids []string) error {
	if l.svcCtx.DefaultDB == nil || len(ids) == 0 {
		return nil
	}
	settings, folders, err := l.managementStore().BatchSettings(l.ctx, ids)
	if err != nil {
		return err
	}
	for _, value := range settings {
		if value.FolderID != "" {
			if _, ok := folders[value.FolderID]; !ok {
				return gorm.ErrRecordNotFound
			}
		}
	}
	batch := &queryViewListManagement{settings: settings, folders: folders}
	if model, ok := l.svcCtx.ViewSpacesModel.(interface {
		FindByViewIDs(context.Context, []string) (map[string][]string, error)
	}); ok {
		// Individual association reads historically ignore errors; retain that fallback.
		batch.spaces, _ = model.FindByViewIDs(l.ctx, ids)
	}
	l.listManagement = batch
	return nil
}
func (l *QueryViewLogic) listSettings(id string) (queryviews.Settings, error) {
	if l.listManagement != nil {
		if settings, ok := l.listManagement.settings[id]; ok {
			return settings, nil
		}
	}
	return l.managementStore().Settings(l.ctx, id)
}
func (l *QueryViewLogic) listFolder(id string) (queryviews.Folder, error) {
	if l.listManagement != nil {
		folder, ok := l.listManagement.folders[id]
		if ok {
			return folder, nil
		}
	}
	return l.managementStore().Folder(l.ctx, id)
}
