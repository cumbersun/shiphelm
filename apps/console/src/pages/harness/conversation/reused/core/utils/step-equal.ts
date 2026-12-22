import type { TurnStep } from "@/pages/harness/conversation/reused/core/types/turn"

function shallowEqual(a: unknown, b: unknown): boolean {
  if (a === b) return true
  if (!a || !b || typeof a !== "object" || typeof b !== "object") return false
  const ka = Object.keys(a)
  if (ka.length !== Object.keys(b).length) return false
  for (const k of ka) {
    if ((a as Record<string, unknown>)[k] !== (b as Record<string, unknown>)[k]) return false
  }
  return true
}

/**
 * 判断两个 TurnStep 内容是否一致。
 * 流式期间末轮每帧重新组装，step 对象引用总是新的，但未变化的步骤内容相同，
 * 用它给行组件的 memo 做比较，避免整段时间线随正文增长重渲染。
 */
export function sameStep(a: TurnStep, b: TurnStep): boolean {
  if (a === b) return true
  if (a.kind !== b.kind || a.loopIndex !== b.loopIndex) return false
  if (a.kind === "tool" && b.kind === "tool") {
    return (
      shallowEqual(a.toolCall, b.toolCall) &&
      shallowEqual(a.result, b.result) &&
      shallowEqual(a.interruptData, b.interruptData) &&
      shallowEqual(a.subagentUsage, b.subagentUsage) &&
      shallowEqual(a.subagentRef, b.subagentRef) &&
      a.durationMs === b.durationMs
    )
  }
  if (a.kind === "biz" && b.kind === "biz") {
    return a.eventType === b.eventType && shallowEqual(a.data, b.data)
  }
  if (a.kind === "narration" && b.kind === "narration") {
    return a.text === b.text && a.collapsible === b.collapsible
  }
  if (a.kind === "thinking" && b.kind === "thinking") return a.text === b.text
  return false
}
