package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// 自动拉群（REQ-3933）的纯逻辑：群名、成员去重、群主选取。
// 与 DB / Lark HTTP 调用解耦，便于单测。

const (
	larkChatObjectRequirement = "requirement"
	larkChatObjectProject     = "project"

	// larkChatNameMaxRunes 飞书群名上限 60 个字符，按 rune 计。
	larkChatNameMaxRunes = 60

	// 绑定来源：前端按它走两套已绑定展示（Figma 6515-139279 自动 / 6180-4883 手工）
	larkChatBindSourceAuto   = "auto"
	larkChatBindSourceManual = "manual"
)

// larkChatCandidate 一个待入群的人：ReceiveID 为空表示拿不到飞书标识。
type larkChatCandidate struct {
	UserID    string
	UserName  string
	ReceiveID string
	RoleKey   string
	IsPrimary bool
	SortOrder int64
}

// larkChatSkipped 未能入群的人，随响应返回给前端提示。
type larkChatSkipped struct {
	UserID   string `json:"userId"`
	UserName string `json:"userName,omitempty"`
	Reason   string `json:"reason"`
}

const larkChatSkipReasonNoLarkID = "no_lark_id"

// buildLarkChatName 需求「{标题} - 需求群【REQ-编号】」/ 项目「{标题} - 项目群」；
// 标题为空用对象 ID 兜底；自定义名优先；超出上限时保留需求编号。
func buildLarkChatName(objectType, title, objectID, code, custom string) string {
	name := strings.TrimSpace(custom)
	if name == "" {
		label, fallbackPrefix := "项目群", "项目"
		if objectType == larkChatObjectRequirement {
			label, fallbackPrefix = "需求群", "需求"
		}
		if trimmed := strings.TrimSpace(title); trimmed != "" {
			name = fmt.Sprintf("%s - %s", trimmed, label)
		} else {
			name = fmt.Sprintf("%s-%s", fallbackPrefix, strings.TrimSpace(objectID))
		}
		if objectType == larkChatObjectRequirement && strings.TrimSpace(code) != "" {
			suffix := "【" + strings.TrimSpace(code) + "】"
			if trimmed := strings.TrimSpace(title); trimmed != "" {
				tail := " - " + label + suffix
				return truncateLarkChatRunes(trimmed, larkChatNameMaxRunes-len([]rune(tail))) + tail
			}
			return truncateLarkChatRunes(name, larkChatNameMaxRunes-len([]rune(suffix))) + suffix
		}
	}
	return truncateLarkChatRunes(name, larkChatNameMaxRunes)
}

// truncateLarkChatRunes 按 rune 截断，不加省略号——群名要原样可用，
// 且 package logic 里已有一个会补「…」的 truncateRunes（webhook_envelope_changes.go），
// 所以这里带模块前缀避免重名。
func truncateLarkChatRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// collectLarkChatMembers 按 user_id 去重，剔掉没有飞书标识的人，并保证发起人在列。
func collectLarkChatMembers(rows []larkChatCandidate, initiator larkChatCandidate) ([]larkChatCandidate, []larkChatSkipped) {
	members := make([]larkChatCandidate, 0, len(rows)+1)
	skipped := make([]larkChatSkipped, 0)
	seen := make(map[string]struct{}, len(rows)+1)
	skippedSeen := make(map[string]struct{})

	add := func(c larkChatCandidate) {
		userID := strings.TrimSpace(c.UserID)
		if userID == "" {
			return
		}
		if _, ok := seen[userID]; ok {
			return
		}
		if strings.TrimSpace(c.ReceiveID) == "" {
			if _, ok := skippedSeen[userID]; !ok {
				skippedSeen[userID] = struct{}{}
				skipped = append(skipped, larkChatSkipped{UserID: userID, UserName: c.UserName, Reason: larkChatSkipReasonNoLarkID})
			}
			return
		}
		seen[userID] = struct{}{}
		members = append(members, c)
	}

	for _, row := range rows {
		add(row)
	}
	// 发起人必在群里，哪怕他不是成员也不是关注人
	add(initiator)
	return members, skipped
}

