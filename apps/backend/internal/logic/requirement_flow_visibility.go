package logic

import (
	"context"
	"encoding/json"
	"strings"

	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"
)

// 需求流程节点的「可见性」判定 —— 单一真源在这里。
//
// ## 为什么这段代码会出现在后端（给前端同事看的）
//
// 这套规则原来只住在前端 `apps/frontend/src/views/requirement-lifecycle/flowVisibility.ts`：
// 后端把**全量**节点连同 enabledRoleKeys 一起吐出去，由前端自己算哪些节点该显示。
// 只要页面是唯一的消费者，这样没问题。
//
// 但现在需求流程还有第二个消费者：Abee/Agent 走 MCP 工具读需求上下文，它拿到的是同一份
// 后端数据，却没有前端那段过滤逻辑，于是把用户根本没启用的节点也当成"待处理"，
// 进而把"这条需求卡在哪"回答错——2026-08-20 实测：REQ-1861 只启用了 PD验收 和 收益评估，
// Abee 却报"卡在 V1 技术架构预研"，而那个节点在这条需求上压根不存在。
//
// 同一条业务规则有两个消费者时，把它留在其中一个消费者里，另一个就一定会跟它漂移。
// 所以规则下沉到后端，前端与 Agent 共用这一份，**不要再在任何一端重写一遍**。
//
// ## 改动对前端意味着什么
//
// 后端会在返回卡片时带上 `visible` 字段（见 types.LifecyclePhaseCard.Visible）。
// 前端不需要再自己算：直接用这个字段过滤即可。原来的 flowVisibility.ts 保留成薄壳，
// 只是转读这个字段，方便回滚与灰度，等确认没问题后可以整份删掉。
//
// 如果你发现这里的判定和页面上的预期不一致，**不要在前端加补丁绕过去**，
// 那样两边又会分裂。直接找 Jory（Codriver AI 负责人）改这里，一处改、两端生效。
//
// ## 判定规则本身（与原前端实现逐条对齐）
//
//  1. 卡片标了 skipTaskGeneration 的，一律可见（它不依赖角色）；
//  2. 需求的「活跃角色集合」= enabledRoleKeys ∪ 真的有人的 members 角色 ∪ 真的有人的 participants 角色；
//     "真的有人"指用户 id/userId/userKey/username 至少有一个非空，participants 里还要排除占位的 "-"；
//  3. 卡片自身的角色集合 = card.Roles[].RoleKey ∪ card 自带的 roleKey（roleId 需要经角色目录换成 roleKey）；
//  4. 卡片没有任何角色 → 不可见（原实现如此：算不出归属就不展示，避免露出模板里的空节点）；
//  5. 否则只要卡片角色与活跃角色有交集就可见。
//
// 角色 key 一律 TrimSpace + ToUpper 后比较，两端保持同一套归一化。

// normalizeRoleKey 归一化角色 key。与前端 normalizeRawRoleKey 行为一致。
func normalizeRoleKey(roleKey string) string {
	return strings.ToUpper(strings.TrimSpace(roleKey))
}

// roleGroupHasRealUsers 判断一个角色组里是否**真的有人**。
//
// 只要有一个用户的 ID / UserID / UserKey / Username 非空就算数——四个字段都看，是因为
// 不同来源（成员表、参与人快照、批量导入）填充的字段不一样，只看其中一个会漏判，
// 把有人的角色误判成空角色，节点就会凭空消失。
func roleGroupHasRealUsers(users []types.LifecycleProjectRoleUser) bool {
	for _, user := range users {
		if strings.TrimSpace(user.UserID) != "" ||
			strings.TrimSpace(user.ID) != "" ||
			strings.TrimSpace(user.UserKey) != "" ||
			strings.TrimSpace(user.Username) != "" {
			return true
		}
	}
	return false
}

// participantNamesHaveRealUsers 判断参与人名单里是否真的有人。
// 参与人是按名字存的快照，空串和占位符 "-" 都不算人。
func participantNamesHaveRealUsers(names []string) bool {
	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" && trimmed != "-" {
			return true
		}
	}
	return false
}

