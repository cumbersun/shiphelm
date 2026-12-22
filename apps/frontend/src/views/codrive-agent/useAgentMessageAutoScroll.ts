import { useCallback, useLayoutEffect, useRef } from 'react';
import {
    isAgentMessageListNearBottom,
    restoreAgentScrollTopAfterPrepend,
} from './agentMessageAutoScroll';

/**
 * 对话列表的底部锚定控制器。
 * 观察列表内容和可视区域尺寸，因此 chips、确认区、输入框或 Thinking 展开造成的
 * 高度变化也会触发校正；用户主动向上阅读后则停止追随。
 *
 * T90：`pinnedRef` 是纯 ref、不受 React 状态更新驱动——floating/docked 共用同一份
 * useSharedLimenThreadStream（见 LimenThreadStreamContext 顶部注释），组件实例本身
 * 不会因为切换会话而重新挂载，`pinnedRef` 也就不会自动复位。如果用户在上一个会话里
 * 往上翻阅过（pinnedRef 已经是 false），新开一个会话或切到历史里的另一个会话时会
 * 继承这个"未贴底"状态，历史/新消息加载进来后不会自动追底，必须手动滚一下。
 * 用 resetKey（调用方传 threadId）标识"这是不是同一个会话"，变化时强制复位贴底并
 * 立即追到底部一次。
 */
export function useAgentMessageAutoScroll(running: boolean, resetKey?: string | null, historyReady = true) {
    const viewportRef = useRef<HTMLDivElement>(null);
    const contentRef = useRef<HTMLDivElement>(null);
    const pinnedRef = useRef(true);
    const previousRunningRef = useRef(false);
    const lastPositionedKeyRef = useRef<{ key: typeof resetKey }>();
    const frameRef = useRef<number | null>(null);

    const scrollToBottom = useCallback((force = false) => {
        const viewport = viewportRef.current;
        if (!viewport || (!force && !pinnedRef.current)) return;
        if (frameRef.current !== null) window.cancelAnimationFrame(frameRef.current);
        if (force) {
            frameRef.current = null;
            viewport.scrollTop = viewport.scrollHeight;
            pinnedRef.current = true;
            return;
        }
        frameRef.current = window.requestAnimationFrame(() => {
            frameRef.current = null;
            const current = viewportRef.current;
            if (!current || !pinnedRef.current) return;
            current.scrollTop = current.scrollHeight;
            pinnedRef.current = true;
        });
    }, []);

    useLayoutEffect(() => {
        const previous = lastPositionedKeyRef.current;
        const needsInitialPosition = historyReady && (previous === undefined || previous.key !== resetKey);
        if (!historyReady) lastPositionedKeyRef.current = undefined;
        else if (needsInitialPosition) lastPositionedKeyRef.current = { key: resetKey };
        const runStarted = running && !previousRunningRef.current;
        previousRunningRef.current = running;
        // 会话 ID 可能先恢复。等首批消息进入 DOM 后再同步定位，以免定位到空列表。
        scrollToBottom(needsInitialPosition || runStarted);
    }, [historyReady, resetKey, running, scrollToBottom]);

    useLayoutEffect(() => {
        const viewport = viewportRef.current;
        const content = contentRef.current;
        if (!viewport || !content || typeof ResizeObserver === 'undefined') return;

        const observer = new ResizeObserver(() => scrollToBottom());
        observer.observe(viewport);
        observer.observe(content);
        return () => observer.disconnect();
    }, [scrollToBottom]);

    useLayoutEffect(() => () => {
        if (frameRef.current !== null) window.cancelAnimationFrame(frameRef.current);
    }, []);

    const onScroll = useCallback(() => {
        const viewport = viewportRef.current;
        if (viewport) pinnedRef.current = isAgentMessageListNearBottom(viewport);
    }, []);

    const capturePrependAnchor = useCallback(() => {
        const viewport = viewportRef.current;
        if (!viewport) return null;
        pinnedRef.current = false;
        return {
            scrollHeight: viewport.scrollHeight,
            scrollTop: viewport.scrollTop,
        };
    }, []);

    const restorePrependAnchor = useCallback(
        (
            anchor: { scrollHeight: number; scrollTop: number } | null,
        ) => {
            const viewport = viewportRef.current;
            if (!viewport || !anchor) return;
            viewport.scrollTop = restoreAgentScrollTopAfterPrepend({
                previousScrollHeight: anchor.scrollHeight,
                previousScrollTop: anchor.scrollTop,
                nextScrollHeight: viewport.scrollHeight,
            });
            pinnedRef.current = isAgentMessageListNearBottom(viewport);
        },
        [],
    );

    return {
        viewportRef,
        contentRef,
        onScroll,
        scrollToBottom,
        capturePrependAnchor,
        restorePrependAnchor,
    };
}
