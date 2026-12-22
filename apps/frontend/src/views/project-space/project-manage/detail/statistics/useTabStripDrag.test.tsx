import { describe, expect, it } from 'vitest';
import { tabDropThresholds, tabScrollSpeed } from './useTabStripDrag';

describe('horizontal tab dragging', () => {
    it('scrolls faster near either boundary and stops in the middle, including in a narrow strip', () => {
        for (const width of [120, 600]) {
            expect(tabScrollSpeed(width / 2, width)).toBeCloseTo(0);
            expect(tabScrollSpeed(2, width)).toBeLessThan(tabScrollSpeed(12, width));
            expect(tabScrollSpeed(width - 2, width)).toBeCloseTo(-tabScrollSpeed(2, width));
            expect(tabScrollSpeed(-20, width)).toBe(tabScrollSpeed(0, width));
        }
    });

    it('chooses the nearest real drop slot for unequal widths, respecting the pinned prefix and tab gap', () => {
        // A 160px tab can land with its center at 210, 274 or 398.
        const thresholds = tabDropThresholds(130, 160, [60, 120], 4);
        expect(thresholds).toEqual([242, 336]);
        const slot = (x: number) => thresholds.filter((threshold) => x > threshold).length;
        expect([0, 241, 243, 335, 337, 650].map(slot)).toEqual([0, 0, 1, 1, 2, 2]);
    });
});
