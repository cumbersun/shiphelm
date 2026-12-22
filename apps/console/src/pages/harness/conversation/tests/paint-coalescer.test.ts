import { describe, expect, it } from "vitest"

import { createPaintCoalescer } from "../reused/core/utils/paint-coalescer"

describe("createPaintCoalescer", () => {
  it("多次 push 在一次 flush 前只绘制最后一次值", () => {
    const queued: Array<() => void> = []
    const coalescer = createPaintCoalescer<string>((flush) => {
      queued.push(flush)
      return () => {}
    })
    const paints: string[] = []
    coalescer.subscribe(() => {
      paints.push(coalescer.getSnapshot() ?? "")
    })

    coalescer.push("a")
    coalescer.push("b")
    coalescer.push("c")
    expect(paints).toEqual([])
    expect(queued).toHaveLength(1)

    queued[0]!()
    expect(paints).toEqual(["c"])
    expect(coalescer.getSnapshot()).toBe("c")
  })

  it("flush 之后再 push 会重新预约一次绘制", () => {
    const queued: Array<() => void> = []
    const coalescer = createPaintCoalescer<number>((flush) => {
      queued.push(flush)
      return () => {}
    })

    coalescer.push(1)
    queued[0]!()
    expect(coalescer.getSnapshot()).toBe(1)

    coalescer.push(2)
    expect(queued).toHaveLength(2)
    queued[1]!()
    expect(coalescer.getSnapshot()).toBe(2)
  })

  it("reset 清空已绘制快照，随后 getSnapshot 为空", () => {
    const queued: Array<() => void> = []
    const coalescer = createPaintCoalescer<string>((flush) => {
      queued.push(flush)
      return () => {}
    })
    coalescer.push("a")
    queued[0]!()
    expect(coalescer.getSnapshot()).toBe("a")
    coalescer.reset()
    expect(coalescer.getSnapshot()).toBeUndefined()
  })

  it("dispose 取消尚未执行的绘制", () => {
    let cancelled = false
    const coalescer = createPaintCoalescer<string>((flush) => {
      void flush
      return () => {
        cancelled = true
      }
    })
    coalescer.push("x")
    coalescer.dispose()
    expect(cancelled).toBe(true)
  })
})
