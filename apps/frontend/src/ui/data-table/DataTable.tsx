import './dataTable.css';
import { ConcentricRing } from '../ConcentricRing';
import { Fragment, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type MouseEvent, type ReactNode } from 'react';
import { Skeleton, type PaginationProps } from '@gate/gate-ui';
import {
    flexRender,
    getCoreRowModel,
    getSortedRowModel,
    getExpandedRowModel,
    useReactTable,
    type ColumnDef,
    type ExpandedState,
    type OnChangeFn,
    type SortingState,
    type Row,
} from '@tanstack/react-table';
import { DataTablePagination } from './DataTablePagination';
import { getVirtualRowWindow } from './dataTable.virtual';
import { handleDataTableCellClick } from './dataTable.interaction';
import {
    buildSpanMaps,
    getColSpan,
    getRowSpan,
    isHiddenBySpan,
} from './dataTable.span';
import {
    computeStickyOffsets,
    getStickyStyle,
    isEdgeStickyColumn,
} from './dataTable.sticky';
import {
    emptyStateVariants,
    expandedRowCellVariants,
    loadingOverlayVariants,
    stickyEdgeShadowLeft,
    stickyEdgeShadowRight,
    tableBodyCellVariants,
    tableHeaderCellVariants,
    tableRootVariants,
    tableRowVariants,
    tableScrollVariants,
    tableShellVariants,
} from './dataTable.styles';
import type { DataTableColumnDef, DataTableProps } from './dataTable.types';
import { buildWidthStyle, cn, toCssSize } from './dataTable.utils';

const EXPAND_COLUMN_ID = '__dt_expand';

function createExpandColumn<TData>(): DataTableColumnDef<TData> {
    return {
        id: EXPAND_COLUMN_ID,
        header: () => null,
        cell: ({ row }) => {
            if (!row.getCanExpand()) {
                return <span className="inline-block w-4" />;
            }
            return (
                <button
                    type="button"
                    aria-label={row.getIsExpanded() ? '收起' : '展开'}
                    className="inline-flex h-6 w-6 items-center justify-center rounded text-[12px] text-[var(--color-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))]"
                    onClick={(event) => {
                        event.stopPropagation();
                        row.toggleExpanded();
                    }}
                >
                    {row.getIsExpanded() ? '▾' : '▸'}
                </button>
            );
        },
        meta: {
            width: 44,
            align: 'center',
            stopRowClick: true,
            sticky: 'left',
        },
    };
}

function resolvePagination(
    pagination: DataTableProps<unknown>['pagination'],
): PaginationProps | null {
    if (!pagination || pagination === true) return null;
    return pagination;
}

function DataTableSortIcon({ direction }: { direction: false | 'asc' | 'desc' }) {
    const inactiveClass = 'text-[var(--color-text-text-secondary,#84888C)]';
    const activeClass = 'text-[var(--color-icon-icon-primary,var(--color-text-text-primary,#070808))]';

    return (
        <span className="relative size-3 shrink-0 overflow-hidden" aria-hidden="true">
            <svg className={`absolute left-[3.42px] top-[1.6px] h-[3.658px] w-[5.161px] ${direction === 'asc' ? activeClass : inactiveClass}`} viewBox="0 0 5.16104 3.65782" fill="none">
                <path d="M2.23384 0.17063C2.40897 -0.0568763 2.75207 -0.0568767 2.9272 0.170629L5.06941 2.95344C5.29088 3.24113 5.08579 3.65782 4.72273 3.65782H0.438311C0.0752517 3.65782 -0.129834 3.24113 0.0916294 2.95344L2.23384 0.17063Z" fill="currentColor" />
            </svg>
            <svg className={`absolute bottom-[1.6px] left-[3.42px] h-[3.658px] w-[5.161px] rotate-180 ${direction === 'desc' ? activeClass : inactiveClass}`} viewBox="0 0 5.16104 3.65782" fill="none">
                <path d="M2.23384 0.17063C2.40897 -0.0568763 2.75207 -0.0568767 2.9272 0.170629L5.06941 2.95344C5.29088 3.24113 5.08579 3.65782 4.72273 3.65782H0.438311C0.0752517 3.65782 -0.129834 3.24113 0.0916294 2.95344L2.23384 0.17063Z" fill="currentColor" />
            </svg>
        </span>
    );
}

