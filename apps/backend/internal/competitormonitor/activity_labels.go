package competitormonitor

import "strings"

// Presentation only: preserve native enums, taxonomy and evidence in the report.
func activitySurfaceLabel(value string) string {
	value = strings.TrimSpace(value)
	switch value {
	case "", "unknown", "未知":
		return "产品面待确认"
	}
	if label := map[string]string{"spot": "现货", "derivatives": "衍生品", "wallet": "钱包", "web3": "Web3", "agent": "Agent", "ai_assistant": "AI 助手", "earn": "理财", "social": "社交", "api": "API"}[value]; label != "" {
		return label
	}
	return value
}

func activityTypeLabel(value string) string {
	if label := map[string]string{"launch": "产品发布", "partnership": "合作", "beta": "内测", "promotion": "营销活动", "incentive": "激励", "ecosystem": "生态", "policy": "政策", "competition": "竞赛", "unknown": "活动类型待确认", "": "活动类型待确认"}[value]; label != "" {
		return label
	}
	return value
}

func activityClaimLabel(value string) string {
	if label := map[string]string{"direct_fact": "直接事实", "explicit_strategy": "官方明确策略", "inference": "推断（待确认）", "hypothesis": "假设（待确认）", "unknown": "信息性质待确认", "": "信息性质待确认"}[value]; label != "" {
		return label
	}
	return value
}

func activityConfidenceLabel(value string) string {
	if label := map[string]string{"high": "高", "medium": "中", "low": "低"}[value]; label != "" {
		return label
	}
	return value
}
