import * as Popover from '@radix-ui/react-popover';
import { useMediaQuery } from '@mantine/hooks';
import { useDrawerDismissLayer } from '@/ui/RightDrawer';
import { useEffect, useRef, useState, type PointerEvent } from 'react';
import { Button, Checkbox } from '@gate/gate-ui';
import { SearchInput } from '@/ui/SearchInput';
import { EmptyState } from '@/ui/EmptyState';
import { Tag } from '@/ui/Tag';
import ChartCard, { type Detail } from './ChartCard';
import { chartDefinitions, overview, type Board, type ChartKind, type Period } from './demoCharts';

import { defaultMetricView, metricKinds, views, type MetricKind } from './metricCatalog';
const catalog = metricKinds;
const expandedNames: Partial<Record<MetricKind, string>> = {
    progress: '需求进展与积压',
    releasePlan: '需求上线计划与发布节奏',
    discovery: 'Bug 发现阶段与严重度',
};
type Sweep = {
    pointer: number;
    start: MetricKind;
    x: number;
    y: number;
    before: Set<ChartKind>;
    dragging: boolean;
};

export function ChartLibrary({
    boards,
    addedKinds,
    remaining,
    period,
    onDetail,
    onAdd,
}: {
    boards: readonly Board[];
    addedKinds: ReadonlySet<ChartKind>;
    remaining: number | null;
    period: Period;
    onDetail: (detail: Detail) => void;
    onAdd: (kinds: ChartKind[], modes: Partial<Record<ChartKind, number>>) => void;
}) {
    const [keyword, setKeyword] = useState('');
    const [preview, setPreview] = useState<ChartKind | null>(null);
    const timer = useRef<ReturnType<typeof setTimeout>>();
    const narrow = useMediaQuery('(max-width: 780px)');
    useDrawerDismissLayer(preview !== null);
    useEffect(() => () => clearTimeout(timer.current), []);
    function show(kind: ChartKind | null, delay = 0) {
        clearTimeout(timer.current);
        if (delay) timer.current = setTimeout(() => setPreview(kind), delay);
        else setPreview(kind);
    }
    function search(value: string) {
        show(null);
        setKeyword(value);
    }
    const [selected, setSelected] = useState(new Set<ChartKind>());
    const [onlySelected, setOnlySelected] = useState(false);
    const gesture = useRef<Sweep | null>(null);
    const suppressClick = useRef(false);
    const [selectedModes, setSelectedModes] = useState<Partial<Record<ChartKind, number>>>({});
    const query = keyword.trim().toLowerCase();
    const matchedView = (kind: MetricKind) =>
        query ? (views[kind]?.findIndex((v) => (v.alias + ' ' + v.label).toLowerCase().includes(query)) ?? -1) : -1;
    function initialView(kind: MetricKind) {
        if (onlySelected) return selectedModes[kind] ?? defaultMetricView(kind);
        const match = matchedView(kind);
        return match >= 0 ? match : defaultMetricView(kind);
    }
    const visible = onlySelected ? catalog.filter((kind) => selected.has(kind)) : catalog.filter(
        (kind) =>
            (chartDefinitions[kind].title + ' ' + (expandedNames[kind] ?? '')).toLowerCase().includes(query) ||
            matchedView(kind) >= 0,
    );
    const boardsByKind = new Map<ChartKind, Board[]>();
    for (const board of boards) {
        for (const kind of new Set(board.cards.map(card => card.kind))) {
            const existing = boardsByKind.get(kind);
            if (existing) existing.push(board);
            else boardsByKind.set(kind, [board]);
        }
    }
    const all = visible.length > 0 && visible.every((kind) => selected.has(kind));
    function mark(base: Set<ChartKind>, kinds: ChartKind[], checked: boolean) {
        const result = new Set(base);
        for (const kind of kinds) {
            if (checked) result.add(kind);
            else result.delete(kind);
        }
        if (checked)
            setSelectedModes((current) => {
                const next = { ...current };
                for (const k of kinds) if (!base.has(k)) next[k] = initialView(k as MetricKind);
                return next;
            });
        setSelected(result);
    }
    function start(e: PointerEvent<HTMLDivElement>) {
        suppressClick.current = false;
        const kind = (e.target as Element).closest<HTMLElement>('[data-kind]')?.dataset.kind as MetricKind | undefined;
        if (
            remaining === null ||
            onlySelected ||
            !kind ||
            !e.isPrimary ||
            e.button !== 0 ||
            (e.pointerType === 'touch' && !(e.target as Element).closest('.stat-library-check'))
        )
            return;
        gesture.current = {
            pointer: e.pointerId,
            start: kind,
            x: e.clientX,
            y: e.clientY,
            before: selected,
            dragging: false,
        };
        (e.target as Element).setPointerCapture(e.pointerId);
    }
    function move(e: PointerEvent<HTMLDivElement>) {
        const g = gesture.current;
        if (!g || g.pointer !== e.pointerId) return;
        if (!g.dragging && Math.hypot(e.clientX - g.x, e.clientY - g.y) < 5) return;
        const tile = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>('[data-kind]');
        if (!tile || !e.currentTarget.contains(tile)) return;
        const end = visible.indexOf(tile.dataset.kind as MetricKind);
        const anchor = visible.indexOf(g.start);
        if (end < 0 || anchor < 0) return;
        if (!g.dragging) show(null);
        g.dragging = true;
        mark(g.before, visible.slice(Math.min(anchor, end), Math.max(anchor, end) + 1), !g.before.has(g.start));
    }
    function finish(e: PointerEvent<HTMLDivElement>, cancel: boolean) {
        const g = gesture.current;
        if (!g || g.pointer !== e.pointerId) return;
        if (cancel && g.dragging) setSelected(g.before);
        suppressClick.current = g.dragging;
        gesture.current = null;
    }
    return (
        <>
            {remaining !== null && (
                <div className="stat-library-actions">
                    <div className="stat-library-selection">
                        <span role="status">
                            {selected.size > remaining
                                ? `已选 ${selected.size} 项，当前页还可添加 ${remaining} 张`
                                : `已选 ${selected.size} 项`}
                        </span>
                        <Checkbox size={16} radius={4} textSize={12} label="只看已选" checked={onlySelected}
                            onChange={event => { show(null); setOnlySelected(event.currentTarget.checked); }} />
                    </div>
                    <Button
                        size="sm"
                        disabled={!selected.size || selected.size > remaining}
                        onClick={() =>
                            onAdd(
                                catalog.filter((k) => selected.has(k)),
                                selectedModes,
                            )
                        }
                    >
                        添加到当前页
                    </Button>
                </div>
            )}
            {!onlySelected && <div className="stat-library-tools">
                <SearchInput
                    className="stat-search"
                    aria-label="搜索图表"
                    placeholder="搜索图表"
                    value={keyword}
                    onChange={(e) => search(e.target.value)}
                    onClear={() => search('')}
                />
                {remaining !== null && (
                    <Button
                        type="text"
                        size="xs"
                        disabled={!visible.length}
                        onClick={() => mark(selected, visible, !all)}
                    >
                        {query ? (all ? '取消全选当前结果' : '全选当前结果') : (all ? '取消全选' : '全选')}
                    </Button>
                )}
            </div>}
            <div
                role="list"
                aria-label="可选图表"
                className="stat-library-list"
                onPointerDown={start}
                onPointerMove={move}
                onPointerUp={(e) => finish(e, false)}
                onPointerCancel={(e) => finish(e, true)}
                onLostPointerCapture={(e) => finish(e, true)}
                onClickCapture={(e) => {
                    if (suppressClick.current && e.detail > 0) {
                        e.preventDefault();
                        e.stopPropagation();
                    }
                    suppressClick.current = false;
                }}
            >
                {visible.map((k) => (
                    <Popover.Root key={k} open={preview === k} onOpenChange={(open) => show(open ? k : null)}>
                        <Popover.Anchor asChild>
                            <div
                                role="listitem"
                                className="stat-library-option"
                                data-kind={k}
                                data-selected={selected.has(k) || undefined}
                                onPointerEnter={(e) => {
                                    if (e.pointerType === 'mouse' && !e.buttons && !gesture.current) show(k, 150);
                                }}
                                onPointerLeave={() => show(null, 150)}
                            >
                                {remaining !== null && (
                                    <div className="stat-library-check">
                                        <Checkbox
                                            size={16}
                                            radius={4}
                                            checked={selected.has(k)}
                                            aria-label={'选择' + chartDefinitions[k].title}
                                            aria-description={addedKinds.has(k) ? '当前页已添加，可再次添加' : undefined}
                                            onChange={(e) => mark(selected, [k], e.currentTarget.checked)}
                                        />
                                    </div>
                                )}
                                <button
                                    type="button"
                                    aria-label={chartDefinitions[k].title}
                                    aria-describedby={`stat-library-usage-${k}`}
                                    aria-haspopup="dialog"
                                    aria-expanded={preview === k}
                                    onFocus={(e) => {
                                        if (e.target.matches(':focus-visible')) show(k);
                                    }}
                                    onClick={() => show(k)}
                                >
                                    <span className="stat-library-title">
                                        <strong>{chartDefinitions[k].title}</strong>
                                        {addedKinds.has(k) && <Tag variant="status" tone="muted" className="shrink-0 !h-4 !px-1 !py-0 !text-[11px] !leading-4">已添加</Tag>}
                                    </span>
                                    <span>
                                        {((onlySelected || matchedView(k) >= 0) && views[k]?.[initialView(k)]?.alias)
                                            || chartDefinitions[k].description}
                                    </span>
                                    <span id={`stat-library-usage-${k}`} className="stat-library-usage">
                                        {boardsByKind.get(k)?.map(board => (
                                            <Tag key={board.id} variant="category" tone="slate" className="max-w-full !h-4 !text-[11px] [&>span]:min-w-0">
                                                <span className="block truncate" title={board.name.trim() || '新专题页'}>{board.name.trim() || '新专题页'}</span>
                                            </Tag>
                                        )) ?? '尚未添加到任何标签页'}
                                    </span>
                                </button>
                            </div>
                        </Popover.Anchor>
                        {preview === k && (
                            <Popover.Portal>
                                <Popover.Content
                                    side={narrow ? 'bottom' : 'left'}
                                    align="start"
                                    sideOffset={8}
                                    collisionPadding={12}
                                    hideWhenDetached
                                    className="stat-library-popover detail-surface-theme"
                                    aria-label={chartDefinitions[k].title + '示例'}
                                    onOpenAutoFocus={(e) => e.preventDefault()}
                                    onCloseAutoFocus={(e) => e.preventDefault()}
                                    onEscapeKeyDown={(e) => {
                                        e.stopPropagation();
                                        show(null);
                                    }}
                                    onPointerEnter={() => clearTimeout(timer.current)}
                                    onPointerLeave={() => show(null, 150)}
                                >
                                    <div className="stat-library-preview">
                                        <ChartCard
                                            card={{ ...overview.cards[0], kind: k, view: initialView(k) }}
                                            period={period}
                                            onDetail={(detail) => {
                                                show(null);
                                                onDetail(detail);
                                            }}
                                        />
                                    </div>
                                    <small>当前项目数据</small>
                                </Popover.Content>
                            </Popover.Portal>
                        )}
                    </Popover.Root>
                ))}
            </div>
            {!visible.length && <EmptyState label={onlySelected ? '暂无已选图表' : '未找到匹配的图表'} />}
        </>
    );
}