// BuildRequirementActiveRoleKeys 算出这条需求的「活跃角色集合」。
//
// 三个来源取并集，缺一不可：
//   - enabledRoleKeys：产品口径的真源，包含"启用了但还没派人"的空角色槽；
//   - members：有人的角色（有些历史需求没写 enabledRoleKeys，只能靠成员反推）；
//   - participants：参与人快照里有人的角色（同上，兜底用）。
//
// 少取任何一个来源，都会把本该显示的节点藏掉。
func BuildRequirementActiveRoleKeys(
	enabledRoleKeys []string,
	members []types.LifecycleProjectRoleGroup,
	participants map[string][]string,
) map[string]bool {
	active := make(map[string]bool, len(enabledRoleKeys)+len(members))
	for _, roleKey := range enabledRoleKeys {
		if key := normalizeRoleKey(roleKey); key != "" {
			active[key] = true
		}
	}
	for _, member := range members {
		if strings.EqualFold(strings.TrimSpace(member.MemberType), "WATCHER") {
			continue
		}
		if !roleGroupHasRealUsers(member.Users) {
			continue
		}
		if key := normalizeRoleKey(member.RoleKey); key != "" {
			active[key] = true
		}
	}
	for roleKey, names := range participants {
		if !participantNamesHaveRealUsers(names) {
			continue
		}
		if key := normalizeRoleKey(roleKey); key != "" {
			active[key] = true
		}
	}
	return active
}

