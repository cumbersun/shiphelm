package logic

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
)

// 个人推送的扇出循环。
//
// 每 FanoutIntervalSeconds 跑一轮，一轮做四件事：
//
//	读游标 → 按 id 读 nexus_outbox 的下一批 → 事件类型命中 + 可见性过滤 → 落库并推进游标
//
// 三条设计约束，每条都对应一个真会出事的场景：
//
//   - **没人订阅时必须是零成本。** 生产上线初期一条个人订阅都没有，
//     这时只推进游标、一行都不写，否则白白扫全量事件。
//   - **游标必须单调推进。** 停在原地会反复重扫同一段；跳着走会漏事件。
//     所以哪怕这一批一条都没命中，也要把游标推到这批的最后一条。
//   - **相关人员判定每批重算（D12，0 延迟）。** Resolver 的生命周期就是一轮，
//     跑完即弃；批内按 (用户, 对象) 复用，跨批一律重算。

// FanoutUserSubscriptions 跑一轮个人扇出，返回本轮新生成的投递条数。
//
// 每一条返回路径都会把结果记进游标行（见 RecordUserFanoutRun）——
// 这个循环停摆过两次且毫无痕迹，光靠日志定位不了，所以把"上一轮跑成什么样"
// 写进它本来就要更新的那一行。
func (l *WebhookLogic) FanoutUserSubscriptions() (created int, err error) {
	defer func() {
		// panic 也要留痕：否则进程重启后连"它死在哪一步"都无从查起。
		if rec := recover(); rec != nil {
			if repository, e := l.repo(); e == nil {
				repository.RecordUserFanoutRun(l.ctx, "panic", fmt.Errorf("%v", rec))
			}
			panic(rec)
		}
	}()
	return l.fanoutUserSubscriptionsOnce()
}

func (l *WebhookLogic) fanoutUserSubscriptionsOnce() (int, error) {
	conf := l.svcCtx.Conf().Webhook.UserSubscriptions
	if !conf.ResolvedEnabled() {
		return 0, nil
	}
	repository, err := l.repo()
	if err != nil {
		return 0, err
	}

	offset, err := repository.ReadUserFanoutOffset(l.ctx)
	if err != nil {
		if repo.IsWebhookFanoutOffsetMissing(err) {
			// 游标行不在，本轮什么都不做。日志是唯一的痕迹——RecordUserFanoutRun 写的
			// 正是这一行，缺行时它也会影响 0 行，写不进去。
			l.Errorf("[webhook] user fanout halted: %v", err)
			return 0, err
		}
		repository.RecordUserFanoutRun(l.ctx, "read_offset_failed", err)
		return 0, err
	}
	rows, err := repository.ListOutboxAfter(l.ctx, offset, conf.ResolvedFanoutBatchSize())
	if err != nil {
		repository.RecordUserFanoutRun(l.ctx, "list_outbox_failed", err)
		return 0, err
	}
	if len(rows) == 0 {
		repository.RecordUserFanoutRun(l.ctx, repo.WebhookFanoutOutcomeIdle, nil)
		return 0, nil
	}
	lastID := rows[len(rows)-1].ID

	subs, err := repository.ListEnabledUserSubscriptions(l.ctx)
	if err != nil {
		repository.RecordUserFanoutRun(l.ctx, "list_subscriptions_failed", err)
		return 0, err
	}
	if len(subs) == 0 {
		// 一条个人订阅都没有：直接把游标推到这批末尾，零写入。
		return 0, l.advanceUserFanoutOffset(repository, offset, lastID, "advanced_no_subscriptions")
	}

	plan := l.planUserFanout(rows, subs)
	plan.LastOffsetID = lastID
	if len(plan.Items) == 0 {
		outcome := fmt.Sprintf("advanced_no_match rows=%d subs=%d skipped=%s", len(rows), len(subs), firstNonEmpty(plan.SkipSummary, "-"))
		return 0, l.advanceUserFanoutOffset(repository, offset, lastID, outcome)
	}

	created, err := repository.CommitUserFanout(l.ctx, offset, plan)
	if err != nil {
		if repo.IsWebhookFanoutOffsetMoved(err) {
			// 另一个实例处理了这一段，本轮作废，下一轮从新游标接着来。
			l.Infof("[webhook] user fanout skipped: offset moved by another worker offset=%d", offset)
			repository.RecordUserFanoutRun(l.ctx, "skipped_offset_moved", nil)
			return 0, nil
		}
		repository.RecordUserFanoutRun(l.ctx, fmt.Sprintf("commit_failed items=%d", len(plan.Items)), err)
		return 0, err
	}
	repository.RecordUserFanoutRun(l.ctx, fmt.Sprintf("committed rows=%d items=%d created=%d skipped=%s", len(rows), len(plan.Items), created, firstNonEmpty(plan.SkipSummary, "-")), nil)
	if created > 0 {
		l.Infof("[webhook] user fanout committed events=%d deliveries=%d offset=%d->%d",
			len(rows), created, offset, lastID)
	}
	return created, nil
}

