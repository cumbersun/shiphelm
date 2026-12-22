package logic

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"github.com/zeromicro/go-zero/core/logx"
)

var (
	errAbeeTaskIdentityMismatch   = errors.New("Lark Task does not match the Abee TODO source")
	errAbeeTaskReadbackUnverified = errors.New("Lark Task status readback is incomplete or invalid")
)

func resolveAbeeTodoTaskStatusReconcileSettings(conf config.LarkAbeeConf) (time.Duration, int, error) {
	intervalSeconds := conf.TodoTaskStatusReconcileIntervalSeconds
	if intervalSeconds == 0 {
		intervalSeconds = 900
	}
	batchSize := conf.TodoTaskStatusReconcileBatchSize
	if batchSize == 0 {
		batchSize = 25
	}
	if intervalSeconds < 60 || intervalSeconds > 3600 || batchSize < 1 || batchSize > 100 {
		return 0, 0, fmt.Errorf("Abee Task status reconciliation settings are outside safe limits")
	}
	return time.Duration(intervalSeconds) * time.Second, batchSize, nil
}

type abeeTaskStatusEventStore interface {
	EnqueueTaskStatusEvent(context.Context, string, string, string, string, int) error
	ClaimTaskStatusEvents(context.Context, string, string, int, time.Duration) ([]repo.AbeeTodoTaskStatusEvent, error)
	LoadByTaskGUID(context.Context, string, string, string) (repo.AbeeTodoItem, bool, error)
	FinishTaskStatusEvent(context.Context, repo.AbeeTodoTaskStatusEvent, string, time.Time, *time.Time, time.Time, string) (bool, error)
	EnqueueTaskStatusReconciliations(context.Context, string, string, int, time.Duration) (int64, error)
}

func newAbeeTodoTaskStatusObserver(store abeeTaskStatusEventStore, environment, appID string) larkabee.TaskUpdateObserver {
	return func(ctx context.Context, event larkabee.TaskUpdateEvent) error {
		if store == nil || event.AppID != appID || (event.ObjectType != 5 && event.ObjectType != 6) {
			return fmt.Errorf("invalid Abee task status event scope")
		}
		return store.EnqueueTaskStatusEvent(ctx, environment, appID, event.EventID, event.TaskID, event.ObjectType)
	}
}

// ValidateAbeeTaskStatusReadback binds remote status to the exact locally
// created task and original message before any local lifecycle update.
func ValidateAbeeTaskStatusReadback(item repo.AbeeTodoItem, task *larktask.Task) (string, time.Time, *time.Time, error) {
	if item.ID == "" || item.TaskGUID == "" || item.SourceURL == "" || (item.Status != "CREATED" && item.Status != "COMPLETED") || task == nil || task.Guid == nil || strings.TrimSpace(*task.Guid) != item.TaskGUID || task.Extra == nil || strings.TrimSpace(*task.Extra) != item.ID || task.Origin == nil || task.Origin.Href == nil || task.Origin.Href.Url == nil || strings.TrimSpace(*task.Origin.Href.Url) != item.SourceURL {
		return "", time.Time{}, nil, errAbeeTaskIdentityMismatch
	}
	if task.Status == nil || task.UpdatedAt == nil {
		return "", time.Time{}, nil, errAbeeTaskReadbackUnverified
	}
	updatedMillis, err := strconv.ParseInt(strings.TrimSpace(*task.UpdatedAt), 10, 64)
	if err != nil || updatedMillis <= 0 {
		return "", time.Time{}, nil, errAbeeTaskReadbackUnverified
	}
	updatedAt := time.UnixMilli(updatedMillis).UTC()
	switch strings.TrimSpace(*task.Status) {
	case string(AbeeTodoRemoteOpen):
		if task.CompletedAt != nil {
			completedRaw := strings.TrimSpace(*task.CompletedAt)
			if completedRaw != "" {
				completedMillis, parseErr := strconv.ParseInt(completedRaw, 10, 64)
				if parseErr != nil || completedMillis != 0 {
					return "", time.Time{}, nil, errAbeeTaskReadbackUnverified
				}
			}
		}
		return string(AbeeTodoRemoteOpen), updatedAt, nil, nil
	case string(AbeeTodoRemoteDone):
		if task.CompletedAt == nil {
			return "", time.Time{}, nil, errAbeeTaskReadbackUnverified
		}
		completedMillis, parseErr := strconv.ParseInt(strings.TrimSpace(*task.CompletedAt), 10, 64)
		if parseErr != nil || completedMillis <= 0 {
			return "", time.Time{}, nil, errAbeeTaskReadbackUnverified
		}
		completedAt := time.UnixMilli(completedMillis).UTC()
		return string(AbeeTodoRemoteDone), updatedAt, &completedAt, nil
	default:
		return "", time.Time{}, nil, errAbeeTaskReadbackUnverified
	}
}

