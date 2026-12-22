package handler

import (
	"context"
	"errors"

	"gateai_aicp/apps/backend/internal/notifications"
	"golang.org/x/sync/errgroup"
)

type notificationActionResult struct {
	Kind             string               `json:"kind,omitempty"`
	ID               string               `json:"id"`
	Status           string               `json:"status"`
	Group            *notifications.Group `json:"group,omitempty"`
	PreviousUnread   bool                 `json:"previousUnread"`
	PreviousArchived bool                 `json:"previousArchived"`
}

func applyNotificationActions(ctx context.Context, user string, req notificationActionRequest, groups []notifications.Group, states map[string]notifications.State, save func(context.Context, string, string, notifications.State, notifications.State) error) ([]notificationActionResult, error) {
	byID := map[string]notifications.Group{}
	for _, g := range groups {
		byID[g.ID] = g
	}

	unique := []notifications.Target{}
	seen := map[string]bool{}
	for _, target := range req.Targets {
		if !seen[target.ID] {
			seen[target.ID] = true
			unique = append(unique, target)
		}
	}
	results := make([]notificationActionResult, len(unique))
	// Each group keeps its own CAS/idempotency contract. Slots preserve request
	// order while at most four distinct groups can write concurrently.
	jobs, jobCtx := errgroup.WithContext(ctx)
	jobs.SetLimit(4)
	for i, target := range unique {
		if jobCtx.Err() != nil {
			break
		}
		jobs.Go(func() error {
			if err := jobCtx.Err(); err != nil {
				return err
			}
			g, ok := byID[target.ID]
			if !ok {
				results[i] = notificationActionResult{ID: target.ID, Status: "unavailable"}
				return nil
			}
			before := states[g.ID]
			var next notifications.State
			var err error
			if req.Action == "undo" {
				next, err = notifications.Undo(before, g, req.UndoOperationID)
			} else {
				next, err = notifications.Apply(before, g, target, req.Action, req.OperationID)
			}
			if err == nil {
				err = save(jobCtx, user, g.ID, before, next)
			}
			if errors.Is(err, notifications.ErrConflict) {
				results[i] = notificationActionResult{ID: g.ID, Status: "conflict"}
				return nil
			}
			if err != nil {
				return err
			}
			updated := g.WithState(next)
			previous := g
			if req.Action != "undo" {
				previous = g.WithState(notifications.State{Value: next.Before})
			}
			results[i] = notificationActionResult{ID: g.ID, Status: "ok", Group: &updated, PreviousUnread: previous.Unread, PreviousArchived: previous.Archived}
			return nil
		})
	}
	if err := jobs.Wait(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}
