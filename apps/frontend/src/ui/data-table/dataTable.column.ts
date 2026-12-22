import type { AccessorFn, ColumnDef, RowData } from '@tanstack/react-table';
import type { DataTableColumnDef } from './dataTable.types';

type Align = 'left' | 'center' | 'right';

export type CreateColumnOptions<TData extends RowData> = {
    id?: string;
    header: ColumnDef<TData, unknown>['header'];
    accessorKey?: keyof TData & string;
    accessorFn?: AccessorFn<TData, unknown>;
    cell?: ColumnDef<TData, unknown>['cell'];
    width?: number | string;
    minWidth?: number;
    maxWidth?: number;
    align?: Align;
    headerAlign?: Align;
    sticky?: 'left' | 'right';
    ellipsis?: boolean;
    nowrap?: boolean;
    stopRowClick?: boolean;
    enableSorting?: boolean;
    meta?: ColumnDef<TData, unknown>['meta'];
};

/**
 * Convenience helper to build a column with common meta defaults.
 */
export function createDataTableColumn<TData extends RowData>(
    options: CreateColumnOptions<TData>,
): DataTableColumnDef<TData> {
    const {
        id,
        header,
        accessorKey,
        accessorFn,
        cell,
        width,
        minWidth,
        maxWidth,
        align,
        headerAlign,
        sticky,
        ellipsis,
        nowrap,
        stopRowClick,
        enableSorting,
        meta: extraMeta,
    } = options;

    const meta = {
        width,
        minWidth,
        maxWidth,
        align,
        headerAlign,
        sticky,
        ellipsis,
        nowrap,
        stopRowClick,
        ...extraMeta,
    };

    const base = {
        id: id ?? accessorKey,
        header,
        enableSorting: enableSorting ?? false,
        meta,
        ...(cell ? { cell } : {}),
    };

    if (accessorKey) {
        return {
            ...base,
            accessorKey,
        } as DataTableColumnDef<TData>;
    }

    if (accessorFn) {
        return {
            ...base,
            accessorFn,
        } as DataTableColumnDef<TData>;
    }

    return {
        ...base,
        id: id ?? 'column',
    } as DataTableColumnDef<TData>;
}

export function createActionColumn<TData extends RowData>(
    options: Omit<CreateColumnOptions<TData>, 'stopRowClick' | 'sticky' | 'header'> & {
        header?: CreateColumnOptions<TData>['header'];
        sticky?: 'left' | 'right';
    },
): DataTableColumnDef<TData> {
    return createDataTableColumn({
        id: options.id ?? 'actions',
        header: options.header ?? '操作',
        width: options.width ?? 160,
        align: options.align ?? 'left',
        sticky: options.sticky ?? 'right',
        stopRowClick: true,
        nowrap: true,
        cell: options.cell,
        meta: options.meta,
    });
}