func ProcessAbeeTodoTaskStatusEvent(ctx context.Context, store abeeTaskStatusEventStore, api abeeTodoTaskGetter, event repo.AbeeTodoTaskStatusEvent, now time.Time) error {
	if store == nil || api == nil || now.IsZero() || event.ID == "" || event.ClaimToken == "" {
		return fmt.Errorf("Abee Task status event processing requires valid claim")
	}
	item, found, err := store.LoadByTaskGUID(ctx, event.TaskGUID, event.Environment, event.AppID)
	if err != nil {
		return err
	}
	if !found || (item.Status != "CREATED" && item.Status != "COMPLETED") {
		_, err = store.FinishTaskStatusEvent(ctx, event, "", time.Time{}, nil, now.UTC(), "")
		return err
	}
	task, err := api.GetTodoTask(ctx, event.TaskGUID)
	if err != nil {
		errCode := "REMOTE_READ_FAILED"
		if larkopenapi.IsTodoTaskNotFound(err) {
			errCode = "REMOTE_TASK_NOT_FOUND"
		} else if larkopenapi.IsTodoTaskScopeDenied(err) {
			errCode = "REMOTE_SCOPE_DENIED"
		}
		_, finishErr := store.FinishTaskStatusEvent(ctx, event, "", time.Time{}, nil, now.UTC(), errCode)
		if finishErr != nil {
			return finishErr
		}
		return fmt.Errorf("read Lark Task for status reconciliation: %w", err)
	}
	status, updatedAt, completedAt, err := ValidateAbeeTaskStatusReadback(item, task)
	if err != nil {
		code := "REMOTE_READ_UNVERIFIED"
		if errors.Is(err, errAbeeTaskIdentityMismatch) {
			code = "IDENTITY_MISMATCH"
		}
		_, finishErr := store.FinishTaskStatusEvent(ctx, event, "", time.Time{}, nil, now.UTC(), code)
		if finishErr != nil {
			return finishErr
		}
		return err
	}
	ok, err := store.FinishTaskStatusEvent(ctx, event, status, updatedAt, completedAt, now.UTC(), "")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("Abee Task status event claim expired before commit")
	}
	return nil
}

func StartAbeeTodoTaskStatusSyncWorker(ctx context.Context, s *svc.ServiceContext) {
	if s == nil || !s.Config.LarkAbee.TodoTaskStatusSyncEnabled {
		return
	}
	conf := s.Config.LarkAbee
	env, appID := webhookEnvironment(s), strings.TrimSpace(conf.AppID)
	if s.DefaultDB == nil || appID == "" || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() || (env != "test" && env != "pre" && env != "prod") {
		logx.Severef("[abee-todo-task-status] disabled: invalid scope or dependencies")
		return
	}
	reconcileInterval, reconcileBatch, err := resolveAbeeTodoTaskStatusReconcileSettings(conf)
	if err != nil {
		logx.Severef("[abee-todo-task-status] disabled: invalid reconciliation limits")
		return
	}
	store := repo.NewAbeeTodoRepository(s.DefaultDB)
	lease := larkAbeeDBLeaseStore{db: s.DefaultDB, name: "todo-task-status-" + abeeTodoFormalLeaseName(env, appID)}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(runCtx context.Context) error {
		nextReconcileAt := time.Time{}
		for runCtx.Err() == nil {
			if nextReconcileAt.IsZero() || !time.Now().Before(nextReconcileAt) {
				count, err := store.EnqueueTaskStatusReconciliations(runCtx, env, appID, reconcileBatch, reconcileInterval)
				if err != nil {
					logx.Errorf("[abee-todo-task-status] periodic reconciliation enqueue failed")
				} else if count > 0 {
					logx.Infof("[abee-todo-task-status] periodic reconciliation queued: count=%d", count)
				}
				nextReconcileAt = time.Now().Add(reconcileInterval)
			}
			events, err := store.ClaimTaskStatusEvents(runCtx, env, appID, 20, 2*time.Minute)
			if err != nil {
				logx.Errorf("[abee-todo-task-status] queue scan failed")
			} else {
				for _, event := range events {
					checkCtx, cancel := context.WithTimeout(runCtx, 20*time.Second)
					err := ProcessAbeeTodoTaskStatusEvent(checkCtx, store, s.LarkAbeeOpenAPIClient, event, time.Now().UTC())
					cancel()
					if err != nil && runCtx.Err() == nil {
						logx.Errorf("[abee-todo-task-status] readback unresolved; retry or audit required")
					}
				}
			}
			if !sleepOrDone(runCtx, 5*time.Second) {
				return nil
			}
		}
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}

func configureAbeeTodoTaskStatusObserver(s *svc.ServiceContext, runtimeConfig *larkabee.RuntimeConfig) {
	if s == nil || runtimeConfig == nil || !s.Config.LarkAbee.TodoTaskStatusSyncEnabled {
		return
	}
	if s.DefaultDB == nil || strings.TrimSpace(runtimeConfig.AppID) == "" {
		logx.Severef("[abee-todo-task-status] event queue disabled: database or app identity unavailable")
		return
	}
	env, appID := webhookEnvironment(s), strings.TrimSpace(runtimeConfig.AppID)
	runtimeConfig.TaskUpdateObserver = newAbeeTodoTaskStatusObserver(repo.NewAbeeTodoRepository(s.DefaultDB), env, appID)
}
