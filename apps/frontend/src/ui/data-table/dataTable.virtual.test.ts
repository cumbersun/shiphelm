import { describe, expect, it } from 'vitest';
import { getVirtualRowWindow } from './dataTable.virtual';

describe('getVirtualRowWindow', () => {
    it('uses measured heights to find the visible rows and spacer sizes', () => {
        const window = getVirtualRowWindow(
            ['a', 'b', 'c', 'd', 'e'],
            new Map([['a', 40], ['b', 80], ['c', 50]]),
            130,
            10,
            40,
            0,
        );

        expect(window).toEqual({ start: 2, end: 3, top: 120, bottom: 80, totalHeight: 250 });
    });

    it('keeps the viewport range inside the list near the end', () => {
        const window = getVirtualRowWindow(
            ['a', 'b', 'c'],
            new Map(),
            1000,
            400,
            40,
            1,
        );

        expect(window).toEqual({ start: 1, end: 3, top: 40, bottom: 0, totalHeight: 120 });
    });

    it('returns an empty window for no rows', () => {
        expect(getVirtualRowWindow([], new Map(), 0, 300, 44, 6)).toEqual({
            start: 0,
            end: 0,
            top: 0,
            bottom: 0,
            totalHeight: 0,
        });
    });
});
