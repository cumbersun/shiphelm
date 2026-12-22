package types

// 个人推送（REQ-3732）面向页面的请求与响应。
//
// 与既有的 WebhookSubscriptionDTO 刻意分开：那一套是给管理员/配置同步用的，
// 字段按协议组织（payloadMode、payloadTemplate、headers…）；个人页面要的是
// "发到哪、关心什么、现在好不好"，按用途组织。中间的翻译放在 logic 层。

// CreateUserWebhookReq 新建一条 Webhook。
//
// 面向开发者（D21/D22）：**只要名字和地址**。事件在创建后到编辑抽屉里勾，
// 新建时一个都不勾——与 GitLab 一样，建完先看到它存在，再决定推什么。
type CreateUserWebhookReq struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// PatchUserWebhookReq 编辑。指针字段区分"没传"与"传了空值"。
type PatchUserWebhookReq struct {
	Name *string `json:"name,omitempty"`
	URL  *string `json:"url,omitempty"`
	// Events 要订阅的原始事件全集（**整体替换**，不是增量）。
	// 传空数组 = 取消订阅所有事件，这是合法状态：Webhook 还在，只是不推东西。
	Events []string `json:"events,omitempty"`
	// Enabled 用户自己的暂停/启用开关。
	Enabled *bool `json:"enabled,omitempty"`
	// Format 输出格式："raw"=原始 JSON（给程序）、"lark"=Lark 群消息（给人）。
	// 不传 = 不改。新建时按地址自动认，这里是让用户推翻自动判断的地方。
	Format *string `json:"format,omitempty"`
}

// UserWebhookDTO 页面上一行推送。
type UserWebhookDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL 收件地址**明文**。
	//
	// 为什么不脱敏：面向开发者之后地址不是秘密（GitLab 也是明文显示），
	// 真正的秘密是签名密钥。而脱敏过的地址会让"编辑"没法回填原值——
	// 这正是 2026-09-15 那个"点编辑地址就空了"的 bug 的根因。
	URL string `json:"url"`
	// SecretTail 密钥后 4 位；没配密钥时为空。完整密钥任何接口都取不回。
	SecretTail string `json:"secretTail,omitempty"`
	// Events 实际订阅的原始事件。空数组表示一个都没勾，不会推任何东西。
	Events []string `json:"events"`
	// EventLabels 与 Events 一一对应的人话说法，前端不自己翻译。
	EventLabels []string `json:"eventLabels"`
	// EventTotal 平台一共有多少种事件，供页面显示 "已勾 3 / 共 36"。
	// 由后端给，前端不写死——events.go 增删事件时不必改前端。
	EventTotal int `json:"eventTotal"`
	// Format 输出格式："raw"=原始 JSON（给程序）、"lark"=Lark 群消息（给人）。
	//
	// C′：平台只管推、不替你过滤（D21 的内核不变），但承认"推给程序"和"推给人"
	// 需要不同的包装。格式是包装，不是过滤。
	Format  string `json:"format"`
	Enabled bool   `json:"enabled"`
	// PausedBySystem 连续失败被平台自动暂停。
	PausedBySystem bool `json:"pausedBySystem"`
	// PausedReasonText 自动暂停的人话原因，可直接显示。
	PausedReasonText    string `json:"pausedReasonText,omitempty"`
	ConsecutiveFailures int    `json:"consecutiveFailures,omitempty"`
	LastDeliveryStatus  string `json:"lastDeliveryStatus,omitempty"`
	LastDeliveredAt     string `json:"lastDeliveredAt,omitempty"`
	CreatedAt           string `json:"createdAt"`
	UpdatedAt           string `json:"updatedAt"`
}

// CreateUserWebhookResp 新建的结果。
type CreateUserWebhookResp struct {
	Webhook UserWebhookDTO `json:"webhook"`
	// Secret **一次性**返回：自定义地址由平台生成签名密钥，只在这里出现这一次，
	// 之后任何接口都只给后 4 位（D8/Q2，与 MCP 凭证同一条纪律）。
	Secret string `json:"secret,omitempty"`
}

// UserWebhookListResp 我的推送列表 + 配额。
type UserWebhookListResp struct {
	Items []UserWebhookDTO `json:"items"`
	// Used / Limit 配额，页面据此禁用"新建"并给提示。
	Used  int `json:"used"`
	Limit int `json:"limit"`
}

// UserWebhookCatalogResp 事件目录，由后端下发。
// 前端不写死任何事件字符串，否则 events.go 一改两边就漂（A6）。
type UserWebhookCatalogResp struct {
	Events []UserWebhookEvent `json:"events"`
}

// UserWebhookEvent 事件目录里的一条。
type UserWebhookEvent struct {
	// Type 机器名，形如 requirement.status_changed，是 payload 里 eventType 的取值。
	Type string `json:"type"`
	// Label 人话说法，列表与投递记录里显示它。
	Label string `json:"label"`
	// Hint 什么情况下会触发，给详情抽屉用。
	Hint string `json:"hint,omitempty"`
	// Domain 所属对象（需求 / Bug / 工作项 …），供分组与筛选。
	Domain string `json:"domain"`
	// Action 动作（新建 / 更新 / 状态变化 / 删除 …）。
	Action string `json:"action"`
}

