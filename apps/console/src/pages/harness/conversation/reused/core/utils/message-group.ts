/**
 * 消息文本/推理内容提取工具 — 供 turn 渲染路径（build-turns）与 human 气泡复用。
 */

import type { Message } from "@/pages/harness/conversation/reused/core/types/thread"

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

const CTX_REFERENCE_RE = /^<ctx:reference>[\s\S]*<\/ctx:reference>$/

/** 从消息中提取纯文本内容，过滤 <ctx:reference> block */
export function extractTextFromMessage(message: Message): string {
  if (typeof message.content === "string") {
    return message.content.trim()
  }
  if (Array.isArray(message.content)) {
    const hasRef = !!(message.additional_kwargs as Record<string, unknown> | undefined)?.reference_content
    return message.content
      .filter((block) => {
        if (!hasRef) return true
        if (block.type === "text" && CTX_REFERENCE_RE.test(block.text?.trim() ?? "")) return false
        return true
      })
      .map((block) => (block.type === "text" ? block.text : ""))
      .join("\n")
      .trim()
  }
  return ""
}

/** content[] 中是否含推理块：thinking、reasoning_content 或 Responses / LangChain v1 的 reasoning。
 * 流式初期片段可能仍为空，只要块存在即 true，便于 Thinking 占位。
 */
function hasReasoningBlocksInContent(message: Message): boolean {
  if (message.type !== "ai" || !Array.isArray(message.content)) return false
  return message.content.some((b) => {
    if (typeof b !== "object" || b === null) return false
    const t = (b as { type?: string }).type
    return t === "thinking" || t === "reasoning_content" || t === "reasoning"
  })
}

/** reasoning_content 块内 delta：`reasoning_content.text`（勿对每段 trim，避免流式碎片间空格被吃掉） */
function _reasoningBlockDeltaText(block: Record<string, unknown>): string {
  const inner =
    (block.reasoning_content as Record<string, unknown> | undefined) ??
    (block.reasoningContent as Record<string, unknown> | undefined)
  if (!inner || typeof inner !== "object") return ""
  const raw = inner.text
  return typeof raw === "string" ? raw : ""
}

/** SDK 已按 index 合并流式片段；这里只读取可展示文本，并保留不同摘要段落的边界。 */
function _responsesReasoningText(value: unknown): string {
  if (!value || typeof value !== "object" || Array.isArray(value)) return ""
  const block = value as Record<string, unknown>
  // LangChain output_version=v1 的跨厂商标准格式。
  if (typeof block.reasoning === "string") return block.reasoning
  // Responses 默认输出格式；不展示 id / encrypted_content 等内部状态。
  if (!Array.isArray(block.summary)) return ""
  return block.summary
    .filter((part): part is { type: "summary_text"; text: string } =>
      part !== null && typeof part === "object" && part.type === "summary_text" && typeof part.text === "string",
    )
    .map((part) => part.text)
    .filter((text) => text.length > 0)
    .join("\n\n")
}

/** 消息是否包含推理内容（content 块 / additional_kwargs / 内联标签） */
export function hasReasoning(message: Message): boolean {
  if (message.type !== "ai") return false

  if (hasReasoningBlocksInContent(message)) return true

  if (message.additional_kwargs) {
    const rc = (message.additional_kwargs as Record<string, unknown>).reasoning_content
    if (typeof rc === "string" && rc.trim().length > 0) return true
    if (rc && typeof rc === "object" && !Array.isArray(rc)) {
      const t = (rc as { text?: unknown }).text
      if (typeof t === "string" && t.trim().length > 0) return true
    }
    if (_responsesReasoningText(message.additional_kwargs.reasoning).trim()) return true
  }

  if (typeof message.content === "string") {
    return (
      /<think>[\s\S]*?<\/think>/.test(message.content) ||
      /<redacted_thinking>[\s\S]*?<\/redacted_thinking>/.test(message.content)
    )
  }

  return false
}

/** 从 SDK 消息提取推理文本；thinking 片段直接拼接，Responses 摘要条目按段落分隔。 */
function extractReasoningFromContentBlocks(message: Message): string | null {
  if (message.type !== "ai" || !Array.isArray(message.content)) return null
  const parts: string[] = []
  let previousType: unknown
  for (const block of message.content) {
    if (typeof block !== "object" || block === null) continue
    const b = block as Record<string, unknown>
    const typ = b.type
    let text = ""
    if (typ === "thinking") {
      // ChatAnthropic / multimodal：{ type, thinking: "片段", index }
      if (typeof b.thinking === "string" && b.thinking.length > 0) {
        text = b.thinking
      } else if (typeof b.text === "string" && b.text.trim()) {
        text = b.text.trim()
      }
    } else if (typ === "reasoning_content") {
      text = _reasoningBlockDeltaText(b)
    } else if (typ === "reasoning") {
      text = _responsesReasoningText(b)
    }
    if (text.length > 0) {
      if (parts.length > 0 && (typ === "reasoning" || previousType === "reasoning")) parts.push("\n\n")
      parts.push(text)
      previousType = typ
    }
  }
  if (parts.length === 0) return null
  const joined = parts.join("")
  const trimmed = joined.trim()
  return trimmed.length > 0 ? trimmed : null
}

function _extractInlineThinkString(content: string): string | null {
  const parts: string[] = []
  const reThink = /<think>\s*([\s\S]*?)\s*<\/think>/g
  const reRedacted = /<redacted_thinking>\s*([\s\S]*?)\s*<\/redacted_thinking>/g
  let m: RegExpExecArray | null
  while ((m = reThink.exec(content)) !== null) {
    if (m[1]?.trim()) parts.push(m[1].trim())
  }
  while ((m = reRedacted.exec(content)) !== null) {
    if (m[1]?.trim()) parts.push(m[1].trim())
  }
  return parts.length > 0 ? parts.join("\n\n") : null
}

/** 提取推理内容（优先 content 数组块，再 additional_kwargs，再内联标签） */
export function extractReasoningContent(message: Message): string | null {
  if (message.type !== "ai") return null

  const fromBlocks = extractReasoningFromContentBlocks(message)
  if (fromBlocks) return fromBlocks

  if (message.additional_kwargs) {
    const rc = (message.additional_kwargs as Record<string, unknown>)
      .reasoning_content
    if (typeof rc === "string" && rc.trim()) return rc
    if (rc && typeof rc === "object" && !Array.isArray(rc)) {
      const t = (rc as { text?: unknown }).text
      if (typeof t === "string" && t.trim()) return t
    }
    // output_version=v0 的 Responses 历史消息。
    const reasoning = _responsesReasoningText(message.additional_kwargs.reasoning).trim()
    if (reasoning) return reasoning
  }

  if (typeof message.content === "string") {
    return _extractInlineThinkString(message.content)
  }

  return null
}