// advanceUserFanoutOffset 推进游标并记一笔结果。
//
// "没推动"不是错误：pre 与 prod 共用一个库，两套 worker 会同时扫同一段，
// 谁先推进谁算数，后到的那一轮作废、下一轮从新游标接着来。
// 但也不能当成推进成功——那会把这一批记成"已处理"却其实没人处理。
func (l *WebhookLogic) advanceUserFanoutOffset(repository repo.WebhookRepository, from, to int64, outcome string) error {
	err := repository.AdvanceUserFanoutOffset(l.ctx, from, to)
	if repo.IsWebhookFanoutOffsetMoved(err) {
		l.Infof("[webhook] user fanout skipped: offset moved by another worker offset=%d", from)
		repository.RecordUserFanoutRun(l.ctx, "skipped_offset_moved", nil)
		return nil
	}
	repository.RecordUserFanoutRun(l.ctx, outcome, err)
	return err
}

// planUserFanout 算出这一批该给谁投什么。
//
// 顺序有意是"先按事件类型筛，再判相关人员"：人员判定要查库，
// 而绝大多数事件根本没人订阅它的类型，先筛掉能省下大部分查询。
func (l *WebhookLogic) planUserFanout(rows []repo.NexusOutboxRow, subs []repo.WebhookSubscriptionRecord) repo.WebhookFanoutPlan {
	// 事件类型 → 订阅者，建一次用一批。
	byEvent := map[string][]repo.WebhookSubscriptionRecord{}
	for _, sub := range subs {
		for _, eventType := range jsonStringSlice(sub.Events) {
			byEvent[eventType] = append(byEvent[eventType], sub)
		}
	}

	resolver := NewWebhookAudienceResolver(l.ctx, l.svcCtx)
	plan := repo.WebhookFanoutPlan{}
	// 有订阅者却被跳过的行，按原因计数。丢行是静默的，必须留痕。
	skipped := map[string]int{}
	skip := func(reason string, row repo.NexusOutboxRow) {
		skipped[reason+":"+strings.TrimSpace(row.EventType)]++
		l.Infof("[webhook] user fanout skipped row=%d event=%s object=%s/%s reason=%s",
			row.ID, row.EventType, row.ObjectType, row.ObjectID, reason)
	}
	for _, raw := range rows {
		// 先把动态区事件翻译成订阅目录里的说法，再按事件类型筛订阅者。
		// 留痕一律用 raw：日志里要看得见原始事件名，否则排查时不知道它是归一来的。
		row := normalizeActivityFanoutRow(raw)
		candidates := byEvent[strings.TrimSpace(row.EventType)]
		if len(candidates) == 0 {
			continue
		}
		objectType, objectID := fanoutObjectOf(row)
		if objectID == "" {
			// 定位不到对象就判不了"谁是相关人员"。不推——推送是外发动作，不确定就不发。
			skip("no_object", raw)
			continue
		}
		userIDs := make([]string, 0, len(candidates))
		for _, sub := range candidates {
			userIDs = append(userIDs, strings.TrimSpace(sub.ScopeID))
		}
		// 信封增强只做一次，所有订阅者共用；失败回落原信封，不影响推送。
		// 注意 PayloadHash 仍是原快照的哈希——它标识"源事件"，不随增强变。
		// 放在相关人员判定**之前**：判定看的是改完之后的对象，被移出的人已不在名单上，
		// 得靠 changes 把 TA 补回来（removedPeopleIDs）。
		enriched, changes := l.enrichUserFanoutEnvelopeWithChanges(row)
		row.Payload = enriched
		visible := resolver.UsersToNotify(objectType, objectID, userIDs)
		if l.audienceForTest != nil {
			visible = l.audienceForTest(objectType, objectID, userIDs)
		}
		visibleSet := make(map[string]struct{}, len(visible))
		for _, userID := range visible {
			visibleSet[userID] = struct{}{}
		}
		if removed := removedPeopleIDs(changes); len(removed) > 0 {
			candidateSet := make(map[string]struct{}, len(userIDs))
			for _, id := range userIDs {
				candidateSet[id] = struct{}{}
			}
			for _, id := range removed {
				if _, subscribed := candidateSet[id]; subscribed {
					visibleSet[id] = struct{}{}
				}
			}
		}
		if len(visibleSet) == 0 {
			skip("audience_empty", raw)
			continue
		}
		for _, sub := range candidates {
			if _, ok := visibleSet[strings.TrimSpace(sub.ScopeID)]; !ok {
				continue
			}
			plan.Items = append(plan.Items, repo.WebhookFanoutItem{Row: row, SubscriptionID: sub.ID})
		}
	}
	if len(skipped) > 0 {
		parts := make([]string, 0, len(skipped))
		for k, n := range skipped {
			parts = append(parts, fmt.Sprintf("%s=%d", k, n))
		}
		sort.Strings(parts)
		plan.SkipSummary = strings.Join(parts, ",")
	}
	return plan
}

