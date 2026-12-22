import { useLayoutEffect, useRef, useState } from 'react';
import { readConversationMemory, writeConversationMemory } from './conversationMemory';

type ReadingPosition = { atBottom: boolean; anchor?: string; offset: number; top: number; activity: string };
const nearBottom = (node: HTMLElement) => node.scrollHeight - node.scrollTop - node.clientHeight < 80;
const fitsViewport = (node: HTMLElement) => node.clientHeight > 0 && node.scrollHeight <= node.clientHeight + 1;
const anchors = (node: HTMLElement) => Array.from(node.querySelectorAll<HTMLElement>('[data-reading-anchor]'));

export function useConversationReading(key: string | undefined, selection: string, ready: boolean, activity: string, pagination?: { hasOlder?: boolean; loading?: boolean; error?: boolean; load: () => void }) {
    const scrollRef = useRef<HTMLDivElement>(null);
    const streamRef = useRef<HTMLDivElement>(null);
    const cache = useRef(new Map<string, ReadingPosition>());
    const following = useRef(true);
    const navigationFrame = useRef<number>();
    const resizeFrame = useRef<number>();
    const programmedTop = useRef<number>();
    const userScroll = useRef(false);
    const capturedHeight = useRef(0);
    const restored = useRef(false);
    const position = useRef<ReadingPosition>();
    const pendingSave = useRef<{ key: string | undefined; value: ReadingPosition }>();
    const saveTimer = useRef<ReturnType<typeof setTimeout>>();
    const seenActivity = useRef('');
    const [away, setAway] = useState(false);
    const [unread, setUnread] = useState(false);
    const currentActivity = useRef(activity);
    currentActivity.current = activity;
    const flush = () => {
        if (saveTimer.current) clearTimeout(saveTimer.current);
        saveTimer.current = undefined;
        if (pendingSave.current) writeConversationMemory(pendingSave.current.key, pendingSave.current.value);
        pendingSave.current = undefined;
    };
    const capture = () => {
        const node = scrollRef.current;
        if (!node || !restored.current) return;
        const top = node.getBoundingClientRect().top;
        // Prefer process-level anchors over their enclosing turn: a collapsed
        // group above the reader must not shift the paragraph they are reading.
        const anchor = following.current ? undefined : anchors(node).find((item) => !item.querySelector('[data-reading-anchor]') && !item.closest('[hidden]') && item.getBoundingClientRect().bottom > top);
        const next = { atBottom: following.current, anchor: anchor?.dataset.readingAnchor, offset: anchor ? anchor.getBoundingClientRect().top - top : 0, top: node.scrollTop, activity: seenActivity.current };
        capturedHeight.current = node.scrollHeight;
        position.current = next;
        cache.current.set(selection, next);
        pendingSave.current = { key, value: next };
        if (!saveTimer.current) saveTimer.current = setTimeout(flush, 200);
    };
    const findAnchor = (node: HTMLElement, saved: ReadingPosition) => {
        const items = anchors(node);
        return items.find((item) => item.dataset.readingAnchor === saved.anchor)
            ?? items.find((item) => item.dataset.readingAnchor === `${saved.anchor?.split(':')[0]}:run`);
    };
    const updateLatestVisibility = () => {
        const node = scrollRef.current;
        if (!node || following.current || fitsViewport(node)) { setAway(false); return; }
        // Measure the whole last turn (including generated files), not a nested
        // paragraph or the scroll area's trailing padding. Visibility does not
        // resume following: an upward gesture still pauses streaming scroll.
        const turns = anchors(node).filter((item) => !item.closest('[hidden]') && !item.parentElement?.closest('[data-reading-anchor]'));
        const latest = turns[turns.length - 1];
        if (!latest) { setAway(!nearBottom(node)); return; }
        const viewport = node.getBoundingClientRect();
        const end = latest.getBoundingClientRect().bottom;
        const top = viewport.top + node.clientTop;
        setAway(end < top - 2 || end > top + node.clientHeight + 2);
    };
    const align = () => {
        const node = scrollRef.current;
        if (!node || navigationFrame.current !== undefined) return;
        if (fitsViewport(node)) {
            following.current = true;
            seenActivity.current = currentActivity.current;
            setUnread(false);
        }
        if (following.current) node.scrollTop = node.scrollHeight;
        else if (position.current) {
            const saved = position.current;
            const anchor = findAnchor(node, saved);
            node.scrollTop = anchor ? node.scrollTop + anchor.getBoundingClientRect().top - node.getBoundingClientRect().top - saved.offset : saved.top;
        }
        programmedTop.current = node.scrollTop;
        updateLatestVisibility();
    };
    useLayoutEffect(() => {
        if (navigationFrame.current !== undefined) cancelAnimationFrame(navigationFrame.current);
        navigationFrame.current = undefined;
        if (resizeFrame.current !== undefined) cancelAnimationFrame(resizeFrame.current);
        resizeFrame.current = undefined; programmedTop.current = undefined; userScroll.current = false;
        const saved = cache.current.get(selection) ?? readConversationMemory<ReadingPosition>(key);
        position.current = saved && typeof saved.atBottom === 'boolean' && Number.isFinite(saved.top) && Number.isFinite(saved.offset) ? saved : undefined;
        following.current = position.current?.atBottom ?? true;
        seenActivity.current = position.current?.activity ?? '';
        restored.current = false;
        setAway(false); setUnread(false);
        return () => {
            if (navigationFrame.current !== undefined) cancelAnimationFrame(navigationFrame.current);
            navigationFrame.current = undefined;
            if (resizeFrame.current !== undefined) cancelAnimationFrame(resizeFrame.current);
            resizeFrame.current = undefined;
            flush();
        };
    }, [key, selection]);
    useLayoutEffect(() => {
        if (!ready) return;
        if (!restored.current) {
            const node = scrollRef.current;
            const saved = position.current;
            if (node && saved?.anchor && !saved.atBottom && !findAnchor(node, saved) && pagination?.hasOlder) {
                if (!pagination.loading && !pagination.error) pagination.load();
                return;
            }
            restored.current = true;
            if (!seenActivity.current) seenActivity.current = activity;
        }
        if (following.current) { seenActivity.current = activity; setUnread(false); }
        else if (seenActivity.current !== activity) setUnread(true);
        if (resizeFrame.current !== undefined) cancelAnimationFrame(resizeFrame.current);
        resizeFrame.current = undefined;
        align();
        if (navigationFrame.current === undefined) capture();
    }, [key, selection, ready, activity, pagination?.hasOlder, pagination?.loading, pagination?.error]);
    useLayoutEffect(() => {
        const node = scrollRef.current;
        const stream = streamRef.current;
        if (!node || !stream || !ready) return;
        // Images, expanded tool output and panel resizing can change height after render.
        const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(() => {
            if (!restored.current || navigationFrame.current !== undefined || resizeFrame.current !== undefined) return;
            resizeFrame.current = requestAnimationFrame(() => {
                resizeFrame.current = undefined;
                if (navigationFrame.current === undefined) { align(); capture(); }
            });
        });
        observer?.observe(node); observer?.observe(stream);
        const interrupt = (event: Event) => {
            if (fitsViewport(node)) return;
            // Clicking reply text or a disclosure is not a scroll gesture.
            // Only pointer interaction with the scroll container itself can
            // represent dragging its scrollbar.
            if (event.type === 'pointerdown' && event.target !== node) return;
            if (event instanceof KeyboardEvent && !['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(event.key)) return;
            userScroll.current = true;
            const readingUp = (event instanceof WheelEvent && event.deltaY < 0)
                || (event instanceof KeyboardEvent && ['ArrowUp', 'PageUp', 'Home'].includes(event.key))
                || event.type === 'touchstart';
            if (readingUp) {
                following.current = false; programmedTop.current = undefined;
                if (resizeFrame.current !== undefined) cancelAnimationFrame(resizeFrame.current);
                resizeFrame.current = undefined; capture();
            }
            if (navigationFrame.current === undefined) return;
            cancelAnimationFrame(navigationFrame.current); navigationFrame.current = undefined;
            following.current = !readingUp && nearBottom(node); updateLatestVisibility(); capture();
        };
        node.addEventListener('wheel', interrupt, { passive: true });
        node.addEventListener('touchstart', interrupt, { passive: true });
        node.addEventListener('pointerdown', interrupt);
        node.addEventListener('keydown', interrupt);
        const save = () => { capture(); flush(); };
        window.addEventListener('pagehide', save);
        return () => {
            observer?.disconnect(); window.removeEventListener('pagehide', save);
            if (resizeFrame.current !== undefined) cancelAnimationFrame(resizeFrame.current);
            resizeFrame.current = undefined;
            node.removeEventListener('wheel', interrupt); node.removeEventListener('touchstart', interrupt);
            node.removeEventListener('pointerdown', interrupt); node.removeEventListener('keydown', interrupt);
        };
    }, [key, selection, ready]);
    return {
        scrollRef, streamRef, away, unread,
        onScroll: () => {
            const node = scrollRef.current;
            if (!node || !ready || !restored.current || navigationFrame.current !== undefined) return;
            if (fitsViewport(node)) { align(); capture(); return; }
            if (programmedTop.current !== undefined && Math.abs(programmedTop.current - node.scrollTop) < 1) {
                if (following.current) userScroll.current = false;
                return;
            }
            programmedTop.current = undefined;
            // Layout/focus can emit scroll events as a growing response changes
            // height. Only a user gesture may opt out of following the stream.
            if (following.current && (!userScroll.current || (node.scrollHeight < capturedHeight.current && nearBottom(node)))) { align(); capture(); return; }
            const movedUp = position.current && node.scrollTop < position.current.top;
            const movedDown = position.current && node.scrollTop > position.current.top;
            // A repeated scroll event at the same position is not a request to
            // resume following after the reader has scrolled up near the bottom.
            following.current = !movedUp && nearBottom(node) && (following.current || !!movedDown);
            if (following.current) userScroll.current = false;
            updateLatestVisibility();
            if (following.current) { seenActivity.current = currentActivity.current; setUnread(false); }
            capture();
        },
        jumpToLatest: () => {
            if (navigationFrame.current !== undefined) cancelAnimationFrame(navigationFrame.current);
            navigationFrame.current = undefined;
            userScroll.current = false;
            following.current = true; seenActivity.current = currentActivity.current;
            setUnread(false); setAway(false); align(); capture();
        },
        jumpToAnchor: (anchor: string) => {
            const node = scrollRef.current;
            const target = node && anchors(node).find((item) => item.dataset.readingAnchor === anchor);
            if (!node || !target || !ready || !restored.current) return;
            if (navigationFrame.current !== undefined) cancelAnimationFrame(navigationFrame.current);
            navigationFrame.current = undefined;
            following.current = false;
            const from = node.scrollTop;
            let started: number | undefined;
            const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
            // One scroll owner: streaming/resize restoration pauses during navigation.
            // Recompute the destination each frame as images and live output grow.
            const move = (now: number) => {
                const rect = target.getBoundingClientRect();
                const offset = Math.max(16, (node.clientHeight - rect.height) / 2);
                const top = Math.max(0, Math.min(node.scrollHeight - node.clientHeight, node.scrollTop + rect.top - node.getBoundingClientRect().top - offset));
                started ??= now;
                const progress = reduced ? 1 : Math.min(1, (now - started) / 240);
                node.scrollTop = from + (top - from) * (1 - Math.pow(1 - progress, 3));
                if (progress < 1) { navigationFrame.current = requestAnimationFrame(move); return; }
                navigationFrame.current = undefined;
                following.current = nearBottom(node); updateLatestVisibility();
                if (following.current) { seenActivity.current = currentActivity.current; setUnread(false); }
                capture();
            };
            if (reduced) move(0); else navigationFrame.current = requestAnimationFrame(move);
        },
    };
}
