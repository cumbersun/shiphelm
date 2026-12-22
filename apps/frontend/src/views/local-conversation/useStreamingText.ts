import { useLayoutEffect, useRef, useState } from 'react';

// This is a display buffer only. Authoritative text remains in ConversationSession.
// Bound the delay of a burst instead of replaying a long response at a fixed speed.
export function useStreamingText(text: string, streaming: boolean) {
    const [visible, setVisible] = useState(text);
    const shown = useRef(text);
    const pending = useRef<{ deadline: number }>();
    useLayoutEffect(() => {
        const media = window.matchMedia?.('(prefers-reduced-motion: reduce)');
        let frame: number | undefined;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const flush = () => {
            if (frame !== undefined) cancelAnimationFrame(frame);
            if (timer !== undefined) clearTimeout(timer);
            pending.current = undefined;
            shown.current = text; setVisible(text);
        };
        if (!streaming || media?.matches || !text.startsWith(shown.current) || !shown.current || text.length - shown.current.length > 1200 || document.hidden) {
            flush(); return;
        }
        if (text === shown.current) return;
        // Segment only the newly received suffix. Never split emoji/combining sequences.
        const Segmenter = (Intl as typeof Intl & { Segmenter?: new (locale?: string, options?: { granularity: 'grapheme' }) => { segment: (text: string) => Iterable<{ segment: string }> } }).Segmenter;
        if (!Segmenter || typeof requestAnimationFrame === 'undefined') { flush(); return; }
        const suffix = [...new Segmenter(undefined, { granularity: 'grapheme' }).segment(text.slice(shown.current.length))].map((part) => part.segment);
        const prefix = shown.current;
        const start = performance.now();
        const deadline = pending.current?.deadline ?? start + 120;
        pending.current = { deadline };
        const tick = (now: number) => {
            const progress = Math.min(1, Math.max(0, (now - start) / Math.max(1, deadline - start)));
            shown.current = prefix + suffix.slice(0, Math.ceil(suffix.length * progress)).join('');
            setVisible(shown.current);
            if (progress < 1) frame = requestAnimationFrame(tick);
            else flush();
        };
        frame = requestAnimationFrame(tick);
        timer = setTimeout(flush, Math.max(0, deadline - start));
        const reduce = () => { if (media?.matches) flush(); };
        const visibility = () => { if (document.hidden) flush(); };
        media?.addEventListener?.('change', reduce);
        document.addEventListener('visibilitychange', visibility);
        return () => {
            if (frame !== undefined) cancelAnimationFrame(frame);
            if (timer !== undefined) clearTimeout(timer);
            media?.removeEventListener?.('change', reduce);
            document.removeEventListener('visibilitychange', visibility);
        };
    }, [text, streaming]);
    // Completion, correction and stop never wait for animation/effects to publish.
    return !streaming || !text.startsWith(visible) ? text : visible;
}
