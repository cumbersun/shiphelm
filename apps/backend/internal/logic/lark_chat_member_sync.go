package logic

import (
	"context"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// 成员对账（REQ-3933）。
//
// Codrive 成员写入路径分散在成员管理页、生命周期同步、任务关联、角色协同确认、
// 项目成员和 MCP 批量等至少 6 处，逐处埋点必漏，所以这里用定时对账兜底：
// 按群聚合出「该群关联的所有对象的成员并集」，指纹变了才去调飞书补人。
//
// 两条不变量：
//   - 按 chat_id 聚合，不按单条绑定 —— 一个群可以绑多个对象，群成员应是并集；
//   - 指纹记「尝试同步过的集合」而不是「成功的集合」—— 否则某人始终拿不到
//     飞书标识时，指纹永远对不上，每轮都会重新调飞书。

const (
	defaultLarkChatMemberSyncInterval = 300 * time.Second
	defaultLarkChatMemberSyncBatch    = 50
)

func StartLarkChatMemberSyncWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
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

	interval := defaultLarkChatMemberSyncInterval
	if cfg.MemberSyncIntervalSeconds > 0 {
		interval = time.Duration(cfg.MemberSyncIntervalSeconds) * time.Second
	}
	batchSize := cfg.MemberSyncBatchSize
	if batchSize <= 0 || batchSize > 200 {
		batchSize = defaultLarkChatMemberSyncBatch
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		// 启动先跑一轮，不然重启后要白等一个间隔
		syncLarkChatMembersOnce(ctx, svcCtx, batchSize)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				syncLarkChatMembersOnce(ctx, svcCtx, batchSize)
			}
		}
	}()
}

// larkChatSyncTarget 一个待对账的群。
type larkChatSyncTarget struct {
	ChatID string
	// Digest 该群所有绑定里存的指纹；任一条与当前不符就重算
	Digest string
}

func syncLarkChatMembersOnce(ctx context.Context, svcCtx *svc.ServiceContext, batchSize int) {
	targets, err := loadLarkChatSyncTargets(ctx, svcCtx, batchSize)
	if err != nil {
		logx.WithContext(ctx).Errorf("[lark-chat-sync] load targets failed err=%v", err)
		return
	}
	for _, target := range targets {
		if err := syncOneLarkChat(ctx, svcCtx, target); err != nil {
			logx.WithContext(ctx).Errorf("[lark-chat-sync] chat_id=%s err=%v", target.ChatID, err)
		}
	}
}