// cardRoleKeys 取一张卡片自身涉及的角色 key 集合。
// roleKey 为空时用 roleID 去角色目录里换，换不到就跳过——换不到说明这张卡的角色配置本身有问题，
// 按规则 4 它会被判为不可见，这比瞎猜一个角色安全。
func cardRoleKeys(card types.LifecyclePhaseCard, roleKeyByRoleID map[string]string) []string {
	keys := make([]string, 0, len(card.Roles)+1)
	seen := make(map[string]bool, len(card.Roles)+1)
	add := func(raw string) {
		if key := normalizeRoleKey(raw); key != "" && !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	for _, role := range card.Roles {
		if strings.TrimSpace(role.RoleKey) != "" {
			add(role.RoleKey)
			continue
		}
		if mapped, ok := roleKeyByRoleID[strings.TrimSpace(role.RoleID)]; ok {
			add(mapped)
		}
	}
	return keys
}

// ShouldShowFlowCardByRoleKeys 是可见性判定的**中立内核**，两条链路最终都落到这里。
//
// 之所以不直接接收 types.LifecyclePhaseCard：Agent/MCP 那条读路径走的是直连 SQL，
// 手里只有 role_key 字符串，并不组装完整的 LifecyclePhaseCard。让它为了调用判定而去
// 拼一个假卡片，既浪费又容易在拼装时引入偏差。所以内核只认「跳过标记 + 角色 key 列表」，
// 各链路各自把自己的数据形状适配过来即可——**规则只有这一份**。
func ShouldShowFlowCardByRoleKeys(skipTaskGeneration bool, cardRoleKeys []string, activeRoleKeys map[string]bool) bool {
	// 规则 1：不生成任务的卡片不依赖角色，恒可见。
	if skipTaskGeneration {
		return true
	}
	normalized := make([]string, 0, len(cardRoleKeys))
	for _, raw := range cardRoleKeys {
		if key := normalizeRoleKey(raw); key != "" {
			normalized = append(normalized, key)
		}
	}
	// 规则 4：算不出角色归属的卡片不展示。
	if len(normalized) == 0 {
		return false
	}
	// 规则 5：与活跃角色有交集即可见。
	for _, key := range normalized {
		if activeRoleKeys[key] {
			return true
		}
	}
	return false
}

// ShouldShowRequirementFlowCard 是给 lifecycle 链路（前端接口）用的适配层。
// activeRoleKeys 由 BuildRequirementActiveRoleKeys 产出。
func ShouldShowRequirementFlowCard(
	card types.LifecyclePhaseCard,
	activeRoleKeys map[string]bool,
	roleKeyByRoleID map[string]string,
) bool {
	return ShouldShowFlowCardByRoleKeys(card.SkipTaskGeneration, cardRoleKeys(card, roleKeyByRoleID), activeRoleKeys)
}

// loadRequirementActiveRoleKeys 给 Agent/MCP 直连读路径用：查出这条需求的活跃角色集合。
//
// 返回 nil 表示"查不出来"，调用方据此**退化成不过滤**。这是有意的：可见性过滤是为了让
// 回答更准，不是安全边界；一次查询失败就把整条流程藏空，比多露几个节点糟糕得多。
// （真正的越权控制在 EnsureRequirementReadable，不在这里。）
func loadRequirementActiveRoleKeys(ctx context.Context, db *gorm.DB, requirementID string) map[string]bool {
	if db == nil || strings.TrimSpace(requirementID) == "" {
		return nil
	}
	// enabledRoleKeys 存在 requirements.extra 的 lifecycle 段里，是产品口径的真源
	// （包含"启用了但还没派人"的空角色槽，只看成员表会漏掉它们）。
	var extraRaw string
	if err := db.WithContext(ctx).
		Table("requirements").
		Select("COALESCE(extra::text, '')").
		Where("id = ? AND deleted_at IS NULL", requirementID).
		Limit(1).Scan(&extraRaw).Error; err != nil {
		return nil
	}
	enabled := parseEnabledRoleKeysFromExtraJSON(extraRaw)

	// 参与人兜底：有些历史需求没写 enabledRoleKeys，只能靠"这个角色下真的有人"反推。
	var participantRows []struct {
		RoleKey string `gorm:"column:role_key"`
	}
	if err := db.WithContext(ctx).
		Table("requirement_participants AS rp").
		Select("DISTINCT ro.role_key AS role_key").
		Joins("JOIN roles ro ON ro.id = rp.role_id").
		Where("rp.requirement_id = ? AND rp.deleted_at IS NULL AND COALESCE(rp.user_id::text, '') <> '' AND COALESCE(rp.member_type, '') <> 'WATCHER'", requirementID).
		Find(&participantRows).Error; err != nil {
		// 参与人查不到不致命，enabledRoleKeys 通常已经够用了。
		participantRows = nil
	}

	active := make(map[string]bool, len(enabled)+len(participantRows))
	for _, key := range enabled {
		if k := normalizeRoleKey(key); k != "" {
			active[k] = true
		}
	}
	for _, row := range participantRows {
		if k := normalizeRoleKey(row.RoleKey); k != "" {
			active[k] = true
		}
	}
	// 一个活跃角色都没有，说明这条需求压根没配过角色（或数据异常）。
	// 此时过滤会把所有节点清空，反而更糟——退化成不过滤。
	if len(active) == 0 {
		return nil
	}
	return active
}

// parseEnabledRoleKeysFromExtraJSON 从 requirements.extra 的 JSON 文本里取 lifecycle.enabledRoleKeys。
// 解析失败一律返回空——外部数据必须容错，不能因为一条脏 extra 就让读接口整个报错。
func parseEnabledRoleKeysFromExtraJSON(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var extra struct {
		Lifecycle struct {
			EnabledRoleKeys []string `json:"enabledRoleKeys"`
		} `json:"lifecycle"`
	}
	if err := json.Unmarshal([]byte(raw), &extra); err != nil {
		return nil
	}
	return extra.Lifecycle.EnabledRoleKeys
}

// requirementNodeRoleIDs 取一批节点的去重 role_id，供角色 key 批量换取。
func requirementNodeRoleIDs(rows []*model.RequirementNodes) []string {
	seen := make(map[string]bool, len(rows))
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		roleIDs := []string{row.RoleId}
		if row.DefaultTaskRules.Valid {
			if rules, err := templaterules.Parse(json.RawMessage(row.DefaultTaskRules.String)); err == nil {
				for _, rule := range rules {
					roleIDs = append(roleIDs, rule.RoleID)
				}
			}
		}
		for _, rawID := range roleIDs {
			id := strings.TrimSpace(rawID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func requirementNodeRoleKeys(row *model.RequirementNodes, roleKeyByID map[string]string) []string {
	ids := requirementNodeRoleIDs([]*model.RequirementNodes{row})
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, roleKeyByID[id])
	}
	return keys
}

// loadRoleKeysByID 批量换取 role_id → role_key。查询失败返回空表，调用方按
// "换不到 key → 该节点判不可见"的既有规则 4 处理——这里刻意不做静默放行，
// 因为放行会把未启用角色的节点重新漏给模型，恰是本过滤要堵的口子。
func loadRoleKeysByID(ctx context.Context, db *gorm.DB, roleIDs []string) map[string]string {
	keys, _ := loadRoleKeysByIDWithError(ctx, db, roleIDs)
	return keys
}

func loadRoleKeysByIDWithError(ctx context.Context, db *gorm.DB, roleIDs []string) (map[string]string, error) {
	result := make(map[string]string, len(roleIDs))
	if db == nil || len(roleIDs) == 0 {
		return result, nil
	}
	var rows []struct {
		ID      string `gorm:"column:id"`
		RoleKey string `gorm:"column:role_key"`
	}
	if err := db.WithContext(ctx).
		Table("roles").
		Select("id, role_key").
		Where("id IN ? AND deleted_at IS NULL", roleIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = row.RoleKey
	}
	return result, nil
}
