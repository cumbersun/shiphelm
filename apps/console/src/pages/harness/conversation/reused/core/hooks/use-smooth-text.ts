import { useEffect, useRef, useState } from "react"

/** 每帧至少推进的字符数。 */
const MIN_STEP = 2
/** 每帧消化积压的比例：积压越多推进越快，保证不会越落越远。 */
const CATCH_UP_RATIO = 0.12

/**
 * 流式文字平滑显示：token 成批到达时，按帧逐步推进可见前缀，而不是整批一次出现。
 * enabled=false（流式结束、历史消息）时立刻返回全文；文本不是上次的延续时从头重置。
 */
export function useSmoothText(text: string, enabled: boolean): string {
  const [shown, setShown] = useState(enabled ? 0 : text.length)
  const targetRef = useRef(text)
  targetRef.current = text

  useEffect(() => {
    if (!enabled) return
    let raf = 0
    const tick = () => {
      setShown((cur) => {
        const target = targetRef.current
        if (cur >= target.length) return target.length
        const backlog = target.length - cur
        let next = cur + Math.max(MIN_STEP, Math.ceil(backlog * CATCH_UP_RATIO))
        if (next >= target.length) return target.length
        // 不在代理对中间截断
        const code = target.charCodeAt(next)
        if (code >= 0xdc00 && code <= 0xdfff) next += 1
        return next
      })
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [enabled])

  if (!enabled) return text
  return text.slice(0, Math.min(shown, text.length))
}
