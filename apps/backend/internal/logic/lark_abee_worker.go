package logic

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"

	"github.com/zeromicro/go-zero/core/logx"
)

// StartLarkAbeeWorker starts the opt-in Lark long connection inside the Backend lifecycle.
func StartLarkAbeeWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil {
		return
	}
	runtimeConfig := buildLarkAbeeRuntimeConfig(svcCtx.Config)
	if svcCtx.AuthCenter != nil {
		runtimeConfig.SessionIssuer = LarkSessionIssuer(svcCtx.AuthCenter, runtimeConfig.SessionTTL)
	} else if runtimeConfig.Enabled {
		logx.Severef("[lark-abee] AuthCenter is nil (Redis disabled); falling back to the fixed Limen.LarkDebugToken identity")
	}
	// REQ-5209 / 2.4：回复末尾附本轮改动链接。lookup 为 nil（没有 DB）时自动跳过。
	if lookup := NewLarkAbeeTurnWriteLookup(svcCtx); lookup != nil {
		runtimeConfig.TurnWrites = lookup
	}
	// 启动时先构造一次，只为尽早暴露配置错误；真正跑的 worker 每次拿到租约再新建，
	// 原因见下面 newWorker 的注释。
	probe, err := newLarkAbeeWorker(svcCtx, runtimeConfig)
	if err != nil {
		logx.Severef("[lark-abee] worker disabled because configuration is invalid: %v", err)
		return
	}
	if probe == nil {
		return
	}
	if strings.TrimSpace(svcCtx.Config.Limen.Token) == "" {
		// GA-1887：limen 已校验业务接入令牌，缺了每次 run 都会 403 model_token_denied。
		// 不在这里阻断启动，只把问题说清楚，让 Nacos 补键即可恢复。
		logx.Errorf("[lark-abee] Limen.Token is empty; limen will reject every run with 403 model_token_denied until Nacos Limen.Token is set")
	}
	// 同一个 Lark 应用必须**只有一个实例**在跑：飞书把每条消息投给任意一条连接，而会话状态
	// （threadID、写前确认票）在进程内存里，多实例同时连就会把同一段对话劈成两半
	// （2026-09-22 test 实测：确认票存在 A 进程，用户的「确认」被别的进程接走，写入无声丢失）。
	// test 有 5 个泳道共用同一份 Nacos，生产 api 是 2 副本，两边都会犯。
	if svcCtx.DefaultDB == nil {
		logx.Severef("[lark-abee] 数据库未配置，无法做长连接单实例选主；本实例不启动 worker，避免多实例同时接管对话")
		return
	}
	// 会话状态落库：换实例接管 / 发版重启 / 空闲 TTL / LRU 淘汰都不再抹掉用户的上下文。
	// 选主保证同一时刻只有一个实例在连，这里保证换了实例也接得上。
	runtimeConfig.Limen.Conversations = larkAbeeConversationRepo{db: svcCtx.DefaultDB}
	holder := newLarkAbeeHolderID()
	// **每次拿到租约都新建一个 worker**，不能复用同一个。
	// 飞书 SDK 的 larkws.Client 只能启动一次：让出过长连接之后再 Run，它直接返回
	// `websocket client cannot be restarted`，这个实例就永远起不来了。
	// 2026-09-22 实测撞到：演练「把租约抢走再还回来」时，Pod 接管后空转——
	// 每 15 秒抢一次租约、Run 立刻失败、再让出，Abee 全程没有连接。
	// 首次抢到不会暴露这个问题，只有故障接管时才会，而那正是选主存在的意义。
	runner := func(runCtx context.Context) error {
		worker, err := newLarkAbeeWorker(svcCtx, runtimeConfig)
		if err != nil {
			return err
		}
		if worker == nil {
			return nil
		}
		return worker.Run(runCtx)
	}
	go func() {
		logx.Infof("[lark-abee] starting Backend-owned long-connection worker (holder=%s)", holder)
		runLarkAbeeWithLease(ctx, larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: larkAbeeLeaseNameForApp(runtimeConfig.AppID)}, holder, runner,
			func(format string, args ...any) { logx.Infof(format, args...) })
	}()
}

