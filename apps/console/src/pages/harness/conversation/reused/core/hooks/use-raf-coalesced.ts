import { useEffect, useMemo, useSyncExternalStore } from "react"

import { createPaintCoalescer } from "@/pages/harness/conversation/reused/core/utils/paint-coalescer"

function scheduleRaf(flush: () => void) {
  const id = requestAnimationFrame(flush)
  return () => cancelAnimationFrame(id)
}

/**
 * 流式时把高频 value 收成每帧最多一次绘制；enabled=false 时立刻返回最新 value。
 */
export function useRafCoalesced<T>(value: T, enabled: boolean, resetKey?: unknown): T {
  const coalescer = useMemo(() => createPaintCoalescer<T>(scheduleRaf), [])
  useEffect(() => () => coalescer.dispose(), [coalescer])

  useEffect(() => {
    coalescer.reset()
  }, [coalescer, resetKey])

  useEffect(() => {
    if (!enabled) {
      coalescer.reset()
      return
    }
    coalescer.push(value)
  }, [coalescer, enabled, value])

  const painted = useSyncExternalStore(
    coalescer.subscribe,
    coalescer.getSnapshot,
    coalescer.getSnapshot,
  )
  if (!enabled) return value
  return painted ?? value
}
