package review

import "time"

const (
	WorkItemTypeReview = "review"

	TypeRequirementInfo    = "REQUIREMENT_INFO_REVIEW"
	TypeRequirementQuality = "REQUIREMENT_QUALITY_REVIEW"

	InfoNodeCode    = "start_1"
	QualityNodeCode = "research_1"

	InfoTitle    = "需求信息审查"
	QualityTitle = "需求质量审查"

	InstancePending        = "pending"
	InstanceWaitingAI      = "waiting_ai"
	InstancePendingConfirm = "pending_confirm"
	InstanceConfirming     = "confirming"
	InstanceCompleted      = "completed"

	RoundWaitingAI      = "waiting_ai"
	RoundPendingConfirm = "pending_confirm"
	RoundConfirming     = "confirming"
	RoundCompleted      = "completed"
	RoundSuperseded     = "superseded"

	AttemptQueued    = "queued"
	AttemptRunning   = "running"
	AttemptSucceeded = "succeeded"
	AttemptFailed    = "failed"

	DefaultAttemptTimeout = 3 * time.Minute
)

var (
	Priorities       = []string{"P0", "P1", "P2", "P3"}
	Complexities     = []string{"L1", "L2", "L3", "L4"}
	ClientTypes      = []string{"web", "APP", "H5", "BE"}
	Sites            = []string{"MAIN", "AU", "TR", "UK", "BS", "BR", "AE", "JP", "EU", "MG", "VN", "REGIONAL_GLOBAL", "NONE"}
	RequirementTypes = []string{
		"链上/WEB3/钱包/合约交互",
		"交易产品/订单/策略",
		"页面/UI/内容/SEO/多语言",
		"平台配置/研发基建/统一化",
		"资产/资金/账户/支付/法币",
		"增长/营销/触达/运营/活动",
		"注册/登录/KYC/安全",
		"行情/数据/币种上下架",
		"合规/风控/用户治理/清退",
		"AI/网关/成本中心/内部工具",
		"其它",
	}
	// 需通知的需求类型。存储值即中文文案，按字符串精确匹配。
	NoticeRequirementTypes = []string{
		"链上/WEB3/钱包/合约交互",
		"交易产品/订单/策略",
		"资产/资金/账户/支付/法币",
		"增长/营销/触达/运营/活动",
		"注册/登录/KYC/安全",
		"合规/风控/用户治理/清退",
	}
)