function DataTableHeaderContent({ label, canSort, sortDirection, align }: { label: ReactNode; canSort: boolean; sortDirection: false | 'asc' | 'desc'; align: 'left' | 'center' | 'right' }) {
    if (!canSort) return label;
    return (
        <span className={cn('inline-flex w-full items-center gap-0.5', align === 'right' ? 'justify-end' : align === 'center' ? 'justify-center' : 'justify-start')}>
            {label}
            <DataTableSortIcon direction={sortDirection} />
        </span>
    );
}

export function DataTable<TData>(props: DataTableProps<TData>) {
    const {
        data,
        columns,
        virtualizeRows,
        getRowId,
        loading = false,
        loadingVariant = 'text',
        skeletonRowCount = 8,
        empty,
        emptyCellClassName,
        emptyContentClassName,
        toolbar,
        footer,
        stickyHeader = true,
        fixedHeader = false,
        maxBodyHeight,
        minTableWidth,
        bordered = true,
        withColumnBorders = false,
        surface = true,
        hoverable = true,
        rowClassName,
        onRowClick,
        onCellClick,
        expandable,
        pagination,
        sorting,
        defaultSorting,
        onSortingChange,
        manualSorting = false,
        className,
        tableClassName,
        bodyClassName,
    } = props;
    const virtualizeRowsEnabled = Boolean(virtualizeRows);

    const [internalSorting, setInternalSorting] = useState<SortingState>(defaultSorting ?? []);
    const resolvedSorting = sorting ?? internalSorting;
    const onResolvedSortingChange: OnChangeFn<SortingState> = (updater) => {
        const next = typeof updater === 'function' ? updater(resolvedSorting) : updater;
        if (onSortingChange) {
            onSortingChange(next);
        } else if (sorting === undefined) {
            setInternalSorting(next);
        }
    };

    const [internalExpanded, setInternalExpanded] = useState<ExpandedState>({});
    const expanded = expandable?.expanded ?? internalExpanded;
    const onExpandedChange: OnChangeFn<ExpandedState> = (updater) => {
        const next = typeof updater === 'function' ? updater(expanded) : updater;
        if (expandable?.onExpandedChange) {
            expandable.onExpandedChange(next);
        } else {
            setInternalExpanded(next);
        }
    };

    const resolvedColumns = useMemo<ColumnDef<TData, unknown>[]>(() => {
        if (!expandable || expandable.hideExpandColumn) return columns;
        const hasExpandCol = columns.some((col) => col.id === EXPAND_COLUMN_ID);
        if (hasExpandCol) return columns;
        return [createExpandColumn<TData>(), ...columns];
    }, [columns, expandable]);
    const scrollContainerRef = useRef<HTMLDivElement>(null);
    const tableRef = useRef<HTMLTableElement>(null);
    const virtualRowHeights = useRef(new Map<string, number>());
    const virtualRowElements = useRef(new Map<string, HTMLTableRowElement>());
    const virtualRowRefCallbacks = useRef(new Map<string, (node: HTMLTableRowElement | null) => void>());
    const virtualRowObserver = useRef<ResizeObserver>();
    const [virtualScroll, setVirtualScroll] = useState({ top: 0, height: 0 });
    const [virtualRowVersion, setVirtualRowVersion] = useState(0);
    const [hasHorizontalOverflow, setHasHorizontalOverflow] = useState(false);
    const [scrollViewportWidth, setScrollViewportWidth] = useState(0);
    const [hasScrollableContentToLeft, setHasScrollableContentToLeft] = useState(false);
    const [hasScrollableContentToRight, setHasScrollableContentToRight] = useState(false);

    useLayoutEffect(() => {
        const scrollContainer = scrollContainerRef.current;
        const tableElement = tableRef.current;
        if (!scrollContainer || !tableElement) return undefined;

        const updateScrollState = () => {
            const maxScrollLeft = scrollContainer.scrollWidth - scrollContainer.clientWidth;
            setHasHorizontalOverflow(maxScrollLeft > 0);
            setScrollViewportWidth(scrollContainer.clientWidth);
            setHasScrollableContentToLeft(scrollContainer.scrollLeft > 0);
            setHasScrollableContentToRight(scrollContainer.scrollLeft < maxScrollLeft - 1);
            if (virtualizeRowsEnabled) {
                const next = { top: scrollContainer.scrollTop, height: scrollContainer.clientHeight };
                setVirtualScroll((current) => current.top === next.top && current.height === next.height ? current : next);
            }
        };

        updateScrollState();
        scrollContainer.addEventListener('scroll', updateScrollState, { passive: true });
        const observer = new ResizeObserver(updateScrollState);
        observer.observe(scrollContainer);
        observer.observe(tableElement);
        return () => {
            scrollContainer.removeEventListener('scroll', updateScrollState);
            observer.disconnect();
        };
    }, [virtualizeRowsEnabled]);

    const headerScrollRef = useRef<HTMLDivElement>(null);
    const [scrollbarWidth, setScrollbarWidth] = useState(0);
    useLayoutEffect(() => {
        const scrollContainer = scrollContainerRef.current;
        if (!fixedHeader || !scrollContainer) return undefined;
        const sync = () => {
            setScrollbarWidth(Math.max(0, scrollContainer.offsetWidth - scrollContainer.clientWidth));
            if (headerScrollRef.current) headerScrollRef.current.scrollLeft = scrollContainer.scrollLeft;
        };
        sync();
        scrollContainer.addEventListener('scroll', sync, { passive: true });
        const observer = new ResizeObserver(sync);
        observer.observe(scrollContainer);
        if (tableRef.current) observer.observe(tableRef.current);
        return () => {
            scrollContainer.removeEventListener('scroll', sync);
            observer.disconnect();
        };
    }, [fixedHeader]);

    useLayoutEffect(() => {
        if (!virtualizeRowsEnabled || typeof ResizeObserver === 'undefined') return undefined;
        const observer = new ResizeObserver((entries) => {
            let changed = false;
            for (const entry of entries) {
                const row = entry.target as HTMLTableRowElement;
                const rowId = row.dataset.dtVirtualRowId;
                if (!rowId) continue;
                const height = row.getBoundingClientRect().height;
                if (height <= 0) continue;
                const previous = virtualRowHeights.current.get(rowId);
                if (previous === undefined || Math.abs(previous - height) > 0.5) {
                    virtualRowHeights.current.set(rowId, height);
                    changed = true;
                }
            }
            if (changed) setVirtualRowVersion((version) => version + 1);
        });
        virtualRowObserver.current = observer;
        for (const row of virtualRowElements.current.values()) observer.observe(row);
        return () => {
            observer.disconnect();
            virtualRowObserver.current = undefined;
        };
    }, [virtualizeRowsEnabled]);

    const getVirtualRowRef = (rowId: string) => {
        let callback = virtualRowRefCallbacks.current.get(rowId);
        if (!callback) {
            callback = (node) => {
                const previous = virtualRowElements.current.get(rowId);
                if (previous && previous !== node) virtualRowObserver.current?.unobserve(previous);
                if (!node) {
                    virtualRowElements.current.delete(rowId);
                    virtualRowRefCallbacks.current.delete(rowId);
                    return;
                }
                node.dataset.dtVirtualRowId = rowId;
                virtualRowElements.current.set(rowId, node);
                virtualRowObserver.current?.observe(node);
            };
            virtualRowRefCallbacks.current.set(rowId, callback);
        }
        return callback;
    };

    const table = useReactTable({
        data,
        columns: resolvedColumns,
        state: {
            expanded: expandable ? expanded : {},
            sorting: resolvedSorting,
        },
        onExpandedChange: expandable ? onExpandedChange : undefined,
        onSortingChange: onResolvedSortingChange,
        getRowId: getRowId
            ? (originalRow, index) => getRowId(originalRow, index)
            : undefined,
        getCoreRowModel: getCoreRowModel(),
        getSortedRowModel: manualSorting ? undefined : getSortedRowModel(),
        manualSorting,
        getExpandedRowModel: expandable ? getExpandedRowModel() : undefined,
        getRowCanExpand: expandable
            ? (row) => (expandable.getCanExpand ? expandable.getCanExpand(row.original) : true)
            : undefined,
    });

    const stickyOffsets = useMemo(
        () => computeStickyOffsets(table),
        // table identity changes each render; offsets depend on column defs
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [resolvedColumns],
    );
    const rows = table.getRowModel().rows;
    const leafColumnCount = table.getVisibleLeafColumns().length;
    const estimatedRowHeight = Math.max(1, virtualizeRows?.estimatedRowHeight ?? 44);
    const virtualRowOverscan = Math.max(0, virtualizeRows?.overscan ?? 6);
    const virtualRowThreshold = Math.max(0, virtualizeRows?.threshold ?? 80);
    const canVirtualizeRows = Boolean(virtualizeRows)
        && rows.length >= virtualRowThreshold
        && !expandable
        && !table.getVisibleLeafColumns().some((column) => Boolean(column.columnDef.meta?.rowSpan));
    const virtualWindow = useMemo(() => canVirtualizeRows
        ? getVirtualRowWindow(
            rows.map((row) => row.id),
            virtualRowHeights.current,
            virtualScroll.top,
            virtualScroll.height,
            estimatedRowHeight,
            virtualRowOverscan,
        )
        : undefined,
    [canVirtualizeRows, estimatedRowHeight, rows, virtualRowOverscan, virtualRowVersion, virtualScroll]);

    const spanMaps = useMemo(
        () => buildSpanMaps(rows, (row) => row.getVisibleCells()),
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [data, resolvedColumns, rows.length],
    );

    const paginationProps = resolvePagination(pagination);
    const scrollStyle: CSSProperties = {};
    if (maxBodyHeight !== undefined) {
        scrollStyle.maxHeight = toCssSize(maxBodyHeight);
    }

    const tableStyle: CSSProperties = {};
    if (minTableWidth !== undefined) {
        tableStyle.minWidth = toCssSize(minTableWidth);
    }

    const resolveRowClassName = (row: Row<TData>) => {
        const base = tableRowVariants({
            clickable: Boolean(onRowClick),
            expanded: row.getIsExpanded(),
            hoverable,
        });
        const extra = typeof rowClassName === 'function' ? rowClassName(row) : rowClassName;
        return cn(base, extra);
    };

    const handleRowClick = (row: Row<TData>, event: MouseEvent<HTMLTableRowElement>) => {
        if (!onRowClick) return;
        // Ignore clicks that originated from a cell which already handled row click via cell path
        // (we fire row click from cell handler; native bubble would double-fire — cells stop after protocol)
        if ((event.target as HTMLElement).closest('[data-dt-cell="true"]')) {
            return;
        }
        onRowClick({ row, event });
    };

    const renderBody = () => {
        if (loading && data.length === 0) {
            if (loadingVariant === 'skeleton') {
                const skeletonColumns = table.getVisibleLeafColumns();
                return Array.from({ length: Math.max(skeletonRowCount, 1) }, (_, rowIndex) => (
                    <tr key={`dt-skeleton-${rowIndex}`} data-dt-skeleton-row="true" className="pointer-events-none">
                        {skeletonColumns.map((column) => {
                            const meta = column.columnDef.meta;
                            const sticky = getStickyStyle(stickyOffsets.get(column.id));
                            return (
                                <td
                                    key={column.id}
                                    data-dt-cell="true"
                                    className={cn(
                                        tableBodyCellVariants({
                                            align: meta?.align ?? 'left',
                                            ellipsis: Boolean(meta?.ellipsis),
                                            nowrap: Boolean(meta?.nowrap),
                                            stickySide: sticky?.side ?? 'none',
                                            // 骨架行不画行分割线：占位阶段的横线会读成「已有数据」，
                                            // 行高与列宽仍与真实行一致，数据到位时不跳布局
                                            bordered: false,
                                            surface,
                                        }),
                                    )}
                                    style={{
                                        ...buildWidthStyle(meta),
                                        ...sticky?.style,
                                    }}
                                >
                                    <Skeleton h={22} w="100%" />
                                </td>
                            );
                        })}
                    </tr>
                ));
            }

            return (
                <tr data-dt-loading-row="true" className="pointer-events-none">
                    <td colSpan={Math.max(leafColumnCount, 1)} className={loadingOverlayVariants()}>
                        <div className="flex min-h-[160px] items-center justify-center gap-2"><ConcentricRing size={24} /><span>加载中…</span></div>
                    </td>
                </tr>
            );
        }

        if (!loading && data.length === 0) {
            return (
                <tr data-dt-empty-row="true" className="pointer-events-none">
                    <td
                        colSpan={Math.max(leafColumnCount, 1)}
                        className={cn(emptyStateVariants(), emptyCellClassName)}
                    >
                        {/* 表格比可视区宽时，空状态固定在可视区内居中，不随整表宽度偏移。 */}
                        <div
                            className={cn('flex items-center justify-center', emptyContentClassName)}
                            style={hasHorizontalOverflow ? { position: 'sticky', left: 0, width: scrollViewportWidth } : undefined}
                        >
                            {empty ?? '暂无数据'}
                        </div>
                    </td>
                </tr>
            );
        }

        const firstRenderedIndex = virtualWindow?.start ?? 0;
        const renderedRows = virtualWindow ? rows.slice(virtualWindow.start, virtualWindow.end) : rows;
        return (
            <>
                {virtualWindow && virtualWindow.top > 0 ? (
                    <tr key="dt-virtual-top" aria-hidden="true" data-dt-virtual-spacer="top">
                        <td colSpan={Math.max(leafColumnCount, 1)} style={{ height: virtualWindow.top, padding: 0, border: 0, lineHeight: 0 }} />
                    </tr>
                ) : null}
                {renderedRows.map((row, visibleIndex) => {
                    const rowIndex = firstRenderedIndex + visibleIndex;
                    const cells = row.getVisibleCells();
                    return (
                        <Fragment key={row.id}>
                            <tr
                                ref={virtualWindow ? getVirtualRowRef(row.id) : undefined}
                                className={resolveRowClassName(row)}
                                onClick={(event) => handleRowClick(row, event)}
                                data-row-id={row.id}
                            >
                                {cells.map((cell) => {
                                    if (isHiddenBySpan(spanMaps, rowIndex, cell.column.id)) {
                                        return null;
                                    }

                                    const meta = cell.column.columnDef.meta;
                                    const ctx = cell.getContext();
                                    const sticky = getStickyStyle(stickyOffsets.get(cell.column.id));
                                    const edge = isEdgeStickyColumn(stickyOffsets, cell.column.id);
                                    const colSpan = getColSpan(spanMaps, rowIndex, cell.column.id);
                                    const rowSpan = getRowSpan(spanMaps, rowIndex, cell.column.id);
                                    // 固定表头模式列宽统一由 colgroup 决定；跨列单元格（如分组行）不能再带单列宽度，否则会把整表列宽撑偏。
                                    const widthStyle = fixedHeader && colSpan !== undefined && colSpan > 1 ? undefined : buildWidthStyle(meta);
                                    const cellExtra =
                                        typeof meta?.cellClassName === 'function'
                                            ? meta.cellClassName(ctx)
                                            : meta?.cellClassName;

                                    return (
                                        <td
                                            key={cell.id}
                                            data-dt-cell="true"
                                            colSpan={colSpan}
                                            rowSpan={rowSpan}
                                            className={cn(
                                                tableBodyCellVariants({
                                                    align: meta?.align ?? 'left',
                                                    ellipsis: Boolean(meta?.ellipsis),
                                                    nowrap: Boolean(meta?.nowrap),
                                                    stickySide: sticky?.side ?? 'none',
                                                    bordered,
                                                    withColumnBorders,
                                                    hoverable,
                                                    surface,
                                                }),
                                                hasHorizontalOverflow && hasScrollableContentToRight && sticky && edge.isLastLeft ? stickyEdgeShadowLeft : null,
                                                hasHorizontalOverflow && hasScrollableContentToLeft && sticky && edge.isFirstRight ? stickyEdgeShadowRight : null,
                                                cellExtra,
                                            )}
                                            style={{
                                                ...widthStyle,
                                                ...sticky?.style,
                                            }}
                                            onClick={(event) => {
                                                handleDataTableCellClick({
                                                    row,
                                                    cell,
                                                    event,
                                                    onCellClick,
                                                    onRowClick,
                                                });
                                            }}
                                        >
                                            {flexRender(cell.column.columnDef.cell, ctx)}
                                        </td>
                                    );
                                })}
                            </tr>
                            {expandable && row.getIsExpanded() ? (
                                <tr data-expanded-for={row.id}>
                                    <td
                                        colSpan={Math.max(leafColumnCount, 1)}
                                        className={expandedRowCellVariants({ bordered, surface })}
                                    >
                                        {expandable.renderExpanded(row)}
                                    </td>
                                </tr>
                            ) : null}
                        </Fragment>
                    );
                })}
                {virtualWindow && virtualWindow.bottom > 0 ? (
                    <tr key="dt-virtual-bottom" aria-hidden="true" data-dt-virtual-spacer="bottom">
                        <td colSpan={Math.max(leafColumnCount, 1)} style={{ height: virtualWindow.bottom, padding: 0, border: 0, lineHeight: 0 }} />
                    </tr>
                ) : null}
            </>
        );
    };

    const renderColGroup = (inFixedHeader: boolean) => (
        <colgroup>
            {table.getVisibleLeafColumns().map((column) => {
                const width = column.columnDef.meta?.width;
                return <col key={column.id} style={width !== undefined ? { width: toCssSize(width) } : undefined} />;
            })}
            {inFixedHeader && scrollbarWidth > 0 ? <col style={{ width: scrollbarWidth }} /> : null}
        </colgroup>
    );

    const renderHeaderRows = (inFixedHeader: boolean) => (
        <>
                        {table.getHeaderGroups().map((headerGroup) => (
                                    <tr key={headerGroup.id}>
                                        {headerGroup.headers.map((header) => {
                                            const meta = header.column.columnDef.meta;
                                            const sticky = getStickyStyle(stickyOffsets.get(header.column.id));
                                            const edge = isEdgeStickyColumn(stickyOffsets, header.column.id);
                                            const widthStyle = buildWidthStyle(meta);
                                            const align = meta?.headerAlign ?? meta?.align ?? 'left';
        
                                            return (
                                                <th
                                                    key={header.id}
                                                    colSpan={header.colSpan}
                                                    className={cn(
                                                        tableHeaderCellVariants({
                                                            align,
                                                            stickyHeader: stickyHeader && !fixedHeader,
                                                            stickySide: sticky?.side ?? 'none',
                                                            bordered,
                                                            withColumnBorders,
                                                            surface,
                                                        }),
                                                        hasHorizontalOverflow && hasScrollableContentToRight && sticky && edge.isLastLeft ? stickyEdgeShadowLeft : null,
                                                        hasHorizontalOverflow && hasScrollableContentToLeft && sticky && edge.isFirstRight ? stickyEdgeShadowRight : null,
                                                        meta?.headerClassName,
                                                    )}
                                                    style={{
                                                        ...widthStyle,
                                                        ...sticky?.style,
                                                        // 独立表头多出滚动条占位格，右侧固定列向左让出同样宽度，与内容列对齐。
                                                        ...(inFixedHeader && sticky?.side === 'right' ? { right: (sticky.style.right ?? 0) + scrollbarWidth } : null),
                                                    }}
                                                >
                                                    {header.isPlaceholder
                                                        ? null
                                                        : header.column.getCanSort() ? (
                                                            <button
                                                                type="button"
                                                                aria-sort={header.column.getIsSorted() === 'asc' ? 'ascending' : header.column.getIsSorted() === 'desc' ? 'descending' : undefined}
                                                                className={cn(
                                                                    'm-0 inline-flex w-full border-0 bg-transparent p-0 text-inherit outline-none',
                                                                    'cursor-pointer',
                                                                    align === 'right' ? 'justify-end' : align === 'center' ? 'justify-center' : 'justify-start',
                                                                )}
                                                                onClick={header.column.getToggleSortingHandler()}
                                                            >
                                                                <DataTableHeaderContent
                                                                    label={flexRender(header.column.columnDef.header, header.getContext())}
                                                                    canSort
                                                                    sortDirection={header.column.getIsSorted()}
                                                                    align={align}
                                                                />
                                                            </button>
                                                        ) : flexRender(header.column.columnDef.header, header.getContext())}
                                                </th>
                                            );
                                        })}
                                        {inFixedHeader && scrollbarWidth > 0 ? (
                                            <th aria-hidden="true" data-dt-scrollbar-cell="true" className={tableHeaderCellVariants({ align: 'left', stickyHeader: false, stickySide: 'none', bordered, withColumnBorders, surface })} style={{ width: scrollbarWidth, padding: 0, position: 'sticky', right: 0, zIndex: 3 }} />
                                        ) : null}
                                    </tr>
                                ))}
        </>
    );

    return (
        <div className={cn(tableShellVariants({ withToolbar: Boolean(toolbar), bordered, surface }), 'relative', className)}>
            {toolbar}
            {loading && data.length > 0 ? (
                <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
                    <ConcentricRing size={24} label="正在刷新" />
                </div>
            ) : null}

            {fixedHeader ? (
                <div ref={headerScrollRef} className="w-full shrink-0 overflow-hidden" data-dt-fixed-header="true">
                    <table className={cn(tableRootVariants(), tableClassName)} style={{ ...tableStyle, ...(minTableWidth !== undefined ? { minWidth: `calc(${toCssSize(minTableWidth)} + ${scrollbarWidth}px)` } : null) }}>
                        {renderColGroup(true)}
                        <thead>{renderHeaderRows(true)}</thead>
                    </table>
                </div>
            ) : null}

            <div
                ref={scrollContainerRef}
                className={cn(
                    tableScrollVariants({ stickyHeader }),
                    stickyHeader && maxBodyHeight === undefined
                        ? '!overflow-x-auto'
                        : null,
                    bodyClassName,
                    loading && data.length > 0 ? 'opacity-60 pointer-events-none' : null,
                )}
                style={scrollStyle}
            >
                <table ref={tableRef} className={cn(tableRootVariants(), tableClassName)} style={tableStyle}>
                    {fixedHeader ? null : <thead>{renderHeaderRows(false)}</thead>}
                    {fixedHeader ? renderColGroup(false) : null}
                    <tbody>{renderBody()}</tbody>
                </table>
            </div>

            {footer}
            {!footer && paginationProps ? <DataTablePagination pagination={paginationProps} /> : null}
        </div>
    );
}
