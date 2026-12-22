import { useId, useLayoutEffect, useRef, useState, type RefObject } from 'react';

// Previews come from message data, never from tool output or rendered controls.
export function messageExcerpt(text: string, fallback = '消息') {
    return text.replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
        .replace(/<[^>]*>/g, '').replace(/(\*\*|__|~~)(.*?)\1/g, '$2').replace(/(^|\n)\s{0,3}[#>]+\s*/g, '$1')
        .replace(/`+/g, '').replace(/\s+/g, ' ').trim().slice(0, 160) || fallback;
}

type Item = { id: string; label: string; role: string; time: string; status: string };
type Props = { scrollRef: RefObject<HTMLDivElement>; streamRef: RefObject<HTMLDivElement>; ready: boolean; onNavigate: (id: string) => void };

export function ConversationMessageRail({ scrollRef, streamRef, ready, onNavigate }: Props) {
    const [items, setItems] = useState<Item[]>([]);
    const [active, setActive] = useState('');
    const [overflow, setOverflow] = useState(false);
    const [preview, setPreview] = useState<{ id: string; top: number }>();
    const [focused, setFocused] = useState('');
    const navRef = useRef<HTMLElement>(null);
    const tooltipID = useId();
    useLayoutEffect(() => {
        const viewport = scrollRef.current;
        const stream = streamRef.current;
        if (!ready || !viewport || !stream) { setItems([]); setOverflow(false); return; }
        let frame = 0;
        let targets: HTMLElement[] = [];
        const updateActive = () => {
            const top = viewport.getBoundingClientRect().top;
            const readingLine = top + Math.min(120, viewport.clientHeight * 0.3);
            let id = targets[0]?.dataset.readingAnchor ?? '';
            if (viewport.scrollTop + viewport.clientHeight >= viewport.scrollHeight - 2) id = targets[targets.length - 1]?.dataset.readingAnchor ?? '';
            else if (viewport.scrollTop > 2) {
                let nearest = Infinity;
                targets.forEach((target) => {
                    const rect = target.getBoundingClientRect();
                    const distance = Math.max(rect.top - readingLine, readingLine - rect.bottom, 0);
                    if (distance < nearest) { nearest = distance; id = target.dataset.readingAnchor ?? ''; }
                });
            }
            setActive(id);
        };
        const sync = () => {
            targets = Array.from(stream.querySelectorAll<HTMLElement>('[data-message-nav]'));
            const next = targets.map((target) => ({ id: target.dataset.readingAnchor!, label: target.dataset.messageNav!, role: target.dataset.messageRole || '助手', time: target.dataset.messageTime || '', status: target.dataset.messageStatus || '' }));
            setItems((previous) => JSON.stringify(previous) === JSON.stringify(next) ? previous : next);
            setOverflow(viewport.scrollHeight > viewport.clientHeight + 1 && next.length > 1);
            updateActive();
        };
        const schedule = () => { cancelAnimationFrame(frame); frame = requestAnimationFrame(sync); };
        const onScroll = () => { setPreview(undefined); updateActive(); };
        sync();
        const mutation = new MutationObserver(schedule);
        mutation.observe(stream, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-message-nav', 'data-message-time', 'data-message-status'] });
        const resize = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(schedule);
        resize?.observe(viewport); resize?.observe(stream);
        viewport.addEventListener('scroll', onScroll, { passive: true });
        return () => { cancelAnimationFrame(frame); mutation.disconnect(); resize?.disconnect(); viewport.removeEventListener('scroll', onScroll); };
    }, [ready, scrollRef, streamRef]);
    useLayoutEffect(() => {
        const nav = navRef.current;
        if (!nav || focused || preview) return;
        const button = Array.from(nav.querySelectorAll<HTMLButtonElement>('button')).find((item) => item.dataset.anchor === active);
        if (!button) return;
        const row = button.getBoundingClientRect();
        const bounds = nav.getBoundingClientRect();
        if (row.top < bounds.top) nav.scrollTop -= bounds.top - row.top;
        else if (row.bottom > bounds.bottom) nav.scrollTop += row.bottom - bounds.bottom;
    }, [active, overflow, focused, preview]);
    if (!overflow || !ready) return null;
    const shown = items.find((item) => item.id === preview?.id);
    const highlight = items.findIndex((item) => item.id === (shown?.id ?? active));
    const show = (item: Item, button: HTMLButtonElement) => {
        const viewport = scrollRef.current;
        if (!viewport) return;
        const top = button.getBoundingClientRect().top - viewport.getBoundingClientRect().top;
        setPreview({ id: item.id, top: Math.max(8, Math.min(top - 32, viewport.clientHeight - 112)) });
    };
    return <>
        <nav className="cli-message-rail" aria-label="对话快捷导航" ref={navRef}
            onPointerLeave={() => setPreview(undefined)} onScroll={(event) => {
                const button = document.activeElement as HTMLButtonElement | null;
                const item = items.find((candidate) => candidate.id === button?.dataset.anchor);
                const bounds = event.currentTarget.getBoundingClientRect();
                const row = button?.getBoundingClientRect();
                if (focused && item && button && event.currentTarget.contains(button) && row && row.top >= bounds.top && row.bottom <= bounds.bottom) show(item, button);
                else setPreview(undefined);
            }}
            onBlur={(event) => { if (!event.currentTarget.contains(event.relatedTarget)) { setFocused(''); setPreview(undefined); } }}
            onKeyDown={(event) => {
                if (event.key === 'Escape' && preview) { event.stopPropagation(); setPreview(undefined); return; }
                if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return;
                event.preventDefault(); event.stopPropagation();
                const buttons = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('button'));
                const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
                const next = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1 : Math.max(0, Math.min(buttons.length - 1, index + (event.key === 'ArrowDown' ? 1 : -1)));
                if (buttons[next] && items[next]) { buttons[next].focus(); setFocused(items[next].id); show(items[next], buttons[next]); }
            }}>
            {items.map((item, index) => <button key={item.id} type="button" data-anchor={item.id}
                aria-label={`跳转到第 ${index + 1} 轮对话：${item.label}`}
                aria-current={item.id === active ? 'location' : undefined} aria-describedby={shown?.id === item.id ? tooltipID : undefined}
                tabIndex={item.id === (focused || active) ? 0 : -1}
                onPointerDown={() => setFocused('')}
                onPointerEnter={(event) => show(item, event.currentTarget)}
                onFocus={(event) => { if (event.currentTarget.matches(':focus-visible')) { setFocused(item.id); show(item, event.currentTarget); } }}
                onClick={() => { setPreview(undefined); onNavigate(item.id); }}>
                <span style={{ transform: `scaleX(${[1, 0.68, 0.44][Math.abs(index - highlight)] ?? 0.25})` }} />
            </button>)}
        </nav>
        {shown && <div id={tooltipID} role="tooltip" className="cli-message-rail-preview" style={{ top: preview!.top }}>
            <div className="cli-message-rail-meta"><strong>{shown.role}{shown.status && ` · ${shown.status}`}</strong>{shown.time && Number.isFinite(Date.parse(shown.time)) && <time dateTime={shown.time}>{new Date(shown.time).toLocaleString([], { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })}</time>}</div>
            <p>{shown.label}</p>
        </div>}
    </>;
}
