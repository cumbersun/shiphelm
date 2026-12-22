import { describe, expect, it } from 'vitest';
import { buildSpanMapsFromMatrix, getColSpan, getRowSpan, isHiddenBySpan } from './dataTable.span';

describe('dataTable.span', () => {
    it('colSpan hides following cells on the same row', () => {
        const maps = buildSpanMapsFromMatrix([
            [
                { id: 'a', colSpan: 2 },
                { id: 'b' },
                { id: 'c' },
            ],
        ]);

        expect(getColSpan(maps, 0, 'a')).toBe(2);
        expect(isHiddenBySpan(maps, 0, 'b')).toBe(true);
        expect(isHiddenBySpan(maps, 0, 'c')).toBe(false);
        expect(isHiddenBySpan(maps, 0, 'a')).toBe(false);
    });

    it('rowSpan hides cells in subsequent rows of the same column', () => {
        const maps = buildSpanMapsFromMatrix([
            [
                { id: 'a', rowSpan: 2 },
                { id: 'b' },
            ],
            [
                { id: 'a' },
                { id: 'b' },
            ],
        ]);

        expect(getRowSpan(maps, 0, 'a')).toBe(2);
        expect(isHiddenBySpan(maps, 1, 'a')).toBe(true);
        expect(isHiddenBySpan(maps, 1, 'b')).toBe(false);
    });

    it('rowSpan + colSpan covers a rectangle', () => {
        const maps = buildSpanMapsFromMatrix([
            [
                { id: 'a', colSpan: 2, rowSpan: 2 },
                { id: 'b' },
                { id: 'c' },
            ],
            [
                { id: 'a' },
                { id: 'b' },
                { id: 'c' },
            ],
        ]);

        expect(isHiddenBySpan(maps, 0, 'b')).toBe(true);
        expect(isHiddenBySpan(maps, 1, 'a')).toBe(true);
        expect(isHiddenBySpan(maps, 1, 'b')).toBe(true);
        expect(isHiddenBySpan(maps, 0, 'c')).toBe(false);
        expect(isHiddenBySpan(maps, 1, 'c')).toBe(false);
    });

    it('already-hidden cells are not treated as new anchors', () => {
        const maps = buildSpanMapsFromMatrix([
            [
                { id: 'a', colSpan: 2 },
                { id: 'b', colSpan: 2 },
                { id: 'c' },
            ],
        ]);

        expect(isHiddenBySpan(maps, 0, 'b')).toBe(true);
        expect(isHiddenBySpan(maps, 0, 'c')).toBe(false);
    });
});
