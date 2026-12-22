import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { useQuery } from '@tanstack/react-query';
import { Avatar, Skeleton, Tooltip } from '@gate/gate-ui';
import { useRequirementQuery } from '@/api/requirementApi';
import { request } from '@/utils/request';
import type { CardDetail, WorkItem, WorkItemsListResponse } from '@/types/requirementWorkflow';
import { IconArrowRight, IconCircle, IconCircleCheck, IconCircleMinus, IconCircleX } from '@/ui/icons';
import { EmptyState } from '@/ui/EmptyState';
import { buildPreviewPeople, buildStatusPreviewNodes, isStartPreviewNode, previewDateLabel, previewTimeAxis, previewRangeTiming, previewPersonTiming, previewTimelineSegments, type PreviewPerson } from './requirementStatusPreviewModel';
import './RequirementMultiValueCell.css';
import './RequirementStatusPreview.css';

export async function fetchStatusPreviewWorkItems(requirementId: string, signal?: AbortSignal) {
    const items: WorkItem[] = [];
    let offset = 0;
    while (true) {
        const { data } = await request.get<WorkItemsListResponse>('/api/work-items', {
            params: { requirement_id: requirementId, offset, limit: 100, sort_by: 'created_at', sort_order: 'asc' },
            signal, skipErrorToast: true,
        });
        items.push(...data.items);
        offset += data.items.length;
        if (offset >= data.total) return items;
        if (!data.items.length) throw new Error('排期数据未完整返回');
    }
}

export function RequirementStatusPreview({ requirementId, label, children, onOpenNode }: {
    requirementId: string; label: string; children: ReactNode; onOpenNode: (nodeId: string) => void;
}) {
    const [open, setOpen] = useState(false);
    const id = useId();
    const trigger = useRef<HTMLButtonElement>(null);
    const content = useRef<HTMLDivElement>(null);
    const enter = useRef<ReturnType<typeof setTimeout>>();
    const leave = useRef<ReturnType<typeof setTimeout>>();
    const pinned = useRef(false);
    const suppressFocus = useRef(false);
    const clearTimers = () => { clearTimeout(enter.current); clearTimeout(leave.current); };
    const close = () => { clearTimers(); suppressFocus.current = true; setOpen(false); };
    const show = () => {
        window.dispatchEvent(new CustomEvent('requirement-status-preview-open', { detail: id }));
        setOpen(true);
    };
    useEffect(() => {
        const other = (event: Event) => { if ((event as CustomEvent).detail !== id) close(); };
        window.addEventListener('requirement-status-preview-open', other);
        return () => { clearTimers(); window.removeEventListener('requirement-status-preview-open', other); };
    }, [id]);
    useEffect(() => {
        if (!open) return;
        const scroll = (event: Event) => {
            if (event.target instanceof Node && content.current?.contains(event.target)) return;
            close();
        };
        document.addEventListener('scroll', scroll, true);
        window.addEventListener('resize', close);
        return () => { document.removeEventListener('scroll', scroll, true); window.removeEventListener('resize', close); };
    }, [open]);
    const hideLater = () => {
        clearTimers();
        if (!pinned.current) leave.current = setTimeout(() => {
            if (!content.current?.contains(document.activeElement) && document.activeElement !== trigger.current) close();
        }, 180);
    };
    return <Popover.Root open={open} onOpenChange={next => { if (next) show(); else close(); }}>
        <Popover.Anchor asChild><button ref={trigger} type="button" className="requirement-status-preview-trigger"
            aria-label={`${label}，查看节点排期`} aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? id : undefined}
            onMouseEnter={() => { clearTimers(); suppressFocus.current = false; if (!open) enter.current = setTimeout(() => { pinned.current = false; show(); }, 300); }}
            onMouseLeave={hideLater} onFocus={() => { if (!suppressFocus.current) { pinned.current = false; show(); } }}
            onBlur={() => { suppressFocus.current = false; hideLater(); }}
            onClick={event => { event.stopPropagation(); clearTimers(); pinned.current = true; show(); }}
            onKeyDown={event => {
                if (event.key === 'Escape' && open) { event.preventDefault(); event.stopPropagation(); close(); }
                if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault(); event.stopPropagation(); clearTimers(); pinned.current = true; show();
                    requestAnimationFrame(() => content.current?.querySelector<HTMLButtonElement>('[aria-selected="true"]')?.focus());
                }
            }}>{children}</button></Popover.Anchor>
        <Popover.Portal><Popover.Content ref={content} id={id} aria-label="节点与人员排期预览"
            className="requirement-multi-popup requirement-status-preview" side="bottom" align="start" sideOffset={7} collisionPadding={16}
            onOpenAutoFocus={event => event.preventDefault()}
            onCloseAutoFocus={event => { event.preventDefault(); if (content.current?.contains(document.activeElement)) { suppressFocus.current = true; trigger.current?.focus(); } }}
            onEscapeKeyDown={event => {
                if (event.target instanceof Element && event.target.closest('[data-preview-hint-open="true"]')) { event.preventDefault(); return; }
                event.stopPropagation(); suppressFocus.current = true; trigger.current?.focus();
            }}
            onInteractOutside={close} onMouseEnter={clearTimers} onMouseLeave={hideLater}
            onFocusCapture={() => { clearTimers(); pinned.current = true; }}
            onBlurCapture={event => { if (event.relatedTarget instanceof Node && !content.current?.contains(event.relatedTarget) && event.relatedTarget !== trigger.current) close(); }}
            onClick={event => event.stopPropagation()}>
            <PreviewContent requirementId={requirementId} onOpenNode={nodeId => { close(); onOpenNode(nodeId); }} />
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}

