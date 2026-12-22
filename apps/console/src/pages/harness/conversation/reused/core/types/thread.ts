/**
 * 会话线程与消息的核心类型定义。
 *
 * 尽量复用 @langchain/langgraph-sdk 导出的类型，
 * 仅在需要对齐后端 ThreadState 时做补充定义。
 */

// SDK 已导出 Message / AIMessage / HumanMessage / ToolMessage / DefaultToolCall 等
// 直接 re-export 供业务层使用，避免重复定义
export type {
  Message,
  AIMessage,
  HumanMessage,
  ToolMessage,
  SystemMessage,
  DefaultToolCall,
  ToolCallWithResult,
  Thread,
} from "@langchain/langgraph-sdk"

/**
 * 前端使用的 ThreadState，对齐后端 `limen.agents.thread_state.ThreadState`。
 *
 * SDK 的 `ThreadState` 是通用的 checkpoint 级别状态容器，
 * 这里定义的是 `.values` 里面的业务状态结构。
 */
export interface AgentThreadValues {
  /** 对话消息列表（由 LangGraph add_messages reducer 管理） */
  messages: import("@langchain/langgraph-sdk").Message[]
  /** 生成的工件路径列表 */
  artifacts: string[]
  /** 会话标题 */
  title?: string | null
  /** 后端抽取的会话信息（含标题） */
  extracted?: { title?: string | null } | null
  /** 会话状态 */
  status?: "active" | "interrupted" | "ended"
  /** 上下文摘要 */
  summary?: string | null
  /** 用户画像文本（会话级，由 UserProfileMiddleware 写入） */
  user_profile?: string | null
}

/**
 * 消息内容块（复杂内容场景，如图文混排）。
 * SDK 已有 MessageContentText / MessageContentImageUrl，
 * 此处提供一个简化别名用于渲染层。
 */
export interface MessageContentBlock {
  type: string
  text?: string
  [key: string]: unknown
}
