package logic

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

type abeeTodoSourceRecheckStore interface {
	CancelRecheckedSource(context.Context, repo.AbeeTodoSourceRecheck, time.Duration) (bool, error)
	ClaimSourceRechecks(context.Context, repo.AbeeTodoSourceRecheckScope) ([]repo.AbeeTodoSourceRecheck, error)
	FinishSourceRecheck(context.Context, repo.AbeeTodoSourceRecheck, string) (bool, error)
}
type AbeeTodoSourceRecheckResult struct {
	Claimed, Recalled, Failed int
	BudgetFull                bool
}

type abeeTodoSourceEditHandler func(context.Context, repo.AbeeTodoSourceRecheck, larkopenapi.ChatMessage) error

func resolveAbeeTodoSourceRecheckScope(environment, appID string, conf config.LarkAbeeConf) (repo.AbeeTodoSourceRecheckScope, error) {
	seconds, batch := conf.TodoSourceRecheckIntervalSeconds, conf.TodoSourceRecheckBatchSize
	if seconds == 0 {
		seconds = 60
	}
	if batch == 0 {
		batch = 20
	}
	if seconds < 10 || seconds > 3600 || batch < 1 || batch > 50 {
		return repo.AbeeTodoSourceRecheckScope{}, fmt.Errorf("Abee TODO source recheck settings outside supported bounds")
	}
	interval, err := abeeTodoMembershipRefreshInterval(conf.TodoMembershipRefreshMinutes)
	if err != nil {
		return repo.AbeeTodoSourceRecheckScope{}, err
	}
	scope := repo.AbeeTodoSourceRecheckScope{MembershipMaxAge: 2 * interval, Environment: environment, AppID: strings.TrimSpace(appID), Interval: time.Duration(seconds) * time.Second, Limit: batch}
	if environment == "test" {
		scope.ChatIDs = append([]string(nil), conf.TodoDebugChatIDs...)
	}
	if !conf.TodoTaskCleanupEnabled || !scope.Valid() || (conf.TodoDebugEnabled && (environment != "test" || conf.TodoEnabled)) {
		return scope, fmt.Errorf("Abee TODO source recheck requires cleanup, isolated scope and bounded settings")
	}
	return scope, nil
}

// RunAbeeTodoSourceRecheckTick accepts only explicit deleted=true from exactly
// the requested message in its original chat. Absence/error never means recall.
func RunAbeeTodoSourceRecheckTick(ctx context.Context, store abeeTodoSourceRecheckStore, reader abeeTodoSourceReader, scope repo.AbeeTodoSourceRecheckScope, onEdit ...abeeTodoSourceEditHandler) (AbeeTodoSourceRecheckResult, error) {
	return runAbeeTodoSourceRecheckTick(ctx, store, reader, scope, abeeTodoDefaultGroupConcurrency, 8*time.Minute, onEdit...)
}

