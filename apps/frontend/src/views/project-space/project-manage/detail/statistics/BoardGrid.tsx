import { useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type Ref } from 'react';
import {
    DndGrid,
    ResizeHandle,
    verticalCompactor,
    useEdgeScroll,
    type DndGridHandle,
    type Layout,
    type ResizeHandleAxis,
} from '@dnd-grid/react';
import '@dnd-grid/react/styles.css';
import { EmptyState } from '@/ui/EmptyState';
import { compactBoard, gridSizing, readingOrder, singleColumnWidth } from './boardLayout';
import { boardAutoScroll, useBoardDragScroll } from './useBoardDragScroll';
import { useGridAlignment } from './useGridAlignment';
import ChartCard, { type Detail } from './ChartCard';
import { overview, type Board, type Card, type Period } from './demoCharts';

const resizeLabels: Record<ResizeHandleAxis, string> = {
    e: '从右侧调整宽度',
    w: '从左侧调整宽度',
    n: '从顶部调整高度',
    s: '从底部调整高度',
    nw: '从左上角调整宽高',
    ne: '从右上角调整宽高',
    sw: '从左下角调整宽高',
    se: '从右下角调整宽高',
};
const handles = Object.keys(resizeLabels) as ResizeHandleAxis[];
const gridMotion = { springs: { enabled: false }, shadow: { enabled: false } };