function PreviewSkeleton({ withNodes }: { withNodes: boolean }) {
    return <div className="status-preview-skeleton" role="status" aria-label="正在加载节点排期" aria-busy="true">
        <div aria-hidden="true">
            {withNodes && <div className="status-preview-skeleton-nodes">{[0, 1, 2, 3].map(index => <div key={index}>
                <Skeleton w={16} h={16} radius={99} /><Skeleton w="70%" h={12} />
            </div>)}</div>}
            <div className="status-preview-axis"><Skeleton w={36} h={11} /><Skeleton w={36} h={11} /></div>
            {[0, 1].map(index => <div key={index} className="status-preview-person">
                <div className="status-preview-person-avatar"><Skeleton w={20} h={20} radius={99} /></div>
                <div className="status-preview-person-heading"><Skeleton w={index % 2 ? '48%' : '58%'} h={12} /></div>
                <div className="status-preview-person-date"><Skeleton w={84} h={11} /></div>
                <div className="status-preview-bars" />
            </div>)}
            {withNodes && <div className="status-preview-footer"><Skeleton w={28} h={28} radius={4} /></div>}
        </div>
    </div>;
}

function QueryFeedback({ error, retry, withNodes = false }: { error?: unknown; retry: () => void; withNodes?: boolean }) {
    if (!error) return <PreviewSkeleton withNodes={withNodes} />;
    const forbidden = (error as { response?: { status?: number } }).response?.status === 403;
    return <div role="alert" className="status-preview-feedback">{forbidden ? '暂无查看权限' : '加载失败'}
        {!forbidden && <button type="button" onClick={retry}>重试</button>}
    </div>;
}

