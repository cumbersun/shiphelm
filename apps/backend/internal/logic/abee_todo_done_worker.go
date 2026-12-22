package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

type abeeTodoDoneSettings struct {
	scope            repo.AbeeTodoDoneScope
	activation, end  time.Time
	membershipMaxAge time.Duration
	maxItems         int
}

func (s abeeTodoDoneSettings) writesAllowed(now time.Time) bool {
	return !now.Before(s.activation) && (s.end.IsZero() || now.Before(s.end))
}

func resolveAbeeTodoDoneSettings(env, appID string, c config.LarkAbeeConf, now time.Time) (abeeTodoDoneSettings, error) {
	var out abeeTodoDoneSettings
	allChats := env == "prod" || env == "test"
	if !c.TodoDoneEnabled || !c.MessageReactionsEnabled || strings.TrimSpace(appID) == "" || appID != strings.TrimSpace(appID) || c.TodoContractDigest == "" || now.IsZero() || (!allChats && (len(c.TodoDoneChatIDs) == 0 || len(c.TodoDoneChatIDs) > 16)) {
		return out, fmt.Errorf("Done consumer requires explicit activation and reaction scope")
	}
	if env != "test" && env != "pre" && env != "prod" {
		return out, fmt.Errorf("unknown Done environment")
	}
	chatIDs := append([]string(nil), c.TodoDoneChatIDs...)
	if allChats {
		chatIDs = nil // Scope follows verified bot membership, not legacy configured lists.
	}
	reactionChats := map[string]bool{}
	for _, id := range c.MessageReactionsChatIDs {
		reactionChats[id] = true
	}
	seen := map[string]bool{}
	for _, id := range chatIDs {
		if !strings.HasPrefix(id, "oc_") || len(id) <= 3 || id != strings.TrimSpace(id) || seen[id] || (!reactionChats[id] && !(env == "prod" && len(c.MessageReactionsChatIDs) == 0)) {
			return out, fmt.Errorf("Done group outside bounded reaction scope")
		}
		seen[id] = true
	}
	activation, err := time.Parse(time.RFC3339, c.TodoDoneActivationTime)
	if err != nil {
		return out, fmt.Errorf("Done activation time invalid")
	}
	var formalStart, formalEnd time.Time
	if env == "test" && c.TodoEnabled && !c.TodoDebugEnabled {
		start, end, err := abeeTodoBatchTestBounds(env, c)
		schedule, scheduleErr := ResolveAbeeTodoBatchSchedule(c)
		if err != nil || scheduleErr != nil || c.TodoDoneDebugRunID != "" || c.TodoDoneWindowEnd != "" {
			return out, fmt.Errorf("formal test Done requires bounded batch scope without debug campaign")
		}
		activation = start
		out.end = schedule.SendAfter(end).Add(time.Hour)
		formalStart, formalEnd = start, out.end
	} else if env == "test" {
		maxDuration := 4 * time.Hour
		if c.TodoDebugRollingEnabled {
			maxDuration = abeeTodoRollingMaxDuration
		}
		end, err := time.Parse(time.RFC3339, c.TodoDoneWindowEnd)
		if err != nil || !end.After(activation) || end.Sub(activation) > maxDuration || strings.TrimSpace(c.TodoDoneDebugRunID) == "" {
			return out, fmt.Errorf("test Done requires exact debug run and bounded campaign window")
		}
		out.end = end
	} else if c.TodoDoneDebugRunID != "" || c.TodoDoneWindowEnd != "" {
		return out, fmt.Errorf("formal Done cannot consume debug run")
	}
	refresh, err := abeeTodoMembershipRefreshInterval(c.TodoMembershipRefreshMinutes)
	if err != nil {
		return out, err
	}
	out.maxItems = c.MessageReactionsMaxItems
	if out.maxItems == 0 {
		out.maxItems = 100
	}
	if out.maxItems < 1 || out.maxItems > 1000 {
		return out, fmt.Errorf("Done reaction budget invalid")
	}
	out.scope = repo.AbeeTodoDoneScope{FormalTestStart: formalStart, FormalTestEnd: formalEnd, AllChats: allChats, Environment: env, AppID: appID, DebugRunID: c.TodoDoneDebugRunID, ChatIDs: chatIDs}
	out.activation = activation
	out.membershipMaxAge = 2 * refresh
	return out, nil
}

