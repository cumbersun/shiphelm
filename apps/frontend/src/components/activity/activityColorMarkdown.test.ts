import { describe, expect, it } from 'vitest';
import {
    activityColorInlineStyle,
    createActivityColorHref,
    hasActivityColorAttrs,
    parseActivityColorHref,
} from './activityColorMarkdown';

describe('activityColorMarkdown', () => {
    it('round-trips hex text color and highlight through the reserved href', () => {
        const href = createActivityColorHref({ color: '#ff0000', backgroundColor: '#fef08a' });
        expect(href).toBe('#activity-color-c=%23ff0000&bg=%23fef08a');
        expect(parseActivityColorHref(href)).toEqual({ color: '#ff0000', backgroundColor: '#fef08a' });
    });

    it('round-trips token colors as well', () => {
        const href = createActivityColorHref({ colorToken: 'blue', backgroundColorToken: 'gray' });
        expect(parseActivityColorHref(href)).toEqual({ colorToken: 'blue', backgroundColorToken: 'gray' });
    });

    it('ignores non-reserved links', () => {
        expect(parseActivityColorHref('#activity-mention-1')).toBeUndefined();
        expect(parseActivityColorHref('https://example.com')).toBeUndefined();
        expect(parseActivityColorHref(undefined)).toBeUndefined();
        expect(parseActivityColorHref('#activity-color-')).toBeUndefined();
    });

    it('detects whether a mark carries any color attributes', () => {
        expect(hasActivityColorAttrs({ color: '#ff0000' })).toBe(true);
        expect(hasActivityColorAttrs({})).toBe(false);
        expect(hasActivityColorAttrs({ color: null, backgroundColor: undefined })).toBe(false);
    });

    it('maps color attributes to inline styles (hex wins over tokens)', () => {
        expect(activityColorInlineStyle({ color: '#ff0000', backgroundColor: '#fef08a' })).toEqual({
            color: '#ff0000',
            backgroundColor: '#fef08a',
        });
        expect(activityColorInlineStyle({ colorToken: 'blue' })).toEqual({ color: 'var(--dm-block-text-blue, #487ca5)' });
        expect(activityColorInlineStyle({ backgroundColorToken: 'blue' })).toEqual({ backgroundColor: 'var(--dm-block-bg-blue, #e9f3f7)' });
        expect(activityColorInlineStyle({ colorToken: 'unknown' })).toBeUndefined();
        expect(activityColorInlineStyle({})).toBeUndefined();
    });
});