// activityHostEventTypes 动态区条目挂在哪类宿主上，就归一成哪个订阅项。
// 目录里只有需求与 Bug 两条"评论变更"；task / project / mission 宿主没有对应项，
// 不归一——按事件类型筛订阅者时自然落空，不会误推给无关的人。
var activityHostEventTypes = map[string]string{
	"requirement": "requirement.comment_changed",
	"bug":         "bug.comment_changed",
}

// normalizeActivityFanoutRow 把动态区事件翻译成订阅目录里的说法。
//
// 2026-09 起动态区评论走 POST /api/activity/comments，事件是 activity.comment.*
// （aggregate_type=activity_comment，aggregate_id 是评论自己的 id）；而订阅目录里
// 一直写的是 requirement.comment_changed / bug.comment_changed——那是老路由
// POST /api/comments 的事件名。两边对不上，用户勾了"评论变更"一条都收不到：
// 2026-09-18 在 pre 实测确认，requirement.comment_changed 最后一条停在 08-24，
// 而同期 activity.comment.created 仍在以每天数百条的量产生。
//
// 归一化放在按事件类型筛订阅者**之前**，并且连对象一起换成评论所挂的宿主。
// 这样可见性判定、信封回填、change_lines 全都走既有的需求 / Bug 路径，
// 不必为动态区另开一条并行链路——少一条链路就少一处会漂移的地方。
func normalizeActivityFanoutRow(row repo.NexusOutboxRow) repo.NexusOutboxRow {
	sourceEventType := strings.TrimSpace(row.EventType)
	if !strings.HasPrefix(sourceEventType, "activity.") {
		return row
	}
	var envelope struct {
		Payload struct {
			ObjectType string `json:"objectType"`
			ObjectID   string `json:"objectId"`
		} `json:"payload"`
	}
	if len(row.Payload) == 0 {
		return row
	}
	if err := json.Unmarshal(row.Payload, &envelope); err != nil {
		return row
	}
	hostType := strings.TrimSpace(envelope.Payload.ObjectType)
	hostID := strings.TrimSpace(envelope.Payload.ObjectID)
	eventType, ok := activityHostEventTypes[hostType]
	if !ok || hostID == "" {
		return row
	}
	row.EventType = eventType
	row.ObjectType = hostType
	row.ObjectID = hostID
	row.Payload = rewriteActivityEnvelope(row.Payload, sourceEventType, eventType, hostType, hostID)
	return row
}

