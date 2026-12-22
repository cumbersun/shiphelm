package larknotify

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	// sendCommentAsyncTimeout 评论通知异步超时。
	sendCommentAsyncTimeout = 15 * time.Second
)

// SendCommentMentionAsync 异步发送评论 @提及 飞书通知（interactive 卡片 + DM 私信）。
// 与生命周期通知统一使用 Dispatcher 投递，Webhook 和 DM 双通道并发。
//
// dmTargets 为预计算的飞书 open_id 列表（推荐在 goroutine 外同步解析，避免异步查库失败）。
// 非空时直接使用；为空时回退到 goroutine 内调用 ResolveCommentMentionDMTargets（兼容旧调用方）。
func SendCommentMentionAsync(
	reqCtx context.Context,
	cfg *config.Config,
	push CommentMentionPush,
	usersModel model.UsersModel,
	dmClient OpenAPIMessenger,
	dmTargets []string,
) {
	if cfg == nil {
		return
	}
	cli := NewFromConfig(cfg)

	hasWebhook := cli.IsWebhookEnabled() && cli.WebhookForScene(SceneCommentMention) != ""
	hasDM := dmClient != nil && dmClient.Ready()
	if !hasWebhook && !hasDM {
		logx.Infof("[larknotify] comment mention: no channel available (webhook=%v, dm=%v), skip", hasWebhook, hasDM)
		return
	}

	snap := *cfg

	go func(p CommentMentionPush, preComputed []string) {
		defer func() {
			if r := recover(); r != nil {
				logx.Errorf("[larknotify] comment mention push panic: %v", r)
			}
		}()

		workCtx, cancel := context.WithTimeout(context.Background(), sendCommentAsyncTimeout)
		defer cancel()

		// ① DM targets
		targets := preComputed
		if len(targets) == 0 {
			targets = ResolveCommentMentionDMTargets(workCtx, p, usersModel)
		}

		// ② 构建 interactive 卡片消息
		card := buildCommentMentionCard(&snap, p)
		cardJSON, err := json.Marshal(card)
		if err != nil {
			logx.Errorf("[larknotify] comment mention marshal card: %v", err)
			return
		}
		prepared := &PreparedMessage{
			MsgType: "interactive",
			Content: string(cardJSON),
		}

		// ③ 通过 Dispatcher 并发投递 Webhook + DM
		c := NewFromConfig(&snap)
		dispatcher := &Dispatcher{cli: c, openAPICli: dmClient}
		dispatcher.Dispatch(workCtx, prepared, SceneCommentMention, targets)
	}(push, dmTargets)
}

// ResolveCommentMentionDMTargets 将 MentionedUserIDs 解析为飞书 open_id 列表。
// 推荐在 goroutine 外同步调用，避免异步查库失败导致通知静默丢失。
func ResolveCommentMentionDMTargets(ctx context.Context, p CommentMentionPush, usersModel model.UsersModel) []string {
	if usersModel == nil || len(p.MentionedUserIDs) == 0 {
		logx.Infof("[larknotify] ResolveDMTargets: skip (usersModel=%v, mentionedCount=%d)", usersModel != nil, len(p.MentionedUserIDs))
		return nil
	}

	// 收集被 @ 用户；空值会被忽略。
	var filteredIDs []string
	for _, id := range p.MentionedUserIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			filteredIDs = append(filteredIDs, id)
		}
	}
	if len(filteredIDs) == 0 {
		logx.Infof("[larknotify] ResolveDMTargets: no valid mentioned user IDs")
		return nil
	}

	isLarkOpenID := func(id string) bool {
		return strings.HasPrefix(id, "ou_") || strings.HasPrefix(id, "on_")
	}

	seen := make(map[string]bool)
	var targets []string
	addTarget := func(openID string) {
		openID = strings.TrimSpace(openID)
		if openID != "" && !seen[openID] {
			seen[openID] = true
			targets = append(targets, openID)
		}
	}

	var dbIDs []string
	for _, id := range filteredIDs {
		if isLarkOpenID(id) {
			addTarget(id)
		} else {
			dbIDs = append(dbIDs, id)
		}
	}

	if len(dbIDs) > 0 {
		rows, err := usersModel.FindByIDs(ctx, dbIDs)
		if err != nil {
			logx.Errorf("[larknotify] ResolveDMTargets FindByIDs failed: ids=%v, err=%v", dbIDs, err)
		} else {
			logx.Infof("[larknotify] ResolveDMTargets FindByIDs: requested=%d, found=%d", len(dbIDs), len(rows))
			for _, row := range rows {
				if row == nil {
					continue
				}
				// 与生命周期通知保持一致：Extra → UserKey → DB ID 三级兜底
				larkID := ExtractUserLarkOpenID(row)
				if larkID == "" {
					logx.Infof("[larknotify] ResolveDMTargets user=%q (userKey=%q) has no lark ID, skip DM", row.Id, row.UserKey)
					continue
				}
				logx.Infof("[larknotify] ResolveDMTargets user=%q → openID=%q", row.Id, larkID)
				addTarget(larkID)
			}
		}
	}

	if len(targets) == 0 {
		logx.Infof("[larknotify] ResolveDMTargets: no targets resolved (filteredIDs=%v, dbIDs=%v)", filteredIDs, dbIDs)
		return nil
	}
	logx.Infof("[larknotify] ResolveDMTargets: resolved %d targets: %v", len(targets), targets)
	return targets
}
