package types

// 自动拉群与绑定群（REQ-3933）的请求/响应结构。

type CreateLarkChatReq struct {
	ObjectType string `json:"objectType"`
	ObjectID   string `json:"objectId"`
	// Name 可选，前端允许拉群前改名；留空按默认规则生成。
	Name string `json:"name,omitempty"`
	// Recreate 已绑定时另建新群并把关联切过去（旧群不解散、不踢人）。
	// 默认 false：已绑定时幂等返回既有群。
	Recreate bool `json:"recreate,omitempty"`
}

// BindLarkChatReq 绑定现有群 / 换绑共用。
type BindLarkChatReq struct {
	ObjectType string `json:"objectType"`
	ObjectID   string `json:"objectId"`
	ChatID     string `json:"chatId"`
}

// SyncLarkChatMembersReq 拉人进群。UserIDs 为空表示补齐该对象当前全部成员与关注人。
type SyncLarkChatMembersReq struct {
	ObjectType string   `json:"objectType"`
	ObjectID   string   `json:"objectId"`
	UserIDs    []string `json:"userIds,omitempty"`
}

// RepairLarkChatReq 单步重试：abee | tab。
type RepairLarkChatReq struct {
	ObjectType string `json:"objectType"`
	ObjectID   string `json:"objectId"`
	Step       string `json:"step"`
}

type LarkChatSkippedUser struct {
	UserID   string `json:"userId"`
	UserName string `json:"userName,omitempty"`
	Reason   string `json:"reason"`
}

type LarkChatResp struct {
	ChatID string `json:"chatId"`
	Name   string `json:"name,omitempty"`
	// ChatURL applink，前端点群名直接打开 Lark 群。
	ChatURL     string   `json:"chatUrl,omitempty"`
	OwnerUserID string   `json:"ownerUserId,omitempty"`
	MemberCount int      `json:"memberCount,omitempty"`
	BotIDs      []string `json:"botIds,omitempty"`
	// BindSource auto=自动拉群，manual=绑定现有群/换绑
	BindSource    string                `json:"bindSource,omitempty"`
	AbeeJoined    bool                  `json:"abeeJoined"`
	TabCreated    bool                  `json:"tabCreated"`
	AlreadyExists bool                  `json:"alreadyExists,omitempty"`
	Skipped       []LarkChatSkippedUser `json:"skipped,omitempty"`
}

// LarkChatSearchItem 搜群结果。
type LarkChatSearchItem struct {
	ChatID      string `json:"chatId"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
}

type LarkChatSearchResp struct {
	Items []LarkChatSearchItem `json:"items"`
}

// LarkChatInfoResp 实时群信息：群名、头像。绑定表只存了绑定当时的群名快照，
// 头像根本没存，前端在已绑定态单独拉一次，拿不到就用默认头像。
type LarkChatInfoResp struct {
	ChatID string `json:"chatId"`
	Name   string `json:"name,omitempty"`
	Avatar string `json:"avatar,omitempty"`
}

// LarkChatObjectItem 反查：一个群绑了哪些需求 / 项目。
type LarkChatObjectItem struct {
	ObjectType string `json:"objectType"`
	ObjectID   string `json:"objectId"`
	Title      string `json:"title,omitempty"`
}

type LarkChatObjectsResp struct {
	ChatID string               `json:"chatId"`
	Items  []LarkChatObjectItem `json:"items"`
}

// LarkChatMembersResp 拉人进群结果。
type LarkChatMembersResp struct {
	ChatID  string                `json:"chatId"`
	Added   int                   `json:"added"`
	Skipped []LarkChatSkippedUser `json:"skipped,omitempty"`
}