// collectLarkChatMembersWithoutInitiator 成员补齐用：只去重和剔除无飞书标识的人，
// 不额外追加发起人（补人场景里操作者未必属于该对象）。
func collectLarkChatMembersWithoutInitiator(rows []larkChatCandidate) ([]larkChatCandidate, []larkChatSkipped) {
	return collectLarkChatMembers(rows, larkChatCandidate{})
}

// pickLarkChatOwner 群主顺序：PD → 发起人；取不到飞书标识的人不能当群主。
func pickLarkChatOwner(members []larkChatCandidate, initiator larkChatCandidate) string {
	for _, roleKey := range []string{"PD"} {
		matched := make([]larkChatCandidate, 0, 2)
		for _, m := range members {
			if !strings.EqualFold(strings.TrimSpace(m.RoleKey), roleKey) {
				continue
			}
			if strings.TrimSpace(m.ReceiveID) == "" {
				continue
			}
			matched = append(matched, m)
		}
		if len(matched) == 0 {
			continue
		}
		sort.SliceStable(matched, func(i, j int) bool {
			if matched[i].IsPrimary != matched[j].IsPrimary {
				return matched[i].IsPrimary
			}
			return matched[i].SortOrder < matched[j].SortOrder
		})
		return matched[0].ReceiveID
	}
	return strings.TrimSpace(initiator.ReceiveID)
}

const larkChatSkipReasonRejected = "rejected_by_lark"

// resolveLarkChatBotIDs 建群时要邀请的机器人：调用方自身的应用会自动入群，重复传会被飞书拒绝，
// 所以与 LarkOpenAPI.AppID 相同时不传；未配置 Abee 时返回空。
func resolveLarkChatBotIDs(abeeAppID, selfAppID string) []string {
	appID := strings.TrimSpace(abeeAppID)
	if appID == "" || strings.EqualFold(appID, strings.TrimSpace(selfAppID)) {
		return nil
	}
	return []string{appID}
}

// splitLarkChatInvalidMembers 把飞书返回的 invalid_user_id_list 从成员里摘出来归入 skipped，
// 群已经建好了，不该因为个别人没认出来就整体失败。
func splitLarkChatInvalidMembers(members []larkChatCandidate, invalid []string) ([]larkChatCandidate, []larkChatSkipped) {
	if len(invalid) == 0 {
		return members, nil
	}
	bad := make(map[string]struct{}, len(invalid))
	for _, id := range invalid {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			bad[trimmed] = struct{}{}
		}
	}
	kept := make([]larkChatCandidate, 0, len(members))
	skipped := make([]larkChatSkipped, 0)
	for _, m := range members {
		if _, ok := bad[m.ReceiveID]; ok {
			skipped = append(skipped, larkChatSkipped{UserID: m.UserID, UserName: m.UserName, Reason: larkChatSkipReasonRejected})
			continue
		}
		kept = append(kept, m)
	}
	return kept, skipped
}

// larkChatMemberDigest 成员集合指纹。用于成员对账：与库里存的不同才去调飞书。
// 入参是「本轮尝试同步的全部成员」，不是「成功的成员」——否则始终拉不进去的人会导致每轮重试。
func larkChatMemberDigest(userIDs []string) string {
	if len(userIDs) == 0 {
		return ""
	}
	normalized := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, id := range userIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	if len(normalized) == 0 {
		return ""
	}
	sort.Strings(normalized)
	sum := sha256.Sum256([]byte(strings.Join(normalized, ",")))
	return hex.EncodeToString(sum[:])
}

// larkChatApplink 打开群的 applink。飞书没有群的网页 URL，只能走客户端协议链接。
func larkChatApplink(chatID string) string {
	id := strings.TrimSpace(chatID)
	if id == "" {
		return ""
	}
	return "https://applink.larksuite.com/client/chat/open?openChatId=" + url.QueryEscape(id)
}
