import type { Message } from "@/pages/harness/conversation/reused/core/types/thread"
import type { ToolResult } from "@/pages/harness/conversation/reused/core/types/tool"
import type { Plan } from "@/pages/harness/conversation/reused/core/types/plan"
import type { Turn, TurnStep, TerminalBlock, TurnMeta, LoopUsage, TurnTokens } from "@/pages/harness/conversation/reused/core/types/turn"
import type { SubagentRef } from "@/pages/harness/conversation/reused/core/types/subagent"
import {
  extractTextFromMessage,
  extractReasoningContent,
  hasReasoning,
} from "@/pages/harness/conversation/reused/core/utils/message-group"
import { isHiddenTool, isTerminalTool, isNarration, isPlanTool } from "@/pages/harness/conversation/reused/core/utils/classify"

interface RawToolCall { id?: string; name: string; args: Record<string, unknown> }

function toolCalls(m: Message): RawToolCall[] {
  // tc 可能为 undefined：fine tool_call_delta 按非连续 index 落位会留空洞，若被 [...sparse] 实体化即成 undefined 元素；
  // 先过滤再读 .name，对任意稀疏/脏 tool_calls 数组兜底，避免渲染期整页崩。
  // 正常路径下 subagent.message.completed 后 tool_calls 已 dense，此 `tc &&` 仅防 in-flight 流式窗口的稀疏数组。
  return ((m as { tool_calls?: RawToolCall[] }).tool_calls ?? []).filter((tc) => tc && !isHiddenTool(tc.name))
}
function outputKind(m: Message): string | undefined {
  const k = (m.additional_kwargs as Record<string, unknown> | undefined)?.limen_output_kind
  return typeof k === "string" ? k : undefined
}
function cleanText(m: Message): string {
  return extractTextFromMessage(m)
    .replace(/<think>[\s\S]*?<\/think>/g, "")
    .replace(/<redacted_thinking>[\s\S]*?<\/redacted_thinking>/g, "")
    .trim()
}

interface RawUsage {
  input_tokens?: number
  output_tokens?: number
  input_token_details?: { cache_read?: number; cache_creation?: number }
}

function usageMetadataOf(m: Message): RawUsage | undefined {
  return (m as { usage_metadata?: RawUsage }).usage_metadata
}
function modelNameOf(m: Message): string | undefined {
  return (m as { response_metadata?: { model_name?: string } }).response_metadata?.model_name
}

/** 把 LangChain usage_metadata 解析成 LoopUsage；input_tokens 已含 cacheRead+cacheCreation。 */
function toLoopUsage(
  usage: RawUsage | undefined,
  loopIndex: number,
  kind: LoopUsage["kind"],
  model?: string,
): LoopUsage | undefined {
  if (!usage) return undefined
  const input = usage.input_tokens ?? 0
  const output = usage.output_tokens ?? 0
  const cacheRead = usage.input_token_details?.cache_read ?? 0
  const cacheCreation = usage.input_token_details?.cache_creation ?? 0
  const newInput = Math.max(0, input - cacheRead - cacheCreation)
  return { loopIndex, kind, input, output, cacheRead, cacheCreation, newInput, ...(model ? { model } : {}) }
}

/** 主链路 loops + subagent 小计 → 整轮 total 与 cacheRate；无任何用量返回 undefined。 */
function buildTokens(loops: LoopUsage[], subagentUsages: LoopUsage[]): TurnTokens | undefined {
  const all = [...loops, ...subagentUsages]
  if (all.length === 0) return undefined
  const total = all.reduce(
    (acc, u) => ({
      input: acc.input + u.input,
      output: acc.output + u.output,
      cacheRead: acc.cacheRead + u.cacheRead,
      cacheCreation: acc.cacheCreation + u.cacheCreation,
      newInput: acc.newInput + u.newInput,
    }),
    { input: 0, output: 0, cacheRead: 0, cacheCreation: 0, newInput: 0 },
  )
  const cacheRate = total.input > 0 ? total.cacheRead / total.input : 0
  return { loops, total, cacheRate }
}

