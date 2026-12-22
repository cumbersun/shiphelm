package enums

var ProjectStatusOptions = []EnumOption{
	{Value: "pending_approval", DisplayName: "待立项"},
	{Value: "approved", DisplayName: "已立项"},
	{Value: "executing", DisplayName: "执行中"},
	{Value: "verifying", DisplayName: "验证中"},
	{Value: "pending_closure", DisplayName: "待结项"},
	{Value: "closed", DisplayName: "已结项"},
	{Value: "cancelled", DisplayName: "已取消"},
	{Value: "terminated", DisplayName: "已终止"},
}

var ProjectPriorityOptions = []EnumOption{
	{Value: "P0", DisplayName: "P0 紧急"},
	{Value: "P1", DisplayName: "P1 高"},
	{Value: "P2", DisplayName: "P2 中"},
	{Value: "P3", DisplayName: "P3 低"},
}

var ProjectTypeOptions = []EnumOption{
	{Value: "construction", DisplayName: "0-1建设型"},
	{Value: "evolution", DisplayName: "阶段演进型"},
	{Value: "improvement", DisplayName: "业务改善型"},
	{Value: "governance", DisplayName: "基础治理型"},
	{Value: "iteration", DisplayName: "常规迭代项目"},
}

var ProjectLevelOptions = []EnumOption{
	{Value: "S", DisplayName: "S"},
	{Value: "A", DisplayName: "A"},
	{Value: "B", DisplayName: "B"},
	{Value: "C", DisplayName: "C"},
}

var ProjectSourceOptions = []EnumOption{
	{Value: "PRODUCT", DisplayName: "产品发起"},
	{Value: "TECH_DEBT", DisplayName: "技术债清理"},
	{Value: "TEMPORARY", DisplayName: "临时发起"},
	{Value: "OKR", DisplayName: "OKR 拆解"},
}

var ProjectHealthStatusOptions = []EnumOption{
	{Value: "normal", DisplayName: "进展正常"},
	{Value: "at_risk", DisplayName: "存在风险"},
	{Value: "off_track", DisplayName: "进展偏离"},
}

var ProjectIsClosedOptions = []EnumOption{
	{Value: "true", DisplayName: "是"},
	{Value: "false", DisplayName: "否"},
}

var ProjectResolutionOptions = []EnumOption{
	{Value: "fixed", DisplayName: "已修复"},
	{Value: "delayed", DisplayName: "延迟修复"},
	{Value: "unreproduce", DisplayName: "无法复现"},
	{Value: "no_fix", DisplayName: "无需修复"},
	{Value: "duplicate", DisplayName: "重复Bug"},
	{Value: "by_design", DisplayName: "设计如此"},
	{Value: "invalid", DisplayName: "无效Bug"},
}
