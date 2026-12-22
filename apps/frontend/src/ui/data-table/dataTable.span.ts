import type { Cell, CellContext, Row, RowData } from '@tanstack/react-table';
import type { SpanCellKey, SpanMaps } from './dataTable.types';
import { spanCellKey } from './dataTable.utils';

function makeEmptySpanMaps(): SpanMaps {
    return {
        hidden: new Set(),
        colSpan: new Map(),
        rowSpan: new Map(),
    };
}

/**
 * Pre-compute rowSpan / colSpan maps for body cells.
 * Anchor cells declare span via meta.rowSpan / meta.colSpan; covered cells are marked hidden.
 */
export function buildSpanMaps<TData extends RowData>(
    rows: Array<Row<TData>>,
    getVisibleCells: (row: Row<TData>) => Array<Cell<TData, unknown>>,
): SpanMaps {
    const maps = makeEmptySpanMaps();
    if (rows.length === 0) return maps;

    const columnIds =
        rows[0] !== undefined ? getVisibleCells(rows[0]).map((cell) => cell.column.id) : [];

    for (let rowIndex = 0; rowIndex < rows.length; rowIndex += 1) {
        const row = rows[rowIndex]!;
        const cells = getVisibleCells(row);

        for (let colIndex = 0; colIndex < cells.length; colIndex += 1) {
            const cell = cells[colIndex]!;
            const key = spanCellKey(rowIndex, cell.column.id);
            if (maps.hidden.has(key)) continue;

            const ctx = cell.getContext() as CellContext<TData, unknown>;
            const meta = cell.column.columnDef.meta;
            const colSpanRaw = meta?.colSpan?.(ctx) ?? 1;
            const rowSpanRaw = meta?.rowSpan?.(ctx) ?? 1;
            const colSpan = Math.max(1, Math.floor(colSpanRaw));
            const rowSpan = Math.max(1, Math.floor(rowSpanRaw));

            if (colSpan > 1) {
                maps.colSpan.set(key, colSpan);
                for (let c = 1; c < colSpan; c += 1) {
                    const coveredColId = columnIds[colIndex + c];
                    if (!coveredColId) break;
                    maps.hidden.add(spanCellKey(rowIndex, coveredColId));
                }
            }

            if (rowSpan > 1) {
                maps.rowSpan.set(key, rowSpan);
                for (let r = 1; r < rowSpan; r += 1) {
                    const coveredRowIndex = rowIndex + r;
                    if (coveredRowIndex >= rows.length) break;
                    maps.hidden.add(spanCellKey(coveredRowIndex, cell.column.id));
                    // When both colSpan and rowSpan apply, cover the rectangle
                    if (colSpan > 1) {
                        for (let c = 1; c < colSpan; c += 1) {
                            const coveredColId = columnIds[colIndex + c];
                            if (!coveredColId) break;
                            maps.hidden.add(spanCellKey(coveredRowIndex, coveredColId));
                        }
                    }
                }
            }
        }
    }

    return maps;
}

export function isHiddenBySpan(maps: SpanMaps, rowIndex: number, columnId: string): boolean {
    return maps.hidden.has(spanCellKey(rowIndex, columnId));
}

export function getColSpan(maps: SpanMaps, rowIndex: number, columnId: string): number | undefined {
    return maps.colSpan.get(spanCellKey(rowIndex, columnId));
}

export function getRowSpan(maps: SpanMaps, rowIndex: number, columnId: string): number | undefined {
    return maps.rowSpan.get(spanCellKey(rowIndex, columnId));
}

/** Test helper: build maps from a matrix of { colSpan?, rowSpan? } declarations */
export function buildSpanMapsFromMatrix(
    matrix: Array<Array<{ id: string; colSpan?: number; rowSpan?: number }>>,
): SpanMaps {
    const maps = makeEmptySpanMaps();
    if (matrix.length === 0) return maps;

    const columnIds = matrix[0]!.map((cell) => cell.id);

    for (let rowIndex = 0; rowIndex < matrix.length; rowIndex += 1) {
        const row = matrix[rowIndex]!;
        for (let colIndex = 0; colIndex < row.length; colIndex += 1) {
            const cell = row[colIndex]!;
            const key = `${rowIndex}:${cell.id}` as SpanCellKey;
            if (maps.hidden.has(key)) continue;

            const colSpan = Math.max(1, Math.floor(cell.colSpan ?? 1));
            const rowSpan = Math.max(1, Math.floor(cell.rowSpan ?? 1));

            if (colSpan > 1) {
                maps.colSpan.set(key, colSpan);
                for (let c = 1; c < colSpan; c += 1) {
                    const coveredColId = columnIds[colIndex + c];
                    if (!coveredColId) break;
                    maps.hidden.add(`${rowIndex}:${coveredColId}` as SpanCellKey);
                }
            }

            if (rowSpan > 1) {
                maps.rowSpan.set(key, rowSpan);
                for (let r = 1; r < rowSpan; r += 1) {
                    const coveredRowIndex = rowIndex + r;
                    if (coveredRowIndex >= matrix.length) break;
                    maps.hidden.add(`${coveredRowIndex}:${cell.id}` as SpanCellKey);
                    if (colSpan > 1) {
                        for (let c = 1; c < colSpan; c += 1) {
                            const coveredColId = columnIds[colIndex + c];
                            if (!coveredColId) break;
                            maps.hidden.add(`${coveredRowIndex}:${coveredColId}` as SpanCellKey);
                        }
                    }
                }
            }
        }
    }

    return maps;
}