func loadLarkChatSyncTargets(ctx context.Context, svcCtx *svc.ServiceContext, batchSize int) ([]larkChatSyncTarget, error) {
	var rows []larkChatSyncTarget
	// 同一个群的多条绑定共享一份成员并集，指纹取任意一条（写回时整群一起更新）
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT chat_id, MIN(member_sync_digest) AS digest
		FROM lark_chat_bindings
		WHERE deleted_at IS NULL
		GROUP BY chat_id
		ORDER BY MIN(COALESCE(member_synced_at, to_timestamp(0)))
		LIMIT ?`, batchSize).Scan(&rows).Error
	return rows, err
}

func syncOneLarkChat(ctx context.Context, svcCtx *svc.ServiceContext, target larkChatSyncTarget) error {
	candidates, err := loadLarkChatUnionMembers(ctx, svcCtx, target.ChatID)
	if err != nil {
		return err
	}
	digest := larkChatMemberDigest(userIDsOfCandidates(candidates))
	if digest == "" || digest == target.Digest {
		// 成员没变，这一轮不碰飞书。但仍要记一次「检查过了」，
		// 否则这些群会一直排在取任务队列最前面，绑定数超过 batchSize 后
		// 靠后的群永远轮不到对账。
		return touchLarkChatSyncedAt(ctx, svcCtx, target.ChatID)
	}

	members, skipped := collectLarkChatMembersWithoutInitiator(candidates)
	if len(members) > 0 {
		result, err := svcCtx.LarkOpenAPIClient.AddChatMembersWithVisibilityRetry(ctx, target.ChatID, larkChatUserIDType, receiveIDsOf(members))
		if err == nil && len(result.RejectedIDs) > 0 {
			// 飞书对「不认识这个人」返回 code:0 + invalid_id_list，不是错误。
			// 这种部分失败不能当成功：指纹一旦写下去，这些人就再也不会被重试。
			// 留着旧指纹让下一轮继续试，同时把名单记下来便于排查。
			logx.WithContext(ctx).Errorf("[lark-chat-sync] chat_id=%s rejected_by_lark=%v", target.ChatID, result.RejectedIDs)
			if touchErr := touchLarkChatSyncedAt(ctx, svcCtx, target.ChatID); touchErr != nil {
				logx.WithContext(ctx).Errorf("[lark-chat-sync] touch synced_at failed chat_id=%s err=%v", target.ChatID, touchErr)
			}
			return nil
		}
		if err != nil {
			// 指纹不更新，下一轮还会重试；但检查时间要推进，否则这个群会一直
			// 占着队首（取任务按 member_synced_at 升序 + LIMIT batchSize），
			// 持续失败的群攒够 batchSize 个之后别的群就永远轮不到了。
			if touchErr := touchLarkChatSyncedAt(ctx, svcCtx, target.ChatID); touchErr != nil {
				logx.WithContext(ctx).Errorf("[lark-chat-sync] touch synced_at failed chat_id=%s err=%v", target.ChatID, touchErr)
			}
			return err
		}
	}
	if len(skipped) > 0 {
		logx.WithContext(ctx).Infof("[lark-chat-sync] chat_id=%s skipped=%d (no lark id)", target.ChatID, len(skipped))
	}

	// 指纹写回整群：明确权限受限者计入尝试集合，避免每轮重复阻塞。
	// 其他失败仍保留旧指纹；权限恢复可通过手动补人重新尝试。
	return svcCtx.DefaultDB.WithContext(ctx).Exec(`
		UPDATE lark_chat_bindings
		SET member_sync_digest = ?, member_synced_at = now(), updated_at = now()
		WHERE chat_id = ? AND deleted_at IS NULL`, digest, target.ChatID).Error
}

// loadLarkChatUnionMembers 该群关联的所有对象的成员并集（含关注人）。
func loadLarkChatUnionMembers(ctx context.Context, svcCtx *svc.ServiceContext, chatID string) ([]larkChatCandidate, error) {
	var rows []larkChatUserRow
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT DISTINCT ON (u.id)
		       u.id AS user_id, u.username, u.user_key, u.extra::text AS extra,
		       NULL::text AS role_key, false AS is_primary, 0 AS sort_order
		FROM lark_chat_bindings b
		LEFT JOIN requirement_participants rp
		       ON b.object_type = 'requirement' AND rp.requirement_id = b.object_id AND rp.deleted_at IS NULL
		LEFT JOIN project_members pm
		       ON b.object_type = 'project' AND pm.project_id = b.object_id AND pm.deleted_at IS NULL
		JOIN users u ON u.id = COALESCE(rp.user_id, pm.user_id) AND u.deleted_at IS NULL
		WHERE b.chat_id = ? AND b.deleted_at IS NULL
		ORDER BY u.id`, chatID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]larkChatCandidate, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.UserID) == "" {
			continue
		}
		out = append(out, larkChatCandidateFromRow(row))
	}
	return out, nil
}

// touchLarkChatSyncedAt 只更新检查时间，不动指纹：用于成员没变、无需调飞书的那一轮。
func touchLarkChatSyncedAt(ctx context.Context, svcCtx *svc.ServiceContext, chatID string) error {
	return svcCtx.DefaultDB.WithContext(ctx).Exec(`
		UPDATE lark_chat_bindings SET member_synced_at = now()
		WHERE chat_id = ? AND deleted_at IS NULL`, chatID).Error
}
