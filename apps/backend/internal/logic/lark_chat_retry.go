package logic

import (
	"fmt"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"

	"github.com/zeromicro/go-zero/core/logx"
)

// maxLarkChatCreateAttempts 每次只剔除飞书本轮新点名的对象：机器人不可用与成员无效
// 可能分轮报出（去掉机器人后才暴露离职成员），但不能无限重试。
const maxLarkChatCreateAttempts = 4

// createChatWithVisibilityRetry 仅在飞书明确点名拒绝时剔除后重试：
// 不可见或已失效（如离职）的成员、不可用的机器人（如 AppID 不属于当前租户）。
// 受限成员只记录日志，不进入响应的 skipped，成功与普通建群保持一致；
// 被剔除的机器人不再计入入群，调用方据返回的 botIDs 判定 Abee 是否在群里。
func (l *LarkChatLogic) createChatWithVisibilityRetry(name string, botIDs []string, members []larkChatCandidate, initiator larkChatCandidate) (larkopenapi.CreateChatResult, []larkChatCandidate, string, []string, error) {
	owner := pickLarkChatOwner(members, initiator)
	for attempt := 1; ; attempt++ {
		created, err := l.svcCtx.LarkOpenAPIClient.CreateChat(l.ctx, larkopenapi.CreateChatRequest{
			Name: name, OwnerID: owner, UserIDType: larkChatUserIDType,
			UserIDList: receiveIDsOf(members), BotIDList: botIDs,
		})
		if err == nil {
			return created, members, owner, botIDs, nil
		}
		if attempt >= maxLarkChatCreateAttempts {
			return created, members, owner, botIDs, err
		}
		_, excludedUsers := larkopenapi.ExcludeCreateChatUsers(err, receiveIDsOf(members))
		keptBots, excludedBots := larkopenapi.ExcludeCreateChatBots(err, botIDs)
		if len(excludedUsers) == 0 && len(excludedBots) == 0 {
			return created, members, owner, botIDs, err
		}
		if len(excludedBots) > 0 {
			logx.WithContext(l.ctx).Infof("[lark-chat] create skip unavailable bots bots=%v err=%v", excludedBots, err)
			botIDs = keptBots
		}
		if len(excludedUsers) == 0 {
			continue
		}
		kept, rejected := splitLarkChatInvalidMembers(members, excludedUsers)
		logx.WithContext(l.ctx).Infof("[lark-chat] create skip rejected members users=%v err=%v", rejected, err)
		if len(kept) == 0 {
			return larkopenapi.CreateChatResult{}, nil, "", botIDs, fmt.Errorf("建群失败：暂无可邀请成员，请联系管理员调整应用可用范围后重试。")
		}
		members = kept
		// 保持 PD 优先，发起人被剔除时不得继续选他为群主。
		remainingInitiator := larkChatCandidate{}
		for _, member := range members {
			if member.ReceiveID == initiator.ReceiveID {
				remainingInitiator = member
				break
			}
		}
		owner = pickLarkChatOwner(members, remainingInitiator)
		if owner == "" {
			owner = members[0].ReceiveID
		}
	}
}
