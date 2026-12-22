import type { Message } from "@/pages/harness/conversation/reused/core/types/thread"

export interface SubagentEnvelope {
  type: "subagent_stream"
  event_type: string
  run_id: string
  root_thread_id: string
  task_id: string
  parent_task_id: string
  depth: number
  agent_name: string
  child_thread_id: string | null
  ts: string
  data: Record<string, unknown>
  message?: string | null
  code?: string | null
}

export interface ToolEvent {
  toolName: string
  status: "running" | "done" | "failed"
  argsPreview?: string
  resultPreview?: string
  error?: string
}

export interface BizEvent {
  seq: number
  eventType: string
  data: Record<string, unknown>
}

export interface SubagentUsage {
  input: number
  output: number
  total: number
  cacheRead: number
  cacheCreation: number
}

export interface SubagentRef {
  task_id: string
  child_thread_id: string | null
  agent_name: string
  depth: number
  status: SubagentNode["status"]
}

export interface SubagentNode {
  taskId: string
  parentTaskId: string
  depth: number
  agentName: string
  childThreadId: string | null
  /** Child Langfuse Trace id（32 hex）；来自 subagent_meta.langfuse_trace_id，历史 hydrate 后可用。 */
  langfuseTraceId: string | null
  toolCallId: string | null
  description: string | null
  /** 完整委派 prompt（来源单一 data.prompt）；历史占位 Node 为 null，回放由 humanText 兜底。 */
  promptText: string | null
  /** 自洽 langchain Message[]（coarse 合成 / fine 累积 / 历史直读）。 */
  messages: Message[]
  /** message_id → messages 下标（fine 累积）。 */
  messageIndex: Record<string, number>
  /** 合成 message/tool_call 自增计数（coarse 占位 id）。 */
  synthSeq: number
  /** 业务语义事件（DR 轻量特化）。 */
  bizEvents: BizEvent[]
  bizSeq: number
  status: "running" | "completed" | "failed" | "timed_out" | "partial"
  summary: string | null
  usage: SubagentUsage | null
  artifactPaths: string[]
  error: string | null
  errorCode: string | null
  children: string[]
  hydrated: "live" | "thread-state" | false
  startedAt: string | null
  endedAt: string | null
}

export interface SubagentState {
  nodes: Record<string, SubagentNode>
  byToolCallId: Record<string, string>
  roots: string[]
  order: string[]
}