// rewriteActivityEnvelope 把归一化的结果落进信封本身。
//
// 只改 row 的列不够：发给订阅者的 JSON 是 row.Payload 原样透传的，
// 里面的 eventType 仍写着 activity.comment.created。订阅的是「需求评论变更」、
// 收到的却是另一个名字，接收方按 eventType 分流会全部落空
// （2026-09-18 在 test 实测到这一步才发现）。
//
// 顺带补 links.requirement / links.bug：信封增强靠 links 找主对象，
// 给附属对象回填所属需求 / Bug 的编号、标题和链接。动态区事件原本没有 links，
// 不补的话订阅者只会看到一个裸的 comment uuid，认不出是哪条需求下的评论。
func rewriteActivityEnvelope(raw json.RawMessage, sourceEventType, eventType, hostType, hostID string) json.RawMessage {
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope == nil {
		return raw
	}
	envelope["eventType"] = eventType

	// 归一化把 created / updated / deleted 三种动作合并成了同一个事件名，
	// 动作信息不能就这么丢掉：change_lines 靠 payload.action 区分
	// 「评论：新增 / 修改 / 删除」，动态区事件的 payload 里没有这个字段，
	// 丢了就一律显示成"新增"——删掉一条评论，订阅者收到的却是"新增"
	// （2026-09-18 在 test 实测到）。从原始事件名的尾段补回来。
	if payload, ok := envelope["payload"].(map[string]any); ok {
		if _, exists := payload["action"]; !exists {
			if idx := strings.LastIndex(sourceEventType, "."); idx >= 0 && idx+1 < len(sourceEventType) {
				payload["action"] = sourceEventType[idx+1:]
			}
		}
	}

	links, _ := envelope["links"].(map[string]any)
	if links == nil {
		links = map[string]any{}
	}
	if _, exists := links[hostType]; !exists {
		links[hostType] = map[string]any{"id": hostID, "type": hostType}
	}
	envelope["links"] = links
	rewritten, err := json.Marshal(envelope)
	if err != nil {
		return raw
	}
	return rewritten
}

// fanoutObjectOf 找出这条事件说的是哪个对象。
//
// nexus_outbox 的 object_type/object_id 通常已经填好；填不上时退回 aggregate_*，
// 再退回 payload 里的 id。三层兜底是因为不同拓扑规则填的字段不完全一致
// （2026-09-15 在 test 库核对过五类事件的真实行）。
func fanoutObjectOf(row repo.NexusOutboxRow) (string, string) {
	objectType := strings.TrimSpace(row.ObjectType)
	objectID := strings.TrimSpace(row.ObjectID)
	if objectType == "" {
		objectType = strings.TrimSpace(row.AggregateType)
	}
	if objectID == "" {
		objectID = strings.TrimSpace(row.AggregateID)
	}
	if objectType == "" {
		if before, _, ok := strings.Cut(strings.TrimSpace(row.EventType), "."); ok {
			objectType = before
		}
	}
	if objectID == "" && len(row.Payload) > 0 {
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(row.Payload, &payload); err == nil {
			objectID = strings.TrimSpace(payload.ID)
		}
	}
	return objectType, objectID
}
