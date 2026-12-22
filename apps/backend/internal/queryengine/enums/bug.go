package enums

var BugStatusOptions = []EnumOption{
	{Value: "new", DisplayName: "新建"},
	{Value: "handling", DisplayName: "处理中"},
	{Value: "resolved", DisplayName: "已解决"},
	{Value: "closed", DisplayName: "已关闭"},
	{Value: "reopened", DisplayName: "重新打开"},
	{Value: "suspended", DisplayName: "已挂起"},
}

var BugSeverityOptions = []EnumOption{
	{Value: "blocker", DisplayName: "致命 P0"},
	{Value: "critical", DisplayName: "严重 P1"},
	{Value: "major", DisplayName: "主要 P2"},
	{Value: "minor", DisplayName: "次要 P3"},
	{Value: "trivial", DisplayName: "轻微 P4"},
}

var BugTypeOptions = []EnumOption{
	{Value: "functional", DisplayName: "功能逻辑问题"},
	{Value: "feature_missing", DisplayName: "功能缺失"},
	{Value: "ui", DisplayName: "UI问题"},
	{Value: "config", DisplayName: "配置问题"},
	{Value: "requirement_design", DisplayName: "需求设计问题"},
	{Value: "experience", DisplayName: "体验问题"},
	{Value: "tracking", DisplayName: "埋点问题"},
	{Value: "i18n", DisplayName: "多语言问题"},
	{Value: "security", DisplayName: "安全问题"},
	{Value: "performance", DisplayName: "性能问题"},
	{Value: "compatibility", DisplayName: "兼容性问题"},
	{Value: "edge_case", DisplayName: "异常边界问题"},
	{Value: "legacy", DisplayName: "历史遗留问题"},
	{Value: "requirement_optimization", DisplayName: "需求类优化"},
	{Value: "qc_unnotified", DisplayName: "未通知QC"},
	{Value: "network_stutter", DisplayName: "网络/卡顿"},
	{Value: "external", DisplayName: "外部问题"},
}

// BugTypeLegacyOptions 只用于解析历史数据，不再作为新建或筛选的可选项。
var BugTypeLegacyOptions = []EnumOption{
	{Value: "data", DisplayName: "数据问题"},
	{Value: "render", DisplayName: "UI问题"},
}

var BugClientTypeOptions = []EnumOption{
	{Value: "flutter", DisplayName: "Flutter"},
	{Value: "ios", DisplayName: "iOS"},
	{Value: "android", DisplayName: "Android"},
	{Value: "fe", DisplayName: "FE"},
	{Value: "h5", DisplayName: "H5"},
	{Value: "plugin", DisplayName: "Plugin"},
	{Value: "be", DisplayName: "BE"},
	{Value: "wbe", DisplayName: "WBE"},
	{Value: "api", DisplayName: "API"},
	{Value: "engine", DisplayName: "Engine"},
	{Value: "ws", DisplayName: "WS"},
	{Value: "admin", DisplayName: "Admin"},
	{Value: "data", DisplayName: "Data"},
	{Value: "ga", DisplayName: "GA"},
	{Value: "pd", DisplayName: "PD"},
	{Value: "ai", DisplayName: "AI"},
}

var BugDiscoveryMethodOptions = []EnumOption{
	{Value: "qc_test", DisplayName: "QC测试"},
	{Value: "user_report", DisplayName: "用户上报"},
	{Value: "ai_detect", DisplayName: "AI识别"},
	{Value: "ai_cluster", DisplayName: "AI 反馈聚类"},
	{Value: "internal_use", DisplayName: "内部使用"},
	{Value: "code_review", DisplayName: "代码审查"},
	{Value: "prod_patrol", DisplayName: "生产巡检"},
	{Value: "prod_self", DisplayName: "生产自查"},
}

var BugDiscoveryPhaseOptions = []EnumOption{
	{Value: "smoke", DisplayName: "冒烟"},
	{Value: "regress", DisplayName: "回归"},
	{Value: "test", DisplayName: "测试"},
	{Value: "staging", DisplayName: "预发"},
	{Value: "canary", DisplayName: "灰度"},
	{Value: "prod", DisplayName: "生产"},
	{Value: "self", DisplayName: "自查"},
}

var BugReproducibleOptions = []EnumOption{
	{Value: "consistent", DisplayName: "必现"},
	{Value: "occasional", DisplayName: "偶现"},
}

var BugAutoSourceOptions = []EnumOption{
	{Value: "incident", DisplayName: "故障自动化创建"},
	{Value: "feedback", DisplayName: "反馈单自动化创建"},
	{Value: "patrol", DisplayName: "巡检自动化创建（非P0 P1）"},
	{Value: "api_test", DisplayName: "接口自动化创建"},
	{Value: "web_auto", DisplayName: "web自动化创建"},
	{Value: "app_auto", DisplayName: "APP自动化创建"},
}

var BugResolutionOptions = []EnumOption{
	{Value: "fixed", DisplayName: "已修复"},
	{Value: "delayed", DisplayName: "延迟修复"},
	{Value: "unreproduce", DisplayName: "无法复现"},
	{Value: "no_fix", DisplayName: "无需修复"},
	{Value: "duplicate", DisplayName: "重复Bug"},
	{Value: "by_design", DisplayName: "设计如此"},
	{Value: "invalid", DisplayName: "无效Bug"},
}
