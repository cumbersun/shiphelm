package logic

import (
	"slices"

	"gateai_aicp/apps/backend/internal/types"
)

var feedbackSites = []string{"主站", "主站CEX", "主站DEX（Web3）", "全局", "土耳其站", "欧洲站", "美国站", "澳洲站", "阿联酋站", "英国站", "巴哈马站", "日本站", "新加坡站", "巴西站"}
var feedbackClients = []string{"Flutter", "iOS", "Android", "FE", "H5", "Plugin", "BE", "WBE", "API", "Engine", "WS", "Admin", "DATA", "GA", "PD", "AI"}
var feedbackTags = []string{"涉及资损", "多用户多次反馈", "大客户反馈", "KOL反馈", "用户情绪很大", "其他"}

func feedbackSiteRoute(site string) string {
	switch site {
	case "主站", "主站CEX":
		return "cex"
	case "主站DEX（Web3）":
		return "web3"
	}
	if slices.Contains(feedbackSites, site) {
		return "regional"
	}
	return ""
}

func validateNewFeedbackSiteGroup(sites types.FeedbackSites) error {
	if len(sites) > 1 && slices.ContainsFunc(sites, func(site string) bool { return feedbackSiteRoute(site) != "regional" }) {
		return feedbackFieldError("attributes.site", "所属站点只能选择一个一级分类")
	}
	return nil
}

func feedbackChoicesValid(values, options []string, single bool) bool {
	if len(values) == 0 || (single && len(values) != 1) {
		return false
	}
	seen := map[string]bool{}
	for _, value := range values {
		if !slices.Contains(options, value) || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

// Unchanged historical values stay readable and do not block unrelated edits.
// The site is set on creation. Other changed fields use the current PRD dictionary.
func validateFeedbackAttributeChoices(next types.FeedbackAttributes, old *types.FeedbackAttributes) error {
	if old != nil && !slices.Equal(next.Site, old.Site) {
		return feedbackFieldError("attributes.site", "反馈单创建后不可修改所属站点")
	}
	for _, field := range []struct {
		path, label               string
		values, options, previous []string
		single                    bool
	}{
		{"site", "所属站点", next.Site, feedbackSites, nil, false},
		{"clientTypes", "所属端", next.ClientTypes, feedbackClients, nil, false},
		{"tagIds", "反馈单打标", next.TagIDs, feedbackTags, nil, true},
	} {
		if old != nil {
			switch field.path {
			case "site":
				field.previous = old.Site
			case "clientTypes":
				field.previous = old.ClientTypes
			case "tagIds":
				field.previous = old.TagIDs
			}
			if slices.Equal(field.values, field.previous) {
				continue
			}
		}
		if !feedbackChoicesValid(field.values, field.options, field.single) {
			return feedbackFieldError("attributes."+field.path, "请选择有效的"+field.label)
		}
	}

	return nil
}