// newLarkAbeeWorker 造一个全新的 worker（连同全新的 larkws.Client）。
// 抽出来是因为选主每次接管都必须要一个没被启动过的连接，见调用点的注释。
func newLarkAbeeWorker(svcCtx *svc.ServiceContext, runtimeConfig larkabee.RuntimeConfig) (*larkabee.Worker, error) {
	configureCompetitorCardObserver(svcCtx, &runtimeConfig)
	runtimeConfig.DailyQueryQueue = newAbeeDailyDirectoryQueue(svcCtx)
	runtimeConfig.Limen.PublishedCardReplay = newAbeeDailySelectedCardReplay(svcCtx)
	runtimeConfig.Limen.DoneReactionConfigured = newAbeeTodoDoneConfiguredContext(svcCtx, runtimeConfig.AppID)
	runtimeConfig.ImageUploader = NewLarkAbeeImageUploader(svcCtx)
	configureAbeeTodoTaskStatusObserver(svcCtx, &runtimeConfig)
	if reply, err := newAbeeTodoRestrictedReply(svcCtx); err != nil {
		logx.Severef("[abee-todo-query] restricted entry disabled: %v", err)
	} else {
		runtimeConfig.RestrictedTodoReply = reply
	}
	if svcCtx != nil && svcCtx.DefaultDB != nil {
		store := repo.NewAbeeDailySendIntentRepository(svcCtx.DefaultDB)
		runtimeConfig.GroupScopeLookup = func(ctx context.Context, chatID string) (string, error) {
			return repo.AbeeGroupScopeForChat(ctx, svcCtx.DefaultDB, chatID)
		}
		runtimeConfig.GroupRequirementLookup = func(ctx context.Context, chatID string) ([]larkabee.GroupRequirement, error) {
			rows, err := repo.AbeeAutoRequirementsForChat(ctx, svcCtx.DefaultDB, chatID)
			if err != nil {
				return nil, err
			}
			result := make([]larkabee.GroupRequirement, 0, len(rows))
			for _, row := range rows {
				result = append(result, larkabee.GroupRequirement{ID: row.ID, No: row.No, Title: row.Title})
			}
			return result, nil
		}
		environment, appID := webhookEnvironment(svcCtx), strings.TrimSpace(runtimeConfig.AppID)
		runtimeConfig.DailySummaryLookup = func(ctx context.Context, chatID string, localDate time.Time) (string, bool, error) {
			return store.PublishedCard(ctx, environment, appID, chatID, localDate)
		}
	}
	if svcCtx != nil && (svcCtx.Config.LarkAbee.DailySummaryCollectEnabled || svcCtx.Config.LarkAbee.DailySummaryDebugAllChatsEnabled) && svcCtx.DefaultDB != nil {
		allowedChatID, scopeErr := abeeDailyFormalTestChatID(webhookEnvironment(svcCtx), svcCtx.Config.LarkAbee)
		if scopeErr != nil {
			logx.Severef("[abee-daily-summary] silent collection disabled: %v", scopeErr)
		} else {
			index := repo.NewAbeeDailyMessageIndex(svcCtx.DefaultDB)
			if svcCtx.Config.LarkAbee.DailySummaryDebugAllChatsEnabled {
				stores, err := newAbeeDailyAllRequirementDebugStores(svcCtx.DefaultDB, webhookEnvironment(svcCtx), svcCtx.Config.LarkAbee)
				if err != nil {
					logx.Errorf("[abee-daily-summary] bounded source index disabled: %v", err)
					index = nil
				} else {
					index = stores.Messages
				}
				allowedChatID = ""
			}
			environment, appID := webhookEnvironment(svcCtx), strings.TrimSpace(runtimeConfig.AppID)
			runtimeConfig.SilentObserver = func(ctx context.Context, message *channeltypes.NormalizedMessage) error {
				if index == nil || message == nil || message.ChatType != "group" || message.CreateTimeMs <= 0 || (allowedChatID != "" && message.ChatID != allowedChatID) {
					return nil
				}
				return index.Observe(ctx, environment, appID, message.ChatID, message.MessageID, message.UserID, time.UnixMilli(message.CreateTimeMs))
			}
			runtimeConfig.RecallObserver = func(ctx context.Context, chatID, messageID string, recalled time.Time) error {
				if index == nil || allowedChatID != "" && chatID != allowedChatID {
					return nil
				}
				return index.ObserveRecall(ctx, environment, appID, chatID, messageID, recalled)
			}
		}
	}
	configureAbeeTodoMessageObserver(svcCtx, &runtimeConfig)
	if svcCtx != nil && abeeTodoRecallObserverEnabled(svcCtx.Config.LarkAbee) {
		conf := svcCtx.Config.LarkAbee
		environment, appID := webhookEnvironment(svcCtx), strings.TrimSpace(runtimeConfig.AppID)
		if svcCtx.DefaultDB == nil || appID == "" || (conf.TodoEnabled && conf.TodoDebugEnabled) || (conf.TodoDebugEnabled && environment != "test") ||
			(conf.TodoDebugEnabled && len(conf.TodoDebugChatIDs) == 0) {
			logx.Severef("[abee-todo] source recall disabled: invalid database, app or isolated mode")
		} else {
			var allow []string
			if conf.TodoDebugEnabled {
				allow = conf.TodoDebugChatIDs
			}
			runtimeConfig.RecallObserver = newAbeeTodoRecallObserver(runtimeConfig.RecallObserver,
				repo.NewAbeeTodoRepository(svcCtx.DefaultDB), environment, appID, allow)
		}
	}
	// Compose after the daily/TODO observers so either feature may run alone,
	// and a previous observer failure cannot silently lose source invalidation.
	if reactions, store, _, err := newAbeeReactionReconciler(svcCtx); err != nil {
		logx.Severef("[abee-reaction] observer disabled: invalid scope or dependencies")
	} else if reactions != nil {
		runtimeConfig.ReactionObserver = func(ctx context.Context, event larkabee.ReactionEvent) error {
			readCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			return reactions.observe(readCtx, event)
		}
		runtimeConfig.RecallObserver = newAbeeReactionRecallObserver(runtimeConfig.RecallObserver, reactions, store)
	}
	return larkabee.NewRuntime(
		runtimeConfig,
		nil, // Use the Lark-only Limen client without a total stream timeout.
		svcCtx.UsersModel,
	)
}

