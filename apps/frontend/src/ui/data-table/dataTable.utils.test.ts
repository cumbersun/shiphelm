import { describe, expect, it } from 'vitest';
import {
    buildWidthStyle,
    cn,
    parseWidthPx,
    spanCellKey,
    toCssSize,
} from './dataTable.utils';

describe('dataTable.utils', () => {
    it('cn joins truthy class parts', () => {
        expect(cn('a', false, undefined, null, 'b', '')).toBe('a b');
    });

    it('toCssSize formats numbers and passes strings', () => {
        expect(toCssSize(undefined)).toBeUndefined();
        expect(toCssSize(12)).toBe('12px');
        expect(toCssSize('50%')).toBe('50%');
    });

    it('buildWidthStyle maps width / min / max', () => {
        expect(buildWidthStyle(undefined)).toBeUndefined();
        expect(buildWidthStyle({ width: 120 })).toEqual({ width: '120px', minWidth: '120px' });
        expect(buildWidthStyle({ width: '10rem', minWidth: 80, maxWidth: 200 })).toEqual({
            width: '10rem',
            minWidth: '80px',
            maxWidth: '200px',
        });
        expect(buildWidthStyle({})).toBeUndefined();
    });

    it('parseWidthPx parses number, px string, and fallback', () => {
        expect(parseWidthPx(160)).toBe(160);
        expect(parseWidthPx('200px')).toBe(200);
        expect(parseWidthPx('180')).toBe(180);
        expect(parseWidthPx('nope', 99)).toBe(99);
        expect(parseWidthPx(undefined, 50)).toBe(50);
    });

    it('spanCellKey formats rowIndex:columnId', () => {
        expect(spanCellKey(2, 'name')).toBe('2:name');
    });
});
