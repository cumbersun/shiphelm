package handler

import (
	"context"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"golang.org/x/sync/errgroup"
)

// workbenchObjectReader shares rows between permission checks and presentation
// within ONE request. Never store it on ServiceContext or reuse across users or
// requests: permissions, assignments and deletions must be read again next time.
// Each entity cache is sequential. Summary prefetch may read DISTINCT entity
// caches in parallel, and must finish before the normal permission traversal.
type workbenchObjectReader struct {
	service        *svc.ServiceContext
	permissionOnly bool
	displayOnly    bool
	taskNumbers    map[string]string
	requirements   readBatch[*model.Requirements]
	tasks          readBatch[*model.WorkItems]
	bugs           readBatch[*model.Bugs]
	projects       readBatch[*model.Projects]
	feedback       readBatch[repo.FeedbackTicketRecord]
	projectSpaces  readBatch[workbenchProjectSpace]
}

// Presence with the zero value records a missing/deleted row. Failed reads are
// never remembered. Returning only requested IDs prevents a cached permission
// candidate from leaking into a later, narrower presentation query.
type readBatch[T any] struct{ rows map[string]T }

func (b *readBatch[T]) load(ids []string, fetch func([]string) ([]T, error), key func(T) string) ([]T, error) {
	ids = uniqueWorkbenchIDs(ids)
	missing := []string{}
	for _, id := range ids {
		if _, ok := b.rows[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		rows, err := fetch(missing)
		if err != nil {
			return nil, err
		}
		if b.rows == nil {
			b.rows = make(map[string]T)
		}
		var zero T
		for _, id := range missing {
			b.rows[id] = zero
		}
		for _, row := range rows {
			if id := key(row); id != "" {
				b.rows[id] = row
			}
		}
	}
	out := make([]T, 0, len(ids))
	for _, id := range ids {
		row := b.rows[id]
		if key(row) != "" {
			out = append(out, row)
		}
	}
	return out, nil
}

func (r *workbenchObjectReader) loadRequirements(ctx context.Context, ids []string) ([]*model.Requirements, error) {
	return r.requirements.load(ids, func(ids []string) ([]*model.Requirements, error) {
		return loadNotificationRows[model.Requirements](ctx, r.service.RequirementsModel, ids, r.permissionOnly, r.displayOnly)
	}, func(row *model.Requirements) string {
		if row == nil {
			return ""
		}
		return row.Id
	})
}
func (r *workbenchObjectReader) loadTasks(ctx context.Context, ids []string) ([]*model.WorkItems, error) {
	return r.tasks.load(ids, func(ids []string) ([]*model.WorkItems, error) {
		if r.displayOnly {
			if projected, ok := r.service.WorkItemsModel.(notificationTaskModel); ok {
				rows, numbers, err := projected.FindNotificationTaskRows(ctx, ids)
				if err != nil {
					return nil, err
				}
				if r.taskNumbers == nil {
					r.taskNumbers = map[string]string{}
				}
				for id, no := range numbers {
					r.taskNumbers[id] = no
				}
				return rows, nil
			}
		}
		return loadNotificationRows[model.WorkItems](ctx, r.service.WorkItemsModel, ids, r.permissionOnly, r.displayOnly)
	}, func(row *model.WorkItems) string {
		if row == nil {
			return ""
		}
		return row.Id
	})
}
func (r *workbenchObjectReader) loadBugs(ctx context.Context, ids []string) ([]*model.Bugs, error) {
	return r.bugs.load(ids, func(ids []string) ([]*model.Bugs, error) {
		return loadNotificationRows[model.Bugs](ctx, r.service.BugsModel, ids, r.permissionOnly, r.displayOnly)
	}, func(row *model.Bugs) string {
		if row == nil {
			return ""
		}
		return row.Id
	})
}
func (r *workbenchObjectReader) loadProjects(ctx context.Context, ids []string) ([]*model.Projects, error) {
	return r.projects.load(ids, func(ids []string) ([]*model.Projects, error) {
		return loadNotificationRows[model.Projects](ctx, r.service.ProjectsModel, ids, r.permissionOnly, r.displayOnly)
	}, func(row *model.Projects) string {
		if row == nil {
			return ""
		}
		return row.Id
	})
}
func (r *workbenchObjectReader) loadFeedback(ctx context.Context, ids []string) ([]repo.FeedbackTicketRecord, error) {
	return r.feedback.load(ids, func(ids []string) ([]repo.FeedbackTicketRecord, error) {
		return logic.FeedbackMentionTargets(ctx, r.service, ids)
	}, func(row repo.FeedbackTicketRecord) string { return row.ID })
}

type workbenchProjectSpace struct{ ID, SpaceID string }

func (r *workbenchObjectReader) loadProjectSpaces(ctx context.Context, ids []string) (map[string]string, error) {
	rows, err := r.projectSpaces.load(ids, func(ids []string) ([]workbenchProjectSpace, error) {
		spaces, err := batchWorkbenchProjectSpaces(ctx, r.service, ids)
		if err != nil {
			return nil, err
		}
		rows := make([]workbenchProjectSpace, 0, len(spaces))
		for id, space := range spaces {
			rows = append(rows, workbenchProjectSpace{ID: id, SpaceID: space})
		}
		return rows, nil
	}, func(row workbenchProjectSpace) string { return row.ID })
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.ID] = row.SpaceID
	}
	return out, nil
}

// Optional projection keeps existing repository fakes/adapters compatible.
// Partial rows live only in dedicated notification readers, never edit callers.
type notificationRowsModel[T any] interface {
	FindByIDs(context.Context, []string) ([]*T, error)
}
type notificationPermissionModel[T any] interface {
	FindNotificationPermissionRows(context.Context, []string) ([]*T, error)
}

type notificationDisplayModel[T any] interface {
	FindNotificationDisplayRows(context.Context, []string) ([]*T, error)
}
type notificationTaskModel interface {
	FindNotificationTaskRows(context.Context, []string) ([]*model.WorkItems, map[string]string, error)
}

func loadNotificationRows[T any](ctx context.Context, m notificationRowsModel[T], ids []string, permissionOnly, displayOnly bool) ([]*T, error) {
	if permissionOnly {
		if projected, ok := m.(notificationPermissionModel[T]); ok {
			return projected.FindNotificationPermissionRows(ctx, ids)
		}
	}
	if displayOnly {
		if projected, ok := m.(notificationDisplayModel[T]); ok {
			return projected.FindNotificationDisplayRows(ctx, ids)
		}
	}
	return m.FindByIDs(ctx, ids)
}
func (r *workbenchObjectReader) prefetchSummary(ctx context.Context, groups []notifications.Group) error {
	ids := workbenchObjectIDs{}
	for _, g := range groups {
		ids[g.ObjectType] = append(ids[g.ObjectType], g.ObjectID)
	}
	jobs, cctx := errgroup.WithContext(ctx)
	jobs.SetLimit(3)
	if r.service.WorkItemsModel != nil {
		jobs.Go(func() error { _, err := r.loadTasks(cctx, ids[string(types.ActivityObjectTypeTask)]); return err })
	}
	if r.service.BugsModel != nil {
		jobs.Go(func() error { _, err := r.loadBugs(cctx, ids[string(types.ActivityObjectTypeBug)]); return err })
	}
	if r.service.ProjectsModel != nil {
		jobs.Go(func() error { _, err := r.loadProjects(cctx, ids[string(types.ActivityObjectTypeProject)]); return err })
	}
	return jobs.Wait()
}