function toolInfoFor(
  callId: string | undefined,
  toolMsgs: Message[],
): {
  result?: ToolResult
  interruptData?: { type: string; user_response: unknown; [k: string]: unknown }
  subagentUsageRaw?: RawUsage
  subagentRef?: SubagentRef
} {
  if (!callId) return {}
  for (const m of toolMsgs) {
    const tm = m as {
      tool_call_id?: string
      content: unknown
      status?: string
      additional_kwargs?: Record<string, unknown>
    }
    if (tm.tool_call_id === callId) {
      const content = typeof tm.content === "string" ? tm.content : JSON.stringify(tm.content)
      const result: ToolResult = { id: callId, content, status: tm.status === "error" ? "error" : "success" }
      const raw = tm.additional_kwargs?.interrupt_data as Record<string, unknown> | undefined
      const interruptData =
        raw && typeof raw === "object" && "type" in raw
          ? (raw as { type: string; user_response: unknown })
          : undefined
      const subagentUsageRaw = tm.additional_kwargs?.limen_subagent_usage as RawUsage | undefined
      const subagentRef = tm.additional_kwargs?.limen_subagent_ref as SubagentRef | undefined
      return { result, interruptData, subagentUsageRaw, subagentRef }
    }
  }
  return {}
}

/** plan_create/plan_update 工具结果是 envelope JSON，data 即完整 plan 快照；解析失败返回 undefined。 */
function parsePlanSnapshot(result?: ToolResult): Plan | undefined {
  if (!result || result.status === "error") return undefined
  try {
    const env = JSON.parse(result.content) as { code?: string; data?: Plan }
    if (env?.code !== "0" || !Array.isArray(env.data?.items)) return undefined
    return env.data
  } catch {
    return undefined
  }
}

function buildMeta(human: Message, aiMsgs: Message[], tokens: TurnTokens | undefined): TurnMeta {
  const meta: TurnMeta = {}
  // trace-id 持久化在 human 消息 additional_kwargs，刷新后仍可读回。
  const persistedTrace = (human.additional_kwargs as Record<string, unknown> | undefined)?.x_gate_trace_id
  if (typeof persistedTrace === "string" && persistedTrace) meta.traceId = persistedTrace
  for (const m of [...aiMsgs].reverse()) {
    const model = modelNameOf(m)
    if (model && meta.model === undefined) meta.model = model
  }
  if (tokens) meta.tokens = tokens
  return meta
}

/** 首条用户消息之前的 AI 正文独立展示，不属于任何用户轮次。 */
export function buildLeadingAiMessages(messages: Message[]): { id?: string; text: string }[] {
  const leading: { id?: string; text: string }[] = []
  for (const message of messages) {
    if (message.type === "human") break
    if (message.type !== "ai") continue
    const text = cleanText(message)
    if (text) leading.push({ id: message.id, text })
  }
  return leading
}

/**
 * 按 human 消息引用缓存已组装的 Turn：human 与 body 消息引用都没变时复用，
 * 流式期间只有正在增长的最后一轮会重新组装。
 */
const turnCache = new WeakMap<Message, { body: Message[]; turn: Turn }>()