// UserWebhookDeliveryDTO 投递记录里的一行。
type UserWebhookDeliveryDTO struct {
	ID        string `json:"id"`
	EventType string `json:"eventType"`
	// EventLabel 事件的人话说法。
	EventLabel string `json:"eventLabel"`
	Status     string `json:"status"`
	// StatusText 结果的人话说法：已送达 / 送不进去 / 排队重试中。
	StatusText string `json:"statusText"`
	// ReasonText 失败时的人话原因。
	ReasonText   string `json:"reasonText,omitempty"`
	AttemptCount int    `json:"attemptCount"`
	// IsTest 这条是不是"发一条测试"造出来的。测试件不能重发（重发要拿原事件重新组包，
	// 而测试件没有对应的真事件），页面据此把「重发」置灰并标出来，而不是让人点了才吃 400。
	IsTest bool `json:"isTest"`
	// Replayable 这条现在能不能重发。平台自己还在重试的（排队中/重试等待）不给重发，
	// 否则等于催一件本来就会再来一次的事，还会打乱退避节奏。
	Replayable bool `json:"replayable"`
	// DeliveryConfirmed 平台**有没有能力确认**对方真的收下了。
	//
	// false = 只知道对方回了 2xx。原始 JSON 格式下我们不猜别人服务的响应体语义
	// （对标 GitLab），所以页面如实写「对方已应答」而不是「已送达」——
	// 把 2xx 说成已送达，正是那 21 条"其实一条都没进群"的假成功的由来。
	DeliveryConfirmed bool `json:"deliveryConfirmed"`
	// ResponseExcerpt 对方回的话（截断）。让"回了 2xx 但其实没收下"看得见。
	ResponseExcerpt string `json:"responseExcerpt,omitempty"`
	// 下面四个回答"推的是哪一条"。投递记录这一页存在的唯一理由是排查，
	// 两条「Bug 状态变了」相隔十秒却分不出是哪个 Bug，这页就没法用来排查。
	// 编号/标题/状态取自事件快照（bugNo / requirementNo / taskNo / projectNo，title / name，status）。
	ObjectType  string `json:"objectType,omitempty"`
	ObjectID    string `json:"objectId,omitempty"`
	ObjectNo    string `json:"objectNo,omitempty"`
	ObjectTitle string `json:"objectTitle,omitempty"`
	// ObjectStatus 事件发生后对象的状态原值；ObjectStatusText 是平台枚举里的中文，认不出为空。
	ObjectStatus     string `json:"objectStatus,omitempty"`
	ObjectStatusText string `json:"objectStatusText,omitempty"`
	// ObjectStatusFrom 变更前状态，只在 *.status_changed 且信封里带 changes.status 时有值。
	ObjectStatusFrom     string `json:"objectStatusFrom,omitempty"`
	ObjectStatusFromText string `json:"objectStatusFromText,omitempty"`
	// ChangeLines 改了什么，一行一条、已按字段性质渲染成人话（与 Lark 消息同一份措辞）。
	ChangeLines []string `json:"changeLines,omitempty"`
	// ObjectURL 点得开的详情页地址；WebBaseURL 没配或对象类型没有详情页时为空。
	ObjectURL string `json:"objectUrl,omitempty"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// UserWebhookDeliveryDetailDTO 单条投递的完整证据：我们发了什么、对方回了什么、每次尝试。
// 列表不带这些——一条请求体几 KB，50 条列表不该扛。
type UserWebhookDeliveryDetailDTO struct {
	UserWebhookDeliveryDTO
	// RequestBody 当时真正发出去的请求体（截断到 4000 字）。空串表示这条投递发生在
	// 开始存原文之前（或是没有真事件的测试件）。
	RequestBody string `json:"requestBody"`
	// RequestHeaders 我们带的请求头里**能公开的那几个**：事件类型、事件 ID、时间戳与签名的头名。
	// 签名值本身不给——它是用密钥算的，给出来等于把密钥的一半摆在页面上。
	RequestHeaders map[string]string               `json:"requestHeaders"`
	ResponseStatus int                             `json:"responseStatus"`
	ResponseBody   string                          `json:"responseBody"`
	Attempts       []UserWebhookDeliveryAttemptDTO `json:"attempts"`
}

// UserWebhookDeliveryAttemptDTO 一次尝试：第几次、什么时候、结果。
type UserWebhookDeliveryAttemptDTO struct {
	AttemptNo      int    `json:"attemptNo"`
	StartedAt      string `json:"startedAt"`
	FinishedAt     string `json:"finishedAt,omitempty"`
	ResponseStatus int    `json:"responseStatus"`
	// ReasonText 这次没成的人话原因；成功为空。
	ReasonText string `json:"reasonText,omitempty"`
}

type UserWebhookDeliveryListResp struct {
	Items []UserWebhookDeliveryDTO `json:"items"`
}
