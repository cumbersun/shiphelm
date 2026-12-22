export type SchedulePaint = (flush: () => void) => () => void

/**
 * 把高频 push 收成一次绘制：同一帧内多次 push 只预约一次 schedule，
 * flush 时取最新值通知订阅者。
 */
export function createPaintCoalescer<T>(schedule: SchedulePaint) {
  let latest: T | undefined
  let painted: T | undefined
  let scheduled = false
  let cancel: (() => void) | undefined
  const listeners = new Set<() => void>()

  function flush() {
    scheduled = false
    cancel = undefined
    painted = latest
    for (const listener of listeners) listener()
  }

  return {
    push(value: T) {
      latest = value
      if (scheduled) return
      scheduled = true
      cancel = schedule(flush)
    },
    getSnapshot(): T | undefined {
      return painted
    },
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
    dispose() {
      cancel?.()
      cancel = undefined
      scheduled = false
    },
    reset() {
      cancel?.()
      cancel = undefined
      scheduled = false
      latest = undefined
      painted = undefined
      for (const listener of listeners) listener()
    },
  }
}
