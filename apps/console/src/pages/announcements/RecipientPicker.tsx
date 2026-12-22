import { UserAvatar } from '@/components/ui/user-avatar';
import { RequiredMark } from '@/components/ui/required-mark';
/** @description Module-scoped, paged recipient search with IME, keyboard and stale-response protection. @owner Codrive */
import * as Popover from '@radix-ui/react-popover';
import { useEffect, useRef, useState } from 'react';
import { IconCheck } from '@/components/ui/icons';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Checkbox } from '@/components/ui/checkbox';
import type { User, Page } from '@/lib/types';
import { announcementsApi } from './api';
export function RecipientPicker({ ids, onChange, draftId, disabled, invalid, describedBy }: { ids: string[]; onChange: (ids: string[]) => void; draftId?: string; disabled: boolean; invalid?: boolean; describedBy?: string }) {
    const [query, setQuery] = useState(''); const [page, setPage] = useState(1); const [open, setOpen] = useState(false);
    const [composing, setComposing] = useState(false); const [active, setActive] = useState(-1); const [retry, setRetry] = useState(0);
    const [state, setState] = useState<{ key: string; data?: Page<User>; error?: string; loading: boolean }>({ key: '', loading: false });
    const [names, setNames] = useState<Record<string, User>>({}); const input = useRef<HTMLInputElement>(null);
    const sentinel = useRef<HTMLDivElement>(null);
    const changeOpen = (next: boolean) => {
        if (!next) { setPage(1); setActive(-1); }
        setOpen(next);
    };
    useEffect(() => {
        if (!draftId) return;
        let cancelled = false;
        const load = async () => {
            for (let p = 1; !cancelled; p++) {
                const data = await announcementsApi.recipients(draftId, p);
                if (cancelled) return;
                setNames((old) => ({ ...old, ...Object.fromEntries(data.items.map((u) => [u.id, u])) }));
                if (p * data.pageSize >= data.total) return;
            }
        };
        void load().catch(() => {});
        return () => { cancelled = true; };
    }, [draftId]);
    useEffect(() => {
        if (!open || composing) return;
        const controller = new AbortController();
        if (page === 1) setActive(-1);
        setState(old => ({ key: query, data: page > 1 && old.key === query ? old.data : undefined, loading: true }));
        const timer = setTimeout(async () => {
            try {
                const result = await announcementsApi.users(query.trim(), page, controller.signal);
                if (controller.signal.aborted) return;
                setState(old => {
                    const previous = page > 1 && old.key === query ? old.data?.items ?? [] : [];
                    const byId = new Map(previous.map(user => [user.id, user]));
                    for (const user of result.items) byId.set(user.id, user);
                    return { key: query, data: { ...result, items: Array.from(byId.values()) }, loading: false };
                });
                setNames(old => ({ ...old, ...Object.fromEntries(result.items.map(user => [user.id, user])) }));
            } catch (error) {
                if (!controller.signal.aborted) setState(old => ({ ...old, loading: false, error: error instanceof Error ? error.message : '加载失败' }));
            }
        }, page === 1 ? 250 : 0);
        return () => { clearTimeout(timer); controller.abort(); };
    }, [query, page, open, composing, retry]);
    const data = state.key === query && !composing ? state.data : undefined;
    const rows = data?.items ?? [];
    const hasMore = !!data && data.page * data.pageSize < data.total;
    useEffect(() => {
        const marker = sentinel.current;
        if (!open || !marker || !hasMore || state.loading || state.error || data?.page !== page) return;
        const observer = new IntersectionObserver(([entry]) => {
            if (entry.isIntersecting) setPage(page + 1);
        }, { root: marker.closest('[data-radix-scroll-area-viewport]'), rootMargin: '0px 0px 48px' });
        observer.observe(marker);
        return () => observer.disconnect();
    }, [open, hasMore, page, data, state.loading, state.error]);
    useEffect(() => {
        if (open && active >= 0) document.getElementById(`recipient-option-${active}`)?.scrollIntoView?.({ block: 'nearest' });
    }, [open, active]);
    const toggle = (id: string) => onChange(ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id]);
    return <div className="space-y-2">
        <Popover.Root open={open && !disabled} onOpenChange={changeOpen}>
            <label className="field-label" htmlFor="recipient-search">接收人<RequiredMark /></label>
            <Popover.Anchor asChild><Input ref={input} id="recipient-search" className="field" disabled={disabled} value={query} placeholder="姓名或账号"
                role="combobox" aria-required="true" aria-invalid={invalid} aria-describedby={describedBy} aria-expanded={open} aria-controls={open ? 'recipient-options' : undefined} aria-autocomplete="list"
                aria-activedescendant={active >= 0 && rows[active] ? `recipient-option-${active}` : undefined}
                onFocus={() => setOpen(true)} onChange={(e) => { setQuery(e.target.value); setPage(1); setOpen(true); }}
                onCompositionStart={() => { setPage(1); setComposing(true); }} onCompositionEnd={() => setComposing(false)}
                onKeyDown={(e) => {
                    if (composing || e.nativeEvent.isComposing) return;
                    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); setOpen(true); setActive((i) => Math.max(0, Math.min(rows.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))); }
                    if (e.key === 'Enter') { e.preventDefault(); if (rows[active]) toggle(rows[active].id); else if (state.error) setRetry((n) => n + 1); }
                    if (e.key === 'Escape') { e.preventDefault(); changeOpen(false); } if (e.key === 'Tab') changeOpen(false);
                }} /></Popover.Anchor>
            <Popover.Portal><Popover.Content align="start" sideOffset={4} collisionPadding={8} className="surface-overlay z-50 w-[var(--radix-popover-trigger-width)] max-w-[calc(100vw-1rem)] rounded-md p-2 shadow-md"
                onOpenAutoFocus={(e) => e.preventDefault()} onCloseAutoFocus={(e) => e.preventDefault()} onInteractOutside={(e) => { if (e.target === input.current) e.preventDefault(); }}>
                <ScrollArea label="接收人搜索结果" className="h-52"><div id="recipient-options" role="listbox" aria-multiselectable="true">
                    {rows.map((u, i) => <div role="option" aria-selected={ids.includes(u.id)} key={u.id} id={`recipient-option-${i}`} className="menu-item recipient-option w-full text-left" data-highlighted={active === i || undefined} tabIndex={-1} onMouseDown={(e) => e.preventDefault()} onClick={() => toggle(u.id)}>
                        <UserAvatar small user={u} />
                        <span className="min-w-0 flex-1 truncate" title={[u.name, u.accountLabel].filter(Boolean).join(' · ')}>
                            {u.name || u.accountLabel}
                            {u.name && u.accountLabel && u.accountLabel !== u.name && <small className="muted-text ml-2 text-caption">{u.accountLabel}</small>}
                        </span>
                        <span className="inline-flex w-4 shrink-0 justify-center" aria-hidden="true">{ids.includes(u.id) && <IconCheck />}</span>
                    </div>)}
                </div>
                    {(state.loading || composing || state.key !== query) ? <p role="status" className="muted-text p-2 text-ui">{rows.length ? '加载更多…' : '搜索中…'}</p>
                        : state.error ? <p role="alert" className="p-2 text-ui">{state.error}<Button variant="subtle" onClick={() => setRetry(n => n + 1)}>重试</Button></p>
                        : !rows.length && <p className="muted-text p-2 text-ui">暂无匹配用户</p>}
                    {hasMore && <div ref={sentinel} aria-hidden="true" className="h-px" />}
                </ScrollArea>
            </Popover.Content></Popover.Portal>
        </Popover.Root>
        <div className="flex items-center justify-between"><span className="muted-text text-caption">已选择 {ids.length} 位用户</span><Button size="sm" variant="subtle" disabled={disabled || !ids.length} onClick={()=>onChange([])}>清空</Button></div>
        {ids.length > 0 && <ScrollArea label="已选接收人" className="max-h-52"><div className="space-y-2">{ids.map((id) => <label className="flex items-center gap-2 text-ui" key={id}><Checkbox disabled={disabled} checked onChange={() => toggle(id)} /><span>{names[id]?.name ?? `用户 ${id.slice(0, 8)}`}{names[id]?.accountAvailable === false ? '（账号已失效）' : ''}</span></label>)}</div></ScrollArea>}
    </div>;
}
