import { describe, expect, it } from 'vitest';
import { computeStickyOffsetsFromDefs } from './dataTable.sticky';

describe('dataTable.sticky', () => {
    it('accumulates left sticky offsets by column width', () => {
        const offsets = computeStickyOffsetsFromDefs([
            { id: 'name', sticky: 'left', width: 200 },
            { id: 'status', sticky: 'left', width: 100 },
            { id: 'desc', width: 300 },
            { id: 'actions', sticky: 'right', width: 120 },
        ]);

        const byId = Object.fromEntries(offsets.map((o) => [o.columnId, o]));
        expect(byId.name.side).toBe('left');
        expect(byId.name.offset).toBe(0);
        expect(byId.status.side).toBe('left');
        expect(byId.status.offset).toBe(200);
        expect(byId.actions.side).toBe('right');
        expect(byId.actions.offset).toBe(0);
    });

    it('accumulates multiple right sticky columns from the right edge', () => {
        const offsets = computeStickyOffsetsFromDefs([
            { id: 'a', width: 80 },
            { id: 'ops', sticky: 'right', width: 100 },
            { id: 'more', sticky: 'right', width: 80 },
        ]);

        const byId = Object.fromEntries(offsets.map((o) => [o.columnId, o]));
        expect(byId.more.offset).toBe(0);
        expect(byId.ops.offset).toBe(80);
    });

    it('stickyOffset escape hatch overrides auto value for that column', () => {
        const offsets = computeStickyOffsetsFromDefs([
            { id: 'name', sticky: 'left', width: 200, stickyOffset: 16 },
            { id: 'status', sticky: 'left', width: 100 },
        ]);

        const byId = Object.fromEntries(offsets.map((o) => [o.columnId, o]));
        expect(byId.name.offset).toBe(16);
        expect(byId.status.offset).toBe(200);
    });
});
