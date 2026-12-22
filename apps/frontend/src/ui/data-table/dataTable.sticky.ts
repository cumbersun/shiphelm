import type { Column, Header, RowData, Table } from '@tanstack/react-table';
import type { StickyColumnOffset, StickySide } from './dataTable.types';
import { parseWidthPx } from './dataTable.utils';

function columnWidthPx<TData extends RowData>(column: Column<TData, unknown>): number {
    const meta = column.columnDef.meta;
    if (meta?.stickyOffset !== undefined && meta.sticky) {
        // width still needed for subsequent columns; stickyOffset is the final left/right value
    }
    if (meta?.width !== undefined) {
        return parseWidthPx(meta.width, column.getSize?.() ?? 120);
    }
    if (meta?.minWidth !== undefined) {
        return meta.minWidth;
    }
    return column.getSize?.() ?? 120;
}

/**
 * Compute sticky left/right offsets for leaf columns.
 * Manual meta.stickyOffset overrides the auto-calculated value for that column only.
 */
export function computeStickyOffsets<TData extends RowData>(
    table: Table<TData>,
): Map<string, StickyColumnOffset> {
    const leafColumns = table.getVisibleLeafColumns();
    const result = new Map<string, StickyColumnOffset>();

    const leftColumns = leafColumns.filter((col) => col.columnDef.meta?.sticky === 'left');
    let leftAccum = 0;
    for (const col of leftColumns) {
        const meta = col.columnDef.meta;
        const offset = meta?.stickyOffset !== undefined ? meta.stickyOffset : leftAccum;
        result.set(col.id, { columnId: col.id, side: 'left', offset });
        leftAccum += columnWidthPx(col);
    }

    const rightColumns = leafColumns.filter((col) => col.columnDef.meta?.sticky === 'right');
    let rightAccum = 0;
    // right sticky offsets accumulate from the right edge
    for (let i = rightColumns.length - 1; i >= 0; i -= 1) {
        const col = rightColumns[i]!;
        const meta = col.columnDef.meta;
        const offset = meta?.stickyOffset !== undefined ? meta.stickyOffset : rightAccum;
        result.set(col.id, { columnId: col.id, side: 'right', offset });
        rightAccum += columnWidthPx(col);
    }

    return result;
}

export function getStickyStyle(
    offset: StickyColumnOffset | undefined,
): { side: StickySide; style: { left?: number; right?: number } } | undefined {
    if (!offset) return undefined;
    if (offset.side === 'left') {
        return { side: 'left', style: { left: offset.offset } };
    }
    return { side: 'right', style: { right: offset.offset } };
}

export function isEdgeStickyColumn(
    offsets: Map<string, StickyColumnOffset>,
    columnId: string,
): { isLastLeft: boolean; isFirstRight: boolean } {
    const left = [...offsets.values()].filter((o) => o.side === 'left');
    const right = [...offsets.values()].filter((o) => o.side === 'right');
    const lastLeft = left.length > 0 ? left[left.length - 1]!.columnId : null;
    const firstRight = right.length > 0 ? right[0]!.columnId : null;
    return {
        isLastLeft: lastLeft === columnId,
        isFirstRight: firstRight === columnId,
    };
}

/** Helper for tests: compute offsets from a flat column meta list */
export function computeStickyOffsetsFromDefs(
    columns: Array<{ id: string; sticky?: StickySide; width?: number | string; stickyOffset?: number }>,
): StickyColumnOffset[] {
    const result: StickyColumnOffset[] = [];

    let leftAccum = 0;
    for (const col of columns.filter((c) => c.sticky === 'left')) {
        const offset = col.stickyOffset !== undefined ? col.stickyOffset : leftAccum;
        result.push({ columnId: col.id, side: 'left', offset });
        leftAccum += parseWidthPx(col.width, 120);
    }

    const rightCols = columns.filter((c) => c.sticky === 'right');
    let rightAccum = 0;
    for (let i = rightCols.length - 1; i >= 0; i -= 1) {
        const col = rightCols[i]!;
        const offset = col.stickyOffset !== undefined ? col.stickyOffset : rightAccum;
        result.push({ columnId: col.id, side: 'right', offset });
        rightAccum += parseWidthPx(col.width, 120);
    }

    return result;
}

export function headerStickySide<TData extends RowData>(
    header: Header<TData, unknown>,
): StickySide | undefined {
    return header.column.columnDef.meta?.sticky;
}