function PreviewContent({ requirementId, onOpenNode }: { requirementId: string; onOpenNode: (id: string) => void }) {
    const requirement = useRequirementQuery(requirementId, { skipErrorToast: true, staleTime: 30000, refetchOnWindowFocus: false, retry: false });
    const tasks = useQuery({ queryKey: ['work-items', 'status-preview', requirementId],
        queryFn: ({ signal }) => fetchStatusPreviewWorkItems(requirementId, signal), staleTime: 30000, retry: false, refetchOnWindowFocus: false });
    const projection = requirement.data && tasks.data ? buildStatusPreviewNodes(requirement.data, tasks.data) : undefined;
    const [selection, setSelection] = useState<string>();
    const selected = projection?.nodes.find(node => node.key === selection) ?? projection?.nodes.find(node => node.key === projection.currentKey);
    const detail = useQuery({ queryKey: ['requirement', requirementId, 'card', selected?.key],
        queryFn: async ({ signal }) => (await request.get<CardDetail>(`/api/requirements/${requirementId}/cards/${selected!.key}`, { signal, skipErrorToast: true })).data,
        enabled: Boolean(selected && !selected.reviewType && !isStartPreviewNode(selected)), staleTime: 30000, retry: false, refetchOnWindowFocus: false });
    const panelId = useId();
    if (requirement.isError || tasks.isError || !requirement.data || !tasks.data) return <QueryFeedback withNodes
        error={requirement.error || tasks.error} retry={() => { if (requirement.isError) void requirement.refetch(); if (tasks.isError) void tasks.refetch(); }} />;
    if (!selected || !projection?.nodes.length) return <EmptyState variant="compact" label="暂无可预览节点" />;
    const { people, nodeRange } = buildPreviewPeople(requirement.data, selected, detail.data, tasks.data);
    const terminal = requirement.data.status !== 'in_progress';
    return <>
        <div className="status-preview-nodes" role="tablist" aria-label="流程节点">
            {projection.nodes.map((node, index) => {
                const active = !terminal && node.key === projection.currentKey;
                const Icon = node.status === 'done' ? IconCircleCheck : node.status === 'skipped' ? IconCircleMinus : node.status === 'terminated' ? IconCircleX : IconCircle;
                const peer = index > 0 && projection.nodes[index - 1].phase === node.phase && !node.reviewType && !projection.nodes[index - 1].reviewType;
                const status = node.status === 'done' ? '已完成' : node.status === 'skipped' ? '已跳过' : node.status === 'terminated' ? '已终止' : node.status === 'active' || active ? '进行中' : '未开始';
                return <button key={node.key} type="button" role="tab" aria-selected={selected.key === node.key} aria-controls={panelId}
                    id={`${panelId}-${index}`} tabIndex={selected.key === node.key ? 0 : -1}
                    aria-label={`${node.title}，${status}${active ? '，当前节点' : ''}${peer ? '，同阶段节点' : ''}`}
                    title={`${node.title} · ${status}`} data-current={active} data-status={node.status} data-peer={peer}
                    onClick={() => setSelection(node.key)}
                    onKeyDown={event => {
                        const next = event.key === 'ArrowRight' ? (index + 1) % projection.nodes.length : event.key === 'ArrowLeft' ? (index + projection.nodes.length - 1) % projection.nodes.length : event.key === 'Home' ? 0 : event.key === 'End' ? projection.nodes.length - 1 : undefined;
                        if (next === undefined) return;
                        event.preventDefault(); setSelection(projection.nodes[next].key);
                        event.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>('button')[next]?.focus();
                    }}><Icon size={16} stroke={1.5} fill={active && Icon === IconCircle ? 'currentColor' : 'none'} aria-hidden /><span>{node.title}</span></button>;
            })}
        </div>
        <div id={panelId} role="tabpanel" aria-label={`${selected.title}人员排期`} className="status-preview-panel">
            {isStartPreviewNode(selected) ? <EmptyState variant="compact" label="创建即流转，无任务与排期" />
                : !selected.reviewType && (detail.isError || !detail.data) ? <QueryFeedback error={detail.error} retry={() => void detail.refetch()} />
                : <>{people.length ? <PeopleTimeline key={selected.key} people={people} /> : <EmptyState variant="compact" label="暂未分配人员" />}
                    {nodeRange && !people.some(person => person.ranges.some(range => range.start || range.end)) && <div className="status-preview-node-date">节点排期 · {previewDateLabel([nodeRange])}</div>}
                </>}
        </div>
        <div className="status-preview-footer"><Tooltip label="查看当前节点详情" events={{ hover: true, focus: true, touch: false }} position="top" withinPortal zIndex={1500}>
            <button type="button" aria-label="查看当前节点详情" onClick={() => onOpenNode(selected.key)}>详情<IconArrowRight size={16} stroke={1.5} aria-hidden /></button>
        </Tooltip></div>
    </>;
}