func runAbeeTodoSourceRecheckTick(ctx context.Context, store abeeTodoSourceRecheckStore, reader abeeTodoSourceReader, scope repo.AbeeTodoSourceRecheckScope, concurrency int, timeout time.Duration, onEdit ...abeeTodoSourceEditHandler) (AbeeTodoSourceRecheckResult, error) {
	var result AbeeTodoSourceRecheckResult
	if store == nil || reader == nil || !scope.Valid() || len(onEdit) > 1 || concurrency < 1 || concurrency > 64 || timeout <= 0 || timeout > 30*time.Minute {
		return result, fmt.Errorf("Abee TODO source recheck dependencies or scope unavailable")
	}
	sources, err := store.ClaimSourceRechecks(ctx, scope)
	if err != nil {
		return result, err
	}
	result.Claimed = len(sources)
	result.BudgetFull = len(sources) == scope.Limit
	allowed := map[string]bool{}
	for _, id := range scope.ChatIDs {
		allowed[id] = true
	}
	// Validate the complete claim set before starting any side effect.
	ids := make([]string, len(sources))
	for i, source := range sources {
		if source.Environment != scope.Environment || source.AppID != scope.AppID || source.Revision < 1 || source.MembershipGeneration < 1 || !strings.HasPrefix(source.ChatID, "oc_") || source.SourceMessageID == "" || (len(allowed) > 0 && !allowed[source.ChatID]) {
			return result, fmt.Errorf("Abee TODO source claim escaped scope")
		}
		ids[i] = strconv.Itoa(i)
	}
	failed := make([]bool, len(sources))
	recalled := make([]bool, len(sources))
	_, batchErr := runAbeeTodoGroupBatch(ctx, ids, concurrency, func(itemCtx context.Context, id string) (processed bool, runErr error) {
		i, _ := strconv.Atoi(id)
		source := sources[i]
		code := ""
		// A persistence adapter failure must not crash the sibling workers.
		defer func() {
			if recover() != nil {
				failed[i] = true
				runErr = fmt.Errorf("source recheck receipt panicked")
			}
		}()
		defer func() {

			if recover() != nil {
				code = "SOURCE_CHECK_PANIC"
				runErr = fmt.Errorf("source recheck panicked")
			}
			if itemCtx.Err() != nil {
				if errors.Is(itemCtx.Err(), context.DeadlineExceeded) {
					code = "SOURCE_CHECK_TIMEOUT"
				} else {
					code = "SOURCE_CHECK_INTERRUPTED"
				}
			}
			// Cancellation must not discard the original attempt's receipt.
			persistCtx, stop := context.WithTimeout(context.WithoutCancel(itemCtx), 3*time.Second)
			defer stop()
			ok, e := store.FinishSourceRecheck(persistCtx, source, code)
			if e != nil || !ok {
				failed[i] = true
				runErr = errors.Join(runErr, fmt.Errorf("persist source recheck receipt failed"))
				return
			}
			failed[i] = code != ""
		}()
		messages, readErr := reader.GetMessageContents(itemCtx, source.SourceMessageID)
		if readErr != nil {
			code = "SOURCE_READ_FAILED"
		} else if len(messages) != 1 || messages[0].MessageID != source.SourceMessageID || messages[0].ChatID != source.ChatID {
			code = "SOURCE_RESPONSE_INVALID"
		} else if messages[0].Deleted {
			if accepted, cancelErr := store.CancelRecheckedSource(itemCtx, source, scope.MembershipMaxAge); cancelErr != nil {
				code = "SOURCE_CANCEL_FAILED"
			} else if !accepted {
				code = "SOURCE_SCOPE_UNVERIFIED"
			} else {
				recalled[i] = true
			}
		} else if len(onEdit) == 1 && onEdit[0] != nil {
			if err := onEdit[0](itemCtx, source, messages[0]); err != nil {
				code = "SOURCE_EDIT_FAILED"
			}
		}
		return code == "", nil
	}, timeout)
	for i := range sources {
		if failed[i] {
			result.Failed++
		}
		if recalled[i] {
			result.Recalled++
		}
	}
	return result, batchErr
}

// This independent lease and loop keep source reads out of the 13:00 creation
// and durable deletion workers. Disabling new recognition/creation preserves it.
func StartAbeeTodoSourceRecheckWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Config.LarkAbee.TodoTaskCleanupEnabled {
		return
	}
	conf := svcCtx.Config.LarkAbee
	scope, err := resolveAbeeTodoSourceRecheckScope(webhookEnvironment(svcCtx), conf.AppID, conf)
	client := svcCtx.LarkAbeeOpenAPIClient
	if err != nil || svcCtx.DefaultDB == nil || client == nil || !client.Ready() {
		logx.Severef("[abee-todo-source] worker disabled: invalid scope, settings or dependencies")
		return
	}
	concurrency, settingsErr := abeeTodoGroupConcurrency(conf)
	timeout, timeoutErr := abeeTodoGroupTimeout(conf)
	if settingsErr != nil || timeoutErr != nil {
		logx.Severef("[abee-todo-source] worker disabled: invalid review concurrency or timeout")
		return
	}
	store := repo.NewAbeeTodoRepository(svcCtx.DefaultDB)
	var editHandler abeeTodoSourceEditHandler
	if conf.TodoSourceEditEnabled {
		editor, editErr := newAbeeTodoSourceEditor(svcCtx, scope)
		if editErr != nil {
			logx.Severef("[abee-todo-source] source edits disabled: invalid activation, scope or dependencies")
			editHandler = func(context.Context, repo.AbeeTodoSourceRecheck, larkopenapi.ChatMessage) error {
				return fmt.Errorf("source edit configuration unavailable")
			}
		} else if editor != nil {
			editHandler = editor.recheck
		}
	}
	lease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: "source-" + abeeTodoFormalLeaseName(scope.Environment, scope.AppID)}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(runCtx context.Context) error {
		for runCtx.Err() == nil {
			result, tickErr := runAbeeTodoSourceRecheckTick(runCtx, store, client, scope, concurrency, timeout, editHandler)
			if tickErr != nil && runCtx.Err() == nil {
				logx.Errorf("[abee-todo-source] tick failed; claimed=%d recalled=%d failed=%d", result.Claimed, result.Recalled, result.Failed)
			}
			if result.Claimed > 0 {
				logx.Infof("[abee-todo-source] tick claimed=%d recalled=%d failed=%d budget_full=%t", result.Claimed, result.Recalled, result.Failed, result.BudgetFull)
			}
			if !sleepOrDone(runCtx, 10*time.Second) {
				return nil
			}
		}
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}