function sameRefs(a: Message[], b: Message[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false
  return true
}

function assembleCached(cur: { human: Message; body: Message[] }): Turn {
  const hit = turnCache.get(cur.human)
  if (hit && sameRefs(hit.body, cur.body)) return hit.turn
  const turn = assemble(cur)
  turnCache.set(cur.human, { body: cur.body, turn })
  return turn
}

export function buildTurns(messages: Message[]): Turn[] {
  const turns: Turn[] = []
  let cur: { human: Message; body: Message[] } | null = null
  for (const m of messages) {
    if (m.type === "human") {
      if (cur) turns.push(assembleCached(cur))
      cur = { human: m, body: [] }
    } else if (cur && (m.type === "ai" || m.type === "tool")) {
      cur.body.push(m)
    }
  }
  if (cur) turns.push(assembleCached(cur))
  // plan 是 thread 级单例：全局只在最后一个含 plan 的 turn 渲染计划卡，清掉更早轮的快照避免重复。
  // 缓存的 Turn 不可变，这里用拷贝清除。
  let lastPlanIdx = -1
  turns.forEach((t, i) => { if (t.plan) lastPlanIdx = i })
  return turns.map((t, i) => (t.plan && i !== lastPlanIdx ? { ...t, plan: undefined } : t))
}

function assemble(raw: { human: Message; body: Message[] }): Turn {
  const aiMsgs = raw.body.filter((m) => m.type === "ai")
  const toolMsgs = raw.body.filter((m) => m.type === "tool")

  let terminalMsg: Message | null = null
  for (let i = raw.body.length - 1; i >= 0; i--) {
    const m = raw.body[i]
    if (!m || m.type !== "ai") continue
    if (toolCalls(m).length > 0) break
    if (cleanText(m)) { terminalMsg = m; break }
  }

  const steps: TurnStep[] = []
  const terminal: TerminalBlock[] = []
  const loops: LoopUsage[] = []
  const subagentUsages: LoopUsage[] = []
  let latestPlan: Plan | undefined
  let loopIndex = -1

  for (const m of raw.body) {
    if (m.type !== "ai") continue
    // 每条 AIMessage = 一轮 loop（即使无文本/工具，也占一个序号）。
    loopIndex += 1
    const loopUsage = toLoopUsage(usageMetadataOf(m), loopIndex, "main", modelNameOf(m))
    if (loopUsage) loops.push(loopUsage)

    if (hasReasoning(m)) {
      const r = extractReasoningContent(m)
      if (r) steps.push({ kind: "thinking", text: r, loopIndex })
    }
    const text = cleanText(m)
    if (text) {
      const isTerminalText = m === terminalMsg
      if (isTerminalText) {
        terminal.push({ kind: "text", text, loopIndex })
      } else {
        steps.push({
          kind: "narration",
          text,
          collapsible: isNarration({ isTerminalText: false, betweenProcess: true, outputKind: outputKind(m), text }),
          loopIndex,
        })
      }
    }
    for (const tc of toolCalls(m)) {
      const { result, interruptData, subagentUsageRaw, subagentRef } = toolInfoFor(tc.id, toolMsgs)
      if (tc.name === "widget_show") {
        terminal.push({ kind: "widget", widgetCode: (tc.args?.widget_code as string) ?? "", loopIndex })
      } else if (isTerminalTool(tc.name)) {
        terminal.push({ kind: "artifact", toolCall: tc, result, loopIndex })
      } else {
        // plan 工具仍作为普通 step 保留（debug 模式无损展示原始调用）；
        // 同时解析其结果里的 plan 快照，turn 内最后一次即该轮最新计划。
        if (isPlanTool(tc.name)) {
          const snapshot = parsePlanSnapshot(result)
          if (snapshot) latestPlan = snapshot
        }
        const subagentUsage = toLoopUsage(subagentUsageRaw, loopIndex, "subagent")
        if (subagentUsage) subagentUsages.push(subagentUsage)
        steps.push({ kind: "tool", toolCall: tc, result, interruptData, loopIndex, ...(subagentUsage ? { subagentUsage } : {}), ...(subagentRef ? { subagentRef } : {}) })
      }
    }
  }

  return {
    id: raw.human.id,
    human: raw.human,
    steps,
    terminal,
    plan: latestPlan,
    meta: buildMeta(raw.human, aiMsgs, buildTokens(loops, subagentUsages)),
    status: "done",
  }
}