// LarkAbeeRuntimeConfig 供 cmd/lark-abee-local 这类只跑 Lark worker 的进程复用同一套配置映射，
// 避免本地联调与 Backend 主进程各抄一份、日后漂移。
func LarkAbeeRuntimeConfig(c config.Config) larkabee.RuntimeConfig {
	return buildLarkAbeeRuntimeConfig(c)
}

// LarkSessionIssuer 用 AuthCenter 为 Lark 反查到的用户签发短期委托会话（source=lark）。
// 只在这条服务端代码路径上调用，没有对应的 HTTP 入口。
func LarkSessionIssuer(center auth.Center, ttl time.Duration) larkabee.SessionIssuer {
	if center == nil {
		return nil
	}
	return larkabee.SessionIssuerFunc(func(ctx context.Context, identity larkabee.UserIdentity) (string, error) {
		userKey := strings.TrimSpace(identity.UserKey)
		if userKey == "" {
			return "", errors.New("identity has no user_key")
		}
		token, err := center.LoginDelegated(ctx, userKey, "lark", ttl)
		if err != nil {
			return "", err
		}
		logx.Infof("[lark-abee] delegated session issued: user_key=%s ttl=%s", userKey, ttl)
		return token, nil
	})
}

// LarkAbeeEnabledEnv 允许**单个实例**关掉 Lark 长连接，而不改 Nacos。
//
// 为什么需要它：test 的 lane1-4 没有独立的 Nacos dataId，读的是和 test 同一份
// `gateai-aicp`（`LarkAbee.Enabled: true`），于是每个泳道的 Pod 都会自己连一条飞书长连接、
// 抢同一批消息。而会话状态在进程内存里，抢走一轮就等于把这段对话劈成两半
// （2026-09-22 实测的真根因，见 add_lark_abee_worker_lease.sql）。
//
// 选主（租约）只能约束**跑了这段代码的实例**；泳道跑的是别的分支的旧镜像，不认租约。
// 所以还要留一个不依赖代码版本的关法：在 Nimbus 的分组配置里给泳道加
// `LARK_ABEE_ENABLED=false` 即可，立刻生效、以后新拉的泳道照做一遍就行。
const LarkAbeeEnabledEnv = "LARK_ABEE_ENABLED"

