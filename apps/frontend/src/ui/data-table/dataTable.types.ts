import type { MouseEvent, ReactNode } from 'react';
import type { PaginationProps } from '@gate/gate-ui';
import type {
    Cell,
    CellContext,
    ColumnDef,
    ExpandedState,
    OnChangeFn,
    Row,
    SortingState,
    RowData,
} from '@tanstack/react-table';

declare module '@tanstack/react-table' {
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    interface ColumnMeta<TData extends RowData, TValue> {
        width?: number | string;
        minWidth?: number;
        maxWidth?: number;

        align?: 'left' | 'center' | 'right';
        headerAlign?: 'left' | 'center' | 'right';

        sticky?: 'left' | 'right';
        /** Escape hatch only; prefer auto offset from dataTable.sticky.ts */
        stickyOffset?: number;

        ellipsis?: boolean;
        nowrap?: boolean;

        cellClassName?: string | ((ctx: CellContext<TData, TValue>) => string);
        headerClassName?: string;

        /** When true, cell click does not bubble to onRowClick */
        stopRowClick?: boolean;

        colSpan?: (ctx: CellContext<TData, TValue>) => number;
        rowSpan?: (ctx: CellContext<TData, TValue>) => number;
    }
}

export type DataTableColumnDef<TData> = ColumnDef<TData, unknown>;

export type DataTableRowClickEvent<TData> = {
    row: Row<TData>;
    event: MouseEvent<HTMLTableRowElement>;
};

export type DataTableCellClickEvent<TData, TValue = unknown> = {
    row: Row<TData>;
    cell: Cell<TData, TValue>;
    event: MouseEvent<HTMLTableCellElement>;
};

export type DataTableExpandableConfig<TData> = {
    getCanExpand?: (row: TData) => boolean;
    renderExpanded: (row: Row<TData>) => ReactNode;
    expanded?: ExpandedState;
    onExpandedChange?: (state: ExpandedState) => void;
    /** 不插入默认的展开列；由业务列自己放展开按钮（调用 row.toggleExpanded）。 */
    hideExpandColumn?: boolean;
};

export type DataTableProps<TData> = {
    data: TData[];
    columns: DataTableColumnDef<TData>[];

    /** Render only rows near the scroll viewport. Requires rows without rowSpan or expanded detail rows. */
    virtualizeRows?: {
        estimatedRowHeight?: number;
        overscan?: number;
        threshold?: number;
    };

    getRowId?: (row: TData, index: number) => string;

    loading?: boolean;
    /**
     * 首屏（无数据）加载态的呈现方式。
     * 'text' 为历史默认的居中「加载中…」文案；'skeleton' 渲染与真实行等高、按列宽对齐的骨架行，
     * 数据到位时不跳布局。有数据的刷新态不受影响，仍是整体半透明。
     */
    loadingVariant?: 'text' | 'skeleton';
    /** loadingVariant 为 'skeleton' 时渲染的占位行数 */
    skeletonRowCount?: number;
    empty?: ReactNode;
    emptyCellClassName?: string;
    emptyContentClassName?: string;

    toolbar?: ReactNode;
    footer?: ReactNode;

    stickyHeader?: boolean;
    /**
     * 表头放在滚动区外（同需求管理 antd 表格）：竖向滚动条只出现在内容区，表头右端与工具栏对齐；
     * 表头补一个滚动条宽度的占位格，横向滚动与内容同步。
     */
    fixedHeader?: boolean;
    maxBodyHeight?: number | string;
    minTableWidth?: number | string;

    bordered?: boolean;
    withColumnBorders?: boolean;
    surface?: boolean;
    hoverable?: boolean;

    rowClassName?: string | ((row: Row<TData>) => string | undefined);

    onRowClick?: (ctx: DataTableRowClickEvent<TData>) => void;
    onCellClick?: (ctx: DataTableCellClickEvent<TData>) => void;

    expandable?: DataTableExpandableConfig<TData>;

    sorting?: SortingState;
    defaultSorting?: SortingState;
    onSortingChange?: OnChangeFn<SortingState>;
    manualSorting?: boolean;

    /**
     * Gate UI Pagination props passthrough.
     * `total` means total page count, not total item count.
     */
    pagination?: boolean | PaginationProps;

    className?: string;
    tableClassName?: string;
    bodyClassName?: string;
};

export type StickySide = 'left' | 'right';

export type StickyColumnOffset = {
    columnId: string;
    side: StickySide;
    offset: number;
};

export type SpanCellKey = `${number}:${string}`;

export type SpanMaps = {
    /** Cells covered by another cell's rowspan/colspan — skip rendering */
    hidden: Set<SpanCellKey>;
    /** Explicit span attributes for anchor cells */
    colSpan: Map<SpanCellKey, number>;
    rowSpan: Map<SpanCellKey, number>;
};
