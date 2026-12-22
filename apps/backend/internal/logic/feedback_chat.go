package logic

import (
	"errors"
	"slices"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

var ErrFeedbackChatConfiguration = errors.New("反馈协作群配置不完整，请联系管理员配置现有群 chat_id")

func resolveFeedbackChatGroups(sites types.FeedbackSites, ids map[string]string) ([]types.FeedbackCollaborationGroup, error) {
	groups := []types.FeedbackCollaborationGroup{}
	seen := map[string]bool{}
	for _, site := range sites {
		code := feedbackSiteRoute(site)
		var name string
		switch code {
		case "cex":
			name = "RDJ支持-线上问题反馈"
		case "web3":
			name = "Web3支持-用户反馈"
		case "regional":
			name = "分站支持-线上问题反馈群"
		default:
			return nil, ErrFeedbackActionRequest
		}
		id := strings.TrimSpace(ids[code])
		if id == "" {
			return nil, ErrFeedbackChatConfiguration
		}
		if !seen[id] {
			groups = append(groups, types.FeedbackCollaborationGroup{ChatID: id, Name: name, ChatURL: larkChatApplink(id)})
			seen[id] = true
		}
	}
	if len(groups) == 0 {
		return nil, ErrFeedbackActionRequest
	}
	return groups, nil
}

func validateFeedbackSource(kind string, source *string, creating bool) error {
	if source == nil {
		if kind == "suggestion" && creating {
			return feedbackFieldError("feedbackSource", "请选择反馈来源")
		}
		return nil
	}
	if kind != "suggestion" || !slices.Contains([]string{"客户", "问题转建议", "咨询转建议"}, *source) {
		return feedbackFieldError("feedbackSource", "请选择有效的反馈来源")
	}
	return nil
}
