import { describe, expect, it } from 'vitest';
import type { MouseEvent } from 'react';
import type { Cell, Row } from '@tanstack/react-table';
import { handleDataTableCellClick } from './dataTable.interaction';

function createMockEvent(initialStopped = false) {
    let stopped = initialStopped;
    const event = {
        isPropagationStopped: () => stopped,
        stopPropagation: () => {
            stopped = true;
        },
    } as unknown as MouseEvent<HTMLTableCellElement>;
    return { event, isStopped: () => stopped };
}

function createMockCell(stopRowClick?: boolean) {
    return {
        column: {
            id: 'col',
            columnDef: {
                meta: stopRowClick ? { stopRowClick: true } : {},
            },
        },
    } as unknown as Cell<unknown, unknown>;
}

function createMockRow() {
    return { id: 'row-1', original: { id: 1 } } as unknown as Row<{ id: number }>;
}

describe('handleDataTableCellClick', () => {
    it('fires cell click then row click when propagation is not stopped', () => {
        const { event } = createMockEvent();
        const calls: string[] = [];

        const result = handleDataTableCellClick({
            row: createMockRow(),
            cell: createMockCell(),
            event,
            onCellClick: () => calls.push('cell'),
            onRowClick: () => calls.push('row'),
        });

        expect(calls).toEqual(['cell', 'row']);
        expect(result.cellClickFired).toBe(true);
        expect(result.rowClickFired).toBe(true);
    });

    it('does not fire row click when cell handler stops propagation', () => {
        const { event } = createMockEvent();
        const calls: string[] = [];

        handleDataTableCellClick({
            row: createMockRow(),
            cell: createMockCell(),
            event,
            onCellClick: ({ event: e }) => {
                calls.push('cell');
                e.stopPropagation();
            },
            onRowClick: () => calls.push('row'),
        });

        expect(calls).toEqual(['cell']);
    });

    it('meta.stopRowClick blocks row click even without handler stopPropagation', () => {
        const { event, isStopped } = createMockEvent();
        const calls: string[] = [];

        handleDataTableCellClick({
            row: createMockRow(),
            cell: createMockCell(true),
            event,
            onCellClick: () => calls.push('cell'),
            onRowClick: () => calls.push('row'),
        });

        expect(calls).toEqual(['cell']);
        expect(isStopped()).toBe(true);
    });

    it('row click only when onRowClick provided', () => {
        const { event } = createMockEvent();
        const result = handleDataTableCellClick({
            row: createMockRow(),
            cell: createMockCell(),
            event,
            onCellClick: () => undefined,
        });

        expect(result.cellClickFired).toBe(true);
        expect(result.rowClickFired).toBe(false);
    });
});
