/**
 * 跟随滚动到底部 hook —— 聊天流式输出的"粘底"行为。
 *
 * 行为：
 * - 用户停在底部（距底 < 阈值）时，内容增长自动 instant 跟随追加；
 * - 用户主动上滚后，追加照常但视图不被拽回，atBottom 置 false；
 * - 调用 scrollToBottom() 平滑滚回底部，到底后由 scroll 事件自然恢复跟随。
 *
 * 通过监听 viewport 的 scroll 事件 + ResizeObserver 监听内容高度变化实现，
 * 不依赖消息数组结构，对任意触发重渲染/高度变化都鲁棒。基于"距底距离"判断
 * 是否在底部，天然区分"程序自动滚到底"（距底≈0，仍跟随）与"用户手动上滚"
 * （距底变大，停止跟随），无需标志位 hack。
 */

import { useCallback, useEffect, useRef, useState, type RefObject } from "react"

/** 距底部小于此像素值时视为"在底部" */
const BOTTOM_THRESHOLD = 60

interface UseStickToBottomResult {
  /** 当前视图是否贴在底部（决定是否自动跟随、是否显示"跳到底部"按钮） */
  atBottom: boolean
  /** 平滑滚回底部 */
  scrollToBottom: () => void
}

export function useStickToBottom(
  viewportRef: RefObject<HTMLDivElement | null>,
): UseStickToBottomResult {
  const [atBottom, setAtBottom] = useState(true)
  // 镜像 atBottom 供 ResizeObserver 回调读取最新值，避免闭包陈旧
  const atBottomRef = useRef(true)

  // 监听用户滚动，更新 atBottom
  useEffect(() => {
    const el = viewportRef.current
    if (!el) return
    const onScroll = () => {
      const distance = el.scrollHeight - el.scrollTop - el.clientHeight
      const next = distance <= BOTTOM_THRESHOLD
      atBottomRef.current = next
      setAtBottom(next)
    }
    el.addEventListener("scroll", onScroll, { passive: true })
    onScroll() // 初始同步一次
    return () => el.removeEventListener("scroll", onScroll)
  }, [viewportRef])

  // 内容高度变化时，若仍在底部则 instant 跟随追加
  useEffect(() => {
    const el = viewportRef.current
    if (!el) return
    // radix Viewport 内部会包一层 wrapper 容纳 children，其高度随内容增长；
    // 观察它而非 viewport 自身（viewport 高度固定，不会因内容增长而变）。
    const content = el.firstElementChild
    if (!content) return
    const observer = new ResizeObserver(() => {
      if (atBottomRef.current) {
        el.scrollTop = el.scrollHeight
      }
    })
    observer.observe(content)
    return () => observer.disconnect()
  }, [viewportRef])

  const scrollToBottom = useCallback(() => {
    const el = viewportRef.current
    if (!el) return
    // 不在此处手动改 atBottom，交给 scroll 事件在动画推进中自然驱动，
    // 避免动画刚开始就隐藏按钮、随后又被重新算出 false 导致闪烁。
    el.scrollTo({ top: el.scrollHeight, behavior: "smooth" })
  }, [viewportRef])

  return { atBottom, scrollToBottom }
}
