package adapter

import "context"

// Adapter 定义各平台 AI 客户端的统一启动接口
type Adapter interface {
	// Launch 启动 AI 客户端并注入 prompt
	// taskId: 平台任务 ID，用于 trace 和状态回传
	// prompt: 构建好的平台专用 prompt 文本
	// folder: GUI 平台的工作目录，为空时指向 ~/ 用户目录
	Launch(ctx context.Context, taskId, prompt string, folder string) error
	// IsInstalled 检测该客户端是否已安装
	IsInstalled(ctx context.Context) bool
}

// SessionFocuser 是 Codex / Claude 启动器可选实现的会话聚焦能力。
// Cursor 不实现该接口，继续保持原有的单次 deeplink 启动行为。
type SessionFocuser interface {
	Focus(ctx context.Context, taskId string) error
}

// SessionLauncher 是能够在首次启动后返回平台会话 ID 的可选能力。
// 返回空 ID 表示平台已经成功打开，但会话尚未完成本地索引；后续聚焦时可再次解析。
type SessionLauncher interface {
	LaunchWithSession(ctx context.Context, taskId, prompt string, folder string) (sessionID string, err error)
}

// SessionResolver 根据稳定的 task ID 查找平台已经创建的会话。
// 用于兼容升级前只保存 task/platform、尚未保存 session ID 的绑定。
type SessionResolver interface {
	ResolveSession(ctx context.Context, taskId string) (sessionID string, err error)
}

// SessionValidator 按已经持久化的平台会话 ID 校验会话是否仍然存在。
// 续执行应优先使用已绑定的 ID；只有旧绑定没有 ID 时才回退到 task ID 搜索。
type SessionValidator interface {
	ValidateSession(ctx context.Context, sessionID string) error
}

// ExactSessionFocuser 按平台会话 ID 精确打开对应对话，而不是只聚焦应用窗口。
type ExactSessionFocuser interface {
	FocusSession(ctx context.Context, taskId, sessionID string) error
}

// SessionPrompter 按稳定会话 ID 打开原对话，并把本次 prompt 带入该对话。
// 与 SessionFocuser 不同，它用于“再次执行”而不是单纯返回会话。
type SessionPrompter interface {
	PromptSession(ctx context.Context, taskId, sessionID, prompt, folder string) error
}

// SessionDraftRestorer 在平台尚未创建稳定会话 ID 时，恢复首次启动时的原始草稿。
// 典型场景是 Codex Desktop 已预填 prompt、但用户尚未发送，此时平台还没有 thread ID。
type SessionDraftRestorer interface {
	RestoreDraft(ctx context.Context, taskId, prompt string, folder string) error
}
