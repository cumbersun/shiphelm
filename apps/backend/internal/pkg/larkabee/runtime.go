package larkabee

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

// RuntimeConfig joins the Lark transport and the existing Limen assistant settings.
type RuntimeConfig struct {
	CardActionObserver     CardActionObserver
	DailyQueryQueue        DailyQueryQueue
	RestrictedTodoReply    RestrictedTodoReply
	ImageUploader          ImageUploader
	SilentObserver         func(context.Context, *channeltypes.NormalizedMessage) error
	RecallObserver         func(context.Context, string, string, time.Time) error
	ReactionObserver       ReactionObserver
	TaskUpdateObserver     TaskUpdateObserver
	DailySummaryLookup     func(context.Context, string, time.Time) (string, bool, error)
	GroupScopeLookup       func(context.Context, string) (string, error)
	GroupRequirementLookup func(context.Context, string) ([]GroupRequirement, error)
	Enabled                bool
	AppID                  string
	AppSecret              string
	OpenBaseURL            string
	Limen                  ServerClientConfig
	SpaceName              string
	// SessionIssuer 为 @ 者本人签发委托会话；为 nil 时退回 Limen.AccessToken 固定凭证。
	SessionIssuer SessionIssuer
	// TurnWrites 可选：接上之后，回复末尾附本轮创建/修改对象的链接（REQ-5209 / 2.4）。
	// 为 nil 时不附链接，回复本身不受影响。
	TurnWrites TurnWriteLookup
	// BoardBaseURL 当前环境前端基址，用于飞书回复提示和本轮写入链接。
	BoardBaseURL string
	// SessionTTL 与签发方的 TTL 一致，用于本地缓存复用；<=0 取 15 分钟。
	SessionTTL time.Duration
}

type channelFactory func(LarkChannelConfig) (channeltypes.Channel, error)

// NewRuntime creates the opt-in Backend worker without opening the WebSocket yet.
func NewRuntime(config RuntimeConfig, httpClient *http.Client, users AICPUserKeyFinder) (*Worker, error) {
	if !config.Enabled {
		return nil, nil
	}
	normalized, err := normalizeLarkChannelConfig(LarkChannelConfig{
		AppID:       config.AppID,
		AppSecret:   config.AppSecret,
		OpenBaseURL: config.OpenBaseURL,
	})
	if err != nil {
		return nil, err
	}
	apiClient := newLarkAPIClient(normalized)
	worker, err := newRuntime(config, httpClient, NewUserIdentityResolver(NewSDKLarkUserProfileLookup(apiClient), users), NewLarkChannel)
	if err != nil || worker == nil {
		return worker, err
	}
	worker.WithSelfAppID(config.AppID)
	worker.WithMessageLookup(NewSDKLarkMessageLookup(apiClient))
	worker.WithTopicHistory(larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: normalized.OpenBaseURL, AppID: normalized.AppID, AppSecret: normalized.AppSecret}))
	worker.WithResourceLookup(NewSDKLarkResourceLookup(apiClient))
	if config.SessionIssuer != nil {
		worker.WithSessionIssuer(NewCachedSessionIssuer(config.SessionIssuer, config.SessionTTL))
	}
	if config.TurnWrites != nil {
		worker.WithTurnWrites(config.TurnWrites, config.BoardBaseURL)
	}
	if config.DailySummaryLookup != nil {
		worker.WithDailySummaryLookup(config.DailySummaryLookup)
	}
	if config.GroupScopeLookup != nil {
		worker.WithGroupScopeLookup(config.GroupScopeLookup)
	}
	if config.GroupRequirementLookup != nil {
		worker.WithGroupRequirementLookup(config.GroupRequirementLookup)
	}
	return worker, nil
}

func newRuntime(config RuntimeConfig, httpClient *http.Client, resolver UserIdentityResolver, makeChannel channelFactory) (*Worker, error) {
	if !config.Enabled {
		return nil, nil
	}
	boardURL, err := url.Parse(strings.TrimSpace(config.BoardBaseURL))
	if err != nil || boardURL == nil || boardURL.Scheme != "https" || boardURL.Host == "" || boardURL.User != nil || boardURL.RawQuery != "" || boardURL.Fragment != "" || (boardURL.Path != "" && boardURL.Path != "/") {
		return nil, fmt.Errorf("LarkAbee.BoardBaseURL must be an HTTPS site origin")
	}
	if resolver == nil {
		return nil, errors.New("Lark user identity resolver is required")
	}
	// 接了签发方就锁死「以本人身份」：此后缺委托会话一律失败，不回退固定凭证。
	limenConfig := config.Limen
	if config.SessionIssuer != nil {
		limenConfig.RequireUserSession = true
	}
	asker, err := NewServerClient(limenConfig, httpClient)
	if err != nil {
		return nil, err
	}
	botChannel, err := makeChannel(LarkChannelConfig{
		AppID:              config.AppID,
		AppSecret:          config.AppSecret,
		OpenBaseURL:        config.OpenBaseURL,
		RecallObserver:     config.RecallObserver,
		ReactionObserver:   config.ReactionObserver,
		TaskUpdateObserver: config.TaskUpdateObserver,
		CardActionObserver: config.CardActionObserver,
	})
	if err != nil {
		return nil, err
	}
	service := NewService(asker, ServiceConfig{
		SpaceID:       config.Limen.SpaceID,
		SpaceName:     config.SpaceName,
		BoardBaseURL:  config.BoardBaseURL,
		ImageUploader: config.ImageUploader,
	})
	worker := NewWorker(botChannel, service, resolver).WithRestrictedTodoReply(config.RestrictedTodoReply)
	worker.WithDailyQueryQueue(config.DailyQueryQueue)
	if config.SilentObserver != nil {
		worker.WithSilentObserver(config.SilentObserver)
	}
	return worker, nil
}
