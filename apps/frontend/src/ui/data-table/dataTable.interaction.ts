import type { MouseEvent } from 'react';
import type { Cell, Row } from '@tanstack/react-table';
import type { DataTableCellClickEvent, DataTableRowClickEvent } from './dataTable.types';

/**
 * Handle body cell click according to design §8:
 * 1. onCellClick
 * 2. if stopped or meta.stopRowClick → no row click
 * 3. else onRowClick
 *
 * Pure helper so unit tests can lock the protocol without DOM.
 */
export function handleDataTableCellClick<TData>(params: {
    row: Row<TData>;
    cell: Cell<TData, unknown>;
    event: MouseEvent<HTMLTableCellElement>;
    onCellClick?: (ctx: DataTableCellClickEvent<TData>) => void;
    onRowClick?: (ctx: DataTableRowClickEvent<TData>) => void;
}): { rowClickFired: boolean; cellClickFired: boolean } {
    const { row, cell, event, onCellClick, onRowClick } = params;
    let cellClickFired = false;
    let rowClickFired = false;

    if (onCellClick) {
        onCellClick({ row, cell, event });
        cellClickFired = true;
    }

    const stopByMeta = cell.column.columnDef.meta?.stopRowClick === true;
    if (stopByMeta && !event.isPropagationStopped()) {
        event.stopPropagation();
    }

    if (event.isPropagationStopped()) {
        return { rowClickFired, cellClickFired };
    }

    if (onRowClick) {
        // Row handler uses the same mouse event; cast is safe for protocol tests / DOM bubble path
        onRowClick({
            row,
            event: event as unknown as MouseEvent<HTMLTableRowElement>,
        });
        rowClickFired = true;
    }

    return { rowClickFired, cellClickFired };
}