export function PeopleTimeline({ people }: { people: PreviewPerson[] }) {
    const [now, setNow] = useState(Date.now);
    useEffect(() => { const timer = setInterval(() => setNow(Date.now()), 60000); return () => clearInterval(timer); }, []);
    const axis = previewTimeAxis(people, now, 'recent');
    const [hint, setHint] = useState<string>();
    const axisDate = (date: string) => axis?.first.slice(0, 4) !== axis?.last.slice(0, 4) ? date : date.slice(5).replace('-', '/');
    return <>
        {axis && <div className="status-preview-axis" aria-label={`排期范围 ${axis.first} 至 ${axis.last}，今天 ${axis.todayDate}`}>
            <span>{axisDate(axis.first)}</span><span>{axisDate(axis.last)}</span>
            <span className="status-preview-today-label" data-side={axis.todaySide} style={{ left: `${axis.todaySide === 'before' ? 0 : axis.todaySide === 'after' ? 100 : Math.max(10, Math.min(90, axis.today!))}%` }}>
                {axis.todaySide === 'before' ? '← 今天' : axis.todaySide === 'after' ? '今天 →' : '今天'}
            </span>
        </div>}
        <div role="list" aria-label="人员排期" className="status-preview-people" tabIndex={0}>
            {people.map(person => {
                const timing = previewPersonTiming(person.ranges, now);
                const segments = axis ? previewTimelineSegments(person.ranges, axis, now) : [];
                const notes = [segments.some(segment => segment.outside === 'before') ? '左侧圆点：更早排期' : '',
                    segments.some(segment => segment.outside === 'after') ? '右侧圆点：更晚排期' : '',
                    segments.some(segment => segment.clippedStart || segment.clippedEnd) ? '时间条仅显示当前范围内的部分' : '',
                    segments.some(segment => !segment.outside && segment.count > 1) ? '重叠排期已合并显示' : ''].filter(Boolean).join('；');
                return <Tooltip key={person.id} label={<div className="status-preview-hint">{person.name}{notes && <div>{notes}</div>}{person.ranges.map((range, index) => <div key={index}>
                    {range.title ? `${range.title} · ` : ''}{previewDateLabel([range], true)}
                    {previewRangeTiming(range, now).label && ` · ${previewRangeTiming(range, now).label}`}
                    {range.completedAt && ['completed', 'done'].includes(range.status || '') && <div>完成于 {range.completedAt} · UTC+08:00</div>}
                </div>)}</div>}
                    position="bottom" multiline withinPortal zIndex={1500} opened={hint === person.id} events={{ hover: false, focus: false, touch: false }}>
                    <div role="listitem" tabIndex={0} aria-label={`${person.name}，${previewDateLabel(person.ranges, true)}${timing.label ? `，${timing.label}` : ''}${notes ? `，${notes}` : ''}`} className="status-preview-person" data-preview-hint-open={hint === person.id}
                        onMouseEnter={() => setHint(person.id)} onMouseLeave={() => setHint(undefined)}
                        onFocus={() => setHint(person.id)} onBlur={() => setHint(undefined)}
                        onKeyDown={event => { if (event.key === 'Escape' && hint === person.id) { event.preventDefault(); event.stopPropagation(); setHint(undefined); } }}>
                        <div className="status-preview-person-avatar">
                            <Avatar src={person.avatarUrl || undefined} name={person.name} size={20} rounded alt="">{!person.avatarUrl ? person.name.slice(0, 1) : null}</Avatar>
                        </div>
                        <div className="status-preview-person-heading">
                            <span className="status-preview-person-name">{person.name.split('-')[0].trim() || person.name}</span>
                            {timing.label && <span className="status-preview-person-state" data-tone={timing.tone}>
                                {timing.tone === 'completed' && <IconCircleCheck size={12} stroke={1.5} aria-hidden />}{timing.label}
                            </span>}
                        </div>
                        <div className="status-preview-person-date">{previewDateLabel(person.ranges)}</div>
                        <div className="status-preview-bars" aria-hidden>
                            {axis?.today !== undefined && <span className="status-preview-today" style={{ left: `${axis.today}%` }} />}
                            {segments.map((segment, index) => <span key={index} data-tone={segment.tone} data-outside={segment.outside}
                                data-clipped-start={segment.clippedStart} data-clipped-end={segment.clippedEnd}
                                className={segment.point ? 'status-preview-point' : 'status-preview-bar'}
                                style={{ left: segment.point ? `clamp(3px, ${segment.left}%, calc(100% - 3px))` : `${segment.left}%`,
                                    ...(!segment.point ? { width: `${segment.right - segment.left}%`, maxWidth: `${100 - segment.left}%` } : {}) }} />)}
                        </div>
                    </div>
                </Tooltip>;
            })}
        </div>
    </>;
}
