import type { Message } from "@/pages/harness/conversation/reused/core/types/thread"
import type { ToolResult } from "@/pages/harness/conversation/reused/core/types/tool"
import type { Plan } from "@/pages/harness/conversation/reused/core/types/plan"
import type { SubagentRef } from "@/pages/harness/conversation/reused/core/types/subagent"

export interface ContextBlock { kind: string; text: string }

/** 单次 LLM 调用（一轮 loop / 一条 AIMessage，或一个 subagent 小计）的 token 用量。 */
export interface LoopUsage {
  /** 该用量在本轮内的来源序号；subagent 用量复用其所属 AIMessage 的 loopIndex。 */
  loopIndex: number
  /** main = 主链路 AIMessage；subagent = task_tool 返回的子 agent 累计。 */
  kind: "main" | "subagent"
  /** usage.input_tokens，已包含 cacheRead + cacheCreation。 */
  input: number
  output: number
  cacheRead: number
  cacheCreation: number
  /** input - cacheRead - cacheCreation，即真正新增（计费）输入。 */
  newInput: number
  model?: string
}

export interface TurnTokens {
  /** 主链路每轮 loop 用量，按 loopIndex 升序。 */
  loops: LoopUsage[]
  total: {
    input: number
    output: number
    cacheRead: number
    cacheCreation: number
    newInput: number
  }
  /** total.cacheRead / total.input；input 为 0 时为 0。 */
  cacheRate: number
}

export interface TurnMeta {
  traceId?: string
  sessionId?: string
  model?: string
  tokens?: TurnTokens
  durationMs?: number
  contextBlocks?: ContextBlock[]
}

export type ToolStep = {
  kind: "tool"
  toolCall: { id?: string; name: string; args: Record<string, unknown> }
  result?: ToolResult
  interruptData?: { type: string; user_response: unknown; [k: string]: unknown }
  durationMs?: number
  /** 来源 AIMessage 的轮次序号（从 0 起）。 */
  loopIndex: number
  /** task_tool 返回的子 agent 累计用量（后端透出时才有）。 */
  subagentUsage?: LoopUsage
  /** 该工具步派生出的子 agent 引用（subagent 流式时才有）。 */
  subagentRef?: SubagentRef
}
export type NarrationStep = { kind: "narration"; text: string; collapsible: boolean; loopIndex: number }
export type ThinkingStep = { kind: "thinking"; text: string; loopIndex: number }
/** 子 agent 业务语义事件步（DR 轻量特化）；真正渲染见 subagent column。 */
export type BizStep = { kind: "biz"; eventType: string; data: Record<string, unknown>; loopIndex: number }
export type TurnStep = ToolStep | NarrationStep | ThinkingStep | BizStep

export type TerminalBlock =
  | { kind: "text"; text: string; loopIndex: number }
  | { kind: "widget"; widgetCode: string; loopIndex: number }
  | { kind: "artifact"; toolCall: { id?: string; name: string; args: Record<string, unknown> }; result?: ToolResult; loopIndex: number }

export interface Turn {
  id: string | undefined
  human: Message
  steps: TurnStep[]
  terminal: TerminalBlock[]
  /** plan_create/plan_update 聚合后的当前计划快照（thread 级单例，仅挂在全局最新那一轮）。 */
  plan?: Plan
  meta: TurnMeta
  status: "streaming" | "done" | "error" | "interrupted"
}
