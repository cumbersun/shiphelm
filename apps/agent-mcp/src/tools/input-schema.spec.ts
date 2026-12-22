import { describe, expect, it } from 'vitest';
import { boundedText, stableId, unicodeText, uniqueIdArray } from './input-schema';

describe('shared write input schemas', () => {
    it('delegates identifier length, cardinality, and uniqueness rules to the backend', () => {
        expect(stableId.safeParse('x'.repeat(129)).success).toBe(true);
        expect(uniqueIdArray({ min: 1 }).safeParse(['u1', 'u1']).success).toBe(true);
        expect(uniqueIdArray().safeParse(Array.from({ length: 51 }, (_, i) => `u${i}`)).success).toBe(true);
        expect(uniqueIdArray({ max: 50 }).safeParse(Array.from({ length: 51 }, (_, i) => `u${i}`)).success).toBe(true);
    });

    it('delegates text length rules to the backend', () => {
        expect(boundedText(2).safeParse('😀😀').success).toBe(true);
        expect(boundedText(2).safeParse('😀😀😀').success).toBe(true);
        expect(unicodeText(2).safeParse('😀😀').success).toBe(true);
        expect(unicodeText(2).safeParse('😀😀😀').success).toBe(true);
    });
});
