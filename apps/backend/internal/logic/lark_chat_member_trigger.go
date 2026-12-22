package logic

import (
	"context"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// 成员变更后的即时同步。
//
// 正确性由对账 worker 兜底（它不依赖任何埋点），这里只是把成员管理页这条
// 最常用路径的延迟从一个轮询间隔压到秒级。所以：异步、不阻塞调用方、失败只记日志。

const larkChatMemberTriggerTimeout = 30 * time.Second

// TriggerLarkChatMemberSync 对象成员变了，异步把新成员补进已绑定的群。
// 未绑定、未开启或未配置 Lark 时直接返回。
func TriggerLarkChatMemberSync(svcCtx *svc.ServiceContext, objectType, objectID string) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return
	}
	cfg := svcCtx.Conf().LarkChat
	if !cfg.Enabled || !cfg.MemberSyncEnabled {
		return
	}
	if svcCtx.LarkOpenAPIClient == nil || !svcCtx.LarkOpenAPIClient.Ready() {
		return
	}
	objectType = strings.ToLower(strings.TrimSpace(objectType))
	objectID = strings.TrimSpace(objectID)
	if objectID == "" || (objectType != larkChatObjectRequirement && objectType != larkChatObjectProject) {
		return
	}

	go func() {
		// 请求上下文很快就结束了，这里用独立的超时上下文
		ctx, cancel := context.WithTimeout(context.Background(), larkChatMemberTriggerTimeout)
		defer cancel()

		var row struct {
			ChatID string
			Digest string
		}
		if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
			SELECT chat_id, member_sync_digest AS digest FROM lark_chat_bindings
			WHERE object_type = ? AND object_id = ?::uuid AND deleted_at IS NULL
			LIMIT 1`, objectType, objectID).Scan(&row).Error; err != nil {
			logx.WithContext(ctx).Errorf("[lark-chat-sync] trigger lookup failed object=%s/%s err=%v", objectType, objectID, err)
			return
		}
		if strings.TrimSpace(row.ChatID) == "" {
			return
		}
		// 复用对账那一套：按群聚合成员并集、指纹没变就不碰飞书
		if err := syncOneLarkChat(ctx, svcCtx, larkChatSyncTarget{ChatID: row.ChatID, Digest: row.Digest}); err != nil {
			logx.WithContext(ctx).Errorf("[lark-chat-sync] trigger failed chat_id=%s err=%v", row.ChatID, err)
		}
	}()
}
