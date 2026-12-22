package types

// Agent 侧的协作群读写形状。
//
// 2026-09-21 MCP 周审查第三轮 P1：需求 / 项目详情页上人能一键建飞书群、绑定现有群、
// 换绑、解绑，成员随参与人自动同步；Agent 侧一条路由、一个工具都没有，连「这条需求
// 绑了哪个群」都读不到。

// AgentLarkChatBinding 是「这个对象绑了哪个群」的对外形状。
// 没绑时 Bound=false，其余字段留空——而不是返回 404 让调用方猜。
type AgentLarkChatBinding struct {
	Bound       bool   `json:"bound"`
	ObjectType  string `json:"object_type"`
	ObjectID    string `json:"object_id"`
	ChatID      string `json:"chat_id,omitempty"`
	Name        string `json:"name,omitempty"`
	ChatURL     string `json:"chat_url,omitempty"`
	MemberCount int    `json:"member_count,omitempty"`
	// BindSource auto=自动拉的群，manual=绑定的现有群。
	BindSource string `json:"bind_source,omitempty"`
	AbeeJoined bool   `json:"abee_joined"`
}

// AgentLarkChatSaveArguments 是写侧入参。
//
// Chat 刻意**同时接受群名与 chat_id**：让模型去抄一串不透明的 oc_xxx 是 AI 不友好的
// 典型（八问第 1 条）。给名字时服务端用人工链同一个搜索解析，多个同名候选就如实
// 回候选让用户选，不替他挑第一个。
type AgentLarkChatSaveArguments struct {
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
	Action     string `json:"action"`
	Chat       string `json:"chat,omitempty"`
	Name       string `json:"name,omitempty"`
}

// AgentLarkChatCandidate 是群名解析出多个结果时回给用户挑的候选。
type AgentLarkChatCandidate struct {
	ChatID      string `json:"chat_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type AgentLarkChatGetRequest struct {
	ObjectType string `form:"object_type"`
	ObjectID   string `form:"object_id"`
}

type AgentLarkChatSaveRequest = AgentWriteRequest