// larkAbeeEnabled 以环境变量覆盖 Nacos 的开关。
// 不设 → 用 Nacos 的值；设了 false/0/no → 强制关；设了 true/1/yes → 强制开。
// **覆盖一定要打日志**：静默覆盖配置害过一整天——验证脚本硬覆盖环境变量，
// 所有 test 验证其实打在了 prod 上，还据此下了错误结论。
func larkAbeeEnabled(fromConfig bool) bool {
	raw := strings.TrimSpace(os.Getenv(LarkAbeeEnabledEnv))
	if raw == "" {
		return fromConfig
	}
	switch strings.ToLower(raw) {
	case "false", "0", "no", "off":
		if fromConfig {
			logx.Infof("[lark-abee] %s=%s 覆盖了 Nacos 的 LarkAbee.Enabled=true，本实例不启动长连接", LarkAbeeEnabledEnv, raw)
		}
		return false
	case "true", "1", "yes", "on":
		if !fromConfig {
			logx.Infof("[lark-abee] %s=%s 覆盖了 Nacos 的 LarkAbee.Enabled=false，本实例启动长连接", LarkAbeeEnabledEnv, raw)
		}
		return true
	default:
		// 拼错了不要静默按"关"处理——那会让人以为配置生效了，其实是打错字。
		logx.Errorf("[lark-abee] %s=%q 无法识别（可用 true/false），本次忽略它，沿用 Nacos 的 LarkAbee.Enabled=%v", LarkAbeeEnabledEnv, raw, fromConfig)
		return fromConfig
	}
}

func buildLarkAbeeRuntimeConfig(c config.Config) larkabee.RuntimeConfig {
	sessionTTL := time.Duration(c.LarkAbee.SessionTTLSeconds) * time.Second
	if sessionTTL <= 0 {
		sessionTTL = auth.DefaultDelegatedSessionTTL
	}
	return larkabee.RuntimeConfig{
		SessionTTL:   sessionTTL,
		Enabled:      larkAbeeEnabled(c.LarkAbee.Enabled),
		AppID:        c.LarkAbee.AppID,
		AppSecret:    c.LarkAbee.AppSecret,
		OpenBaseURL:  c.LarkAbee.OpenBaseURL,
		BoardBaseURL: c.LarkAbee.BoardBaseURL,
		Limen: larkabee.ServerClientConfig{
			SandboxBaseURL: c.Limen.SandboxBaseURL,
			BaseURL:        c.Limen.BaseURL,
			AssistantID:    c.Limen.AssistantID,
			ModelName:      c.Limen.ModelName,
			ExpertKey:      c.Limen.ExpertKey,
			AccessToken:    c.Limen.LarkDebugToken,
			LimenToken:     c.Limen.Token,
			SpaceID:        c.LarkAbee.SpaceID,
		},
		SpaceName: c.LarkAbee.SpaceName,
	}
}
