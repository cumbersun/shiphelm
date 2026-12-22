package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/svc"
)

// 按本轮锚点回捞 Abee 这一轮写了哪些对象（REQ-5209 / 2.4）。
//
// 数据来自 audit_logs：每次 agent 写操作都在**写事务里同步**插一行，带
// context->>'turnId'（本轮锚点）与 context->'result'（工具返回的原样快照）。
// 同步这一点很关键——回复收尾时记录一定已经在库里，不像 outbox 那样要等消费者。
//
// **不自己拼 URL**：result 里的 url 就是工具当初返回给模型的那个，直接取用，
// 两边永远一致；前端路由改了也不会漂成打不开的地址。

// larkAbeeTurnWriteLimit 单轮回捞上限。批量建单可能上百条，全查回来没意义——
// 渲染层只展示前几条，这里多取一点用于"共 N 条"的计数即可。
const larkAbeeTurnWriteLimit = 50

type larkAbeeTurnWriteLookup struct {
	svcCtx *svc.ServiceContext
}

// NewLarkAbeeTurnWriteLookup 供 worker 注入；svcCtx 缺 DB 时返回 nil，
// 调用方按"没接这个能力"处理（回复照发，只是不附链接）。
func NewLarkAbeeTurnWriteLookup(svcCtx *svc.ServiceContext) larkabee.TurnWriteLookup {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return nil
	}
	return &larkAbeeTurnWriteLookup{svcCtx: svcCtx}
}

func (l *larkAbeeTurnWriteLookup) WritesForTurn(ctx context.Context, turnID string) ([]larkabee.TurnWrite, error) {
	turnID = strings.TrimSpace(turnID)
	if turnID == "" {
		return nil, nil
	}

	// 只取成功的写：失败行的 result 是空的，列出来只会让人以为写成功了。
	//
	// 这里**整份取出 result**，按对象类型的解析交给 turnWritesFromAudit。
	// 原来是在 SQL 里 coalesce 四个编号字段，漏掉了 6 种 resource_type（其中
	// BUG_BATCH / REQUIREMENT_BATCH 是批量建单，一次十几条全都列不出来），
	// 而且批量类的对象在 result->'created' 数组里，SQL 层面也展不开。
	const query = `
select
    al.resource_type                       as resource_type,
    coalesce(al.resource_id::text, '')     as resource_id,
    coalesce(al.context -> 'result', '{}'::jsonb)::text as result_json
from audit_logs al
where al.context ->> 'turnId' = ?
  and al.context ->> 'executionStatus' = 'succeeded'
order by al.created_at asc
limit ?`

	var rows []struct {
		ResourceType string
		ResourceID   string
		ResultJSON   string
	}
	if err := l.svcCtx.DefaultDB.WithContext(ctx).
		Raw(query, turnID, larkAbeeTurnWriteLimit).Scan(&rows).Error; err != nil {
		return nil, err
	}

	// 同一个对象在一轮里可能被写多次（建完再改一次很常见），按对象去重只留第一次出现，
	// 否则回复里会出现两行一模一样的链接。
	seen := make(map[string]struct{}, len(rows))
	writes := make([]larkabee.TurnWrite, 0, len(rows))
	for _, row := range rows {
		for _, write := range turnWritesFromAudit(row.ResourceType, row.ResourceID, []byte(row.ResultJSON)) {
			key := write.ObjectType + "\x00" + write.ObjectID
			if write.ObjectID != "" {
				if _, duplicate := seen[key]; duplicate {
					continue
				}
				seen[key] = struct{}{}
			}
			writes = append(writes, write)
		}
	}
	return writes, nil
}