export function BoardGrid({
    board,
    editing,
    period,
    change,
    detail,
}: {
    board: Board;
    editing: boolean;
    period: Period;
    change: (cards: Card[]) => void;
    detail: (detail: Detail) => void;
}) {
    const grid = useRef<DndGridHandle>(null);
    const container = useRef<HTMLDivElement>(null);
    const [width, setWidth] = useState(0);
    useLayoutEffect(() => {
        const node = container.current;
        if (!node) return;
        const measure = () => setWidth(node.clientWidth);
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(node);
        return () => observer.disconnect();
    }, []);
    const dragScroll = useBoardDragScroll();
    const resizeScroll = useEdgeScroll(boardAutoScroll);
    const alignment = useGridAlignment(container, width);
    const narrow = width < singleColumnWidth;
    const layout = useMemo(
        () => compactBoard(board.cards).map((item) => ({ ...item, resizeHandles: handles })),
        [board.cards],
    );
    const positions = new Map(layout.map((item) => [item.id, item]));
    const ordered = readingOrder(board.cards, layout);
    function apply(next: Layout) {
        alignment.clear();
        if (!editing) return;
        const byId = new Map(next.map((p) => [p.id, p]));
        change(
            board.cards.map((c) => {
                const { x, y, w, h } = byId.get(c.id)!;
                return { ...c, x, y, w, h };
            }),
        );
    }
    function reorder(index: number, direction: number) {
        const items = [...ordered];
        const target = index + direction;
        if (target < 0 || target >= items.length) return;
        [items[index], items[target]] = [items[target], items[index]];
        let x = 0,
            y = 0,
            height = 0;
        change(
            items.map((c) => {
                if (x + c.w > 12) {
                    y += height;
                    x = 0;
                    height = 0;
                }
                const placed = { ...c, x, y };
                x += c.w;
                height = Math.max(height, c.h);
                return placed;
            }),
        );
    }
    function keyboardResize(event: KeyboardEvent<HTMLDivElement>, axis: ResizeHandleAxis) {
        const target = event.currentTarget.closest<HTMLElement>('[data-dnd-grid-item-id]')?.dataset.dndGridItemId;
        const item = positions.get(target ?? '');
        if (!item || !event.key.startsWith('Arrow')) return;
        event.preventDefault();
        event.stopPropagation();
        const dx = Number(event.key === 'ArrowRight') - Number(event.key === 'ArrowLeft');
        const dy = Number(event.key === 'ArrowDown') - Number(event.key === 'ArrowUp');
        const west = axis.includes('w'),
            north = axis.includes('n');
        const dw = west ? -dx : axis.includes('e') ? dx : 0;
        const dh = north ? -dy : axis.includes('s') ? dy : 0;
        const w = Math.max(item.minW ?? 4, Math.min(west ? item.w + item.x : 12 - item.x, item.w + dw));
        const h = Math.max(item.minH ?? 6, Math.min(item.maxH ?? 24, north ? item.y + item.h : Infinity, item.h + dh));
        if (w === item.w && h === item.h) return;
        const next = grid.current?.resize(item.id, w, h, { handle: axis });
        if (next) apply(next);
    }
    const cards = ordered.map((card, index) => (
        <div
            key={card.id}
            style={
                narrow
                    ? { height: card.h * (gridSizing.rowHeight + gridSizing.gap) - gridSizing.gap }
                    : undefined
            }
        >
            <ChartCard
                card={card}
                allowFocus
                editing={editing}
                period={period}
                narrow={narrow}
                onDetail={detail}
                first={index === 0}
                last={index === ordered.length - 1}
                onMove={(d) => reorder(index, d)}
                onChange={(updated) => change(board.cards.map((c) => (c.id === card.id ? updated : c)))}
                onRemove={board.id === 'overview' && overview.cards.some(c => c.kind === card.kind)
                    && !board.cards.some(c => c.kind === card.kind && c.id !== card.id)
                    ? undefined : () => change(board.cards.filter(c => c.id !== card.id))}
            />
        </div>
    ));
    return (
        <div ref={container} className={'stat-grid' + (editing ? ' editing' : '')}>
            {!cards.length ? (
                <EmptyState label={editing ? '从图表库添加第一张图表' : '此专题页暂无图表'} />
            ) : (
                width > 0 &&
                (narrow ? (
                    <div className="stat-flow" style={{ gap: gridSizing.gap }}>{cards}</div>
                ) : (
                    <DndGrid
                        ref={grid}
                        animationConfig={gridMotion}
                        width={width}
                        cols={gridSizing.cols}
                        layout={layout}
                        rowHeight={gridSizing.rowHeight}
                        gap={gridSizing.gap}
                        containerPadding={0}
                        bounded
                        draggable={editing}
                        resizable={editing}
                        dragHandle=".stat-grip"
                        reducedMotion="system"
                        compactor={verticalCompactor}
                        autoScroll={boardAutoScroll}
                        onDragStart={dragScroll.start}
                        onDrag={(event) => {
                            dragScroll.track(event);
                            alignment.track(event);
                        }}
                        onResizeStart={(event) => {
                            if (!event.handle.includes('s') || !event.item || !container.current) return;
                            const pitch = gridSizing.rowHeight + gridSizing.gap;
                            // Reserve the reachable rows before edge scrolling samples the scroll limit.
                            container.current.style.minHeight = (event.item.y + (event.item.maxH ?? 24)) * pitch - gridSizing.gap + 'px';
                            dragScroll.start(event);
                            resizeScroll.handleDragStart(event.event, event.node);
                        }}
                        onResize={(event) => {
                            if (event.handle.includes('s')) {
                                dragScroll.track(event);
                                resizeScroll.handleDrag(event.event, event.node);
                            }
                            alignment.track(event);
                        }}
                        onDragEnd={(event) => {
                            dragScroll.end();
                            apply(event.layout);
                        }}
                        onResizeEnd={(event) => {
                            resizeScroll.handleDragEnd();
                            dragScroll.end(false);
                            container.current?.style.removeProperty('min-height');
                            apply(event.layout);
                        }}
                        resizeHandle={(axis, ref) => (
                            <ResizeHandle
                                handleAxis={axis}
                                ref={ref as Ref<HTMLDivElement>}
                                role="button"
                                tabIndex={editing ? 0 : -1}
                                aria-label={resizeLabels[axis]}
                                title={resizeLabels[axis]}
                                onKeyDown={(e) => keyboardResize(e, axis)}
                            />
                        )}
                    >
                        {cards}
                    </DndGrid>
                ))
            )}
        </div>
    );
}
