import { describe, expect, it } from 'vitest';
import {
    createActivityMentionHref,
    createActivityMentionMarkdown,
    parseActivityMentionHref,
} from './activityMentionMarkdown';

describe('activityMentionMarkdown', () => {
    it('serializes a mention as a fragment link with an encoded user ID', () => {
        expect(createActivityMentionMarkdown('用户/a(1)', '张[三]')).toBe(
            '[@张\\[三\\]](#activity-mention-%E7%94%A8%E6%88%B7%2Fa%281%29)',
        );
    });

    it('recognizes only reserved mention links and decodes their user IDs', () => {
        expect(parseActivityMentionHref(createActivityMentionHref('用户/a(1)'))).toBe('用户/a(1)');
        expect(parseActivityMentionHref('#other-user-1')).toBeUndefined();
        expect(parseActivityMentionHref('#activity-mention-%')).toBeUndefined();
    });
});