// StartAbeeTodoDoneWorker is independent of new-task dispatch. Its default-off
// gate may be enabled only after both Done migrations and source preflight exist.
func StartAbeeTodoDoneWorker(ctx context.Context, s *svc.ServiceContext) {
	if s == nil || !s.Config.LarkAbee.TodoDoneEnabled {
		return
	}
	conf := s.Config.LarkAbee
	env := webhookEnvironment(s)
	settings, err := resolveAbeeTodoDoneSettings(env, conf.AppID, conf, time.Now())
	if err != nil || s.DefaultDB == nil || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() {
		logx.Severef("[abee-todo-done] disabled: invalid scope or dependencies")
		return
	}
	resources, err := larkabee.NewLarkResourceLookup(larkabee.LarkChannelConfig{AppID: conf.AppID, AppSecret: conf.AppSecret, OpenBaseURL: conf.OpenBaseURL})
	if err != nil {
		logx.Severef("[abee-todo-done] disabled: resource reader unavailable")
		return
	}
	store := repo.NewAbeeTodoRepository(s.DefaultDB)
	runs := repo.NewAbeeTodoRunRepository(s.DefaultDB, s.Config.LarkAbee.TodoInferenceMaxAttempts)
	members := repo.NewAbeeGroupMembershipRepository(s.DefaultDB)
	binding := repo.NewAbeeTodoGroupBindingReader(s.DefaultDB)
	threads := repo.NewAbeeTodoThreadRepository(s.DefaultDB)
	api := s.LarkAbeeOpenAPIClient
	preflight := func(checkCtx context.Context, item repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
		return requireAbeeTodoReviewedEvidenceWithContracts(checkCtx, item, runs, members, binding, api, threads, resources, conf.TodoContractDigest, time.Now, settings.membershipMaxAge, true, conf.TodoCompatibleReviewedContractDigests, conf.TodoCompatibleSingleOwnerContractDigests...)
	}
	lease := larkAbeeDBLeaseStore{db: s.DefaultDB, name: "done-" + abeeTodoFormalLeaseName(env, conf.AppID)}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(runCtx context.Context) error {
		var afterChat, afterMessage, afterIntent string
		for runCtx.Err() == nil {
			intents, err := store.ListDoneReconciliation(runCtx, settings.scope, afterIntent, 4)
			if err != nil {
				logx.Errorf("[abee-todo-done] reconciliation scan unavailable")
			} else {
				if len(intents) == 0 {
					afterIntent = ""
				}
				for _, intent := range intents {
					afterIntent = intent.IntentID
					checkCtx, cancel := context.WithTimeout(runCtx, 20*time.Second)
					err := ReconcileAbeeTodoDoneCompletion(checkCtx, store, api, intent.IntentID, intent.AbeeTodoItem, time.Now())
					cancel()
					if err != nil {
						logx.Errorf("[abee-todo-done] unresolved completion intent")
					}
				}
			}
			if settings.writesAllowed(time.Now()) {
				sources, err := store.ListDoneSources(runCtx, settings.scope, afterChat, afterMessage, 4)
				if err != nil {
					logx.Errorf("[abee-todo-done] source scan unavailable")
				} else {
					if len(sources) == 0 {
						afterChat = ""
						afterMessage = ""
					}
					for _, source := range sources {
						afterChat, afterMessage = source.ChatID, source.MessageID
						if !settings.end.IsZero() && !time.Now().Before(settings.end) {
							break
						}
						items, err := store.ListDoneSourceItems(runCtx, settings.scope, source.ChatID, source.MessageID)
						if err != nil {
							logx.Errorf("[abee-todo-done] source items unavailable")
							continue
						}
						var reactions []larkopenapi.MessageReaction
						if json.Unmarshal(source.Snapshot, &reactions) != nil {
							continue
						}
						for _, item := range items {
							if !settings.end.IsZero() && !time.Now().Before(settings.end) {
								break
							}
							proof := repo.AbeeTodoDoneProof{Item: item, ReactionGeneration: source.Generation, SnapshotVersion: source.SnapshotVersion, NotAfter: settings.end}
							checkCtx, cancel := context.WithTimeout(runCtx, 45*time.Second)
							err := RunAbeeTodoDoneItem(checkCtx, store, api, proof, items, reactions, settings.activation, settings.maxItems, preflight, time.Now)
							cancel()
							if err != nil && runCtx.Err() == nil {
								logx.Errorf("[abee-todo-done] declaration not applied; requires current source, owner and reaction proof")
							}
						}
					}
				}
			}
			if !sleepOrDone(runCtx, 10*time.Second) {
				return nil
			}
		}
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}
