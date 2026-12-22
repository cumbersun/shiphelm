import { describe, expect, it } from 'vitest';
import {
    buildActivityAbeePersistContent,
    draftForAbeeComposer,
    startsWithAbeeDisplay,
    stripLeadingAbeeDisplay,
    textForAbeeAgent,
    withoutAbeeMentionIds,
    withImpliedAbeeMention,
} from './activityAbeeMentionShared';

describe('activityAbeeMentionShared', () => {
    it('withImpliedAbeeMention adds abee when replying to Abee without @mention', () => {
        expect(withImpliedAbeeMention([], { name: 'Abee' })).toEqual(['abee']);
        expect(withImpliedAbeeMention(['u-1'], { id: 'abee' })).toEqual(['u-1', 'abee']);
        expect(withImpliedAbeeMention([], { name: '张三' })).toEqual([]);
    });

    it('withoutAbeeMentionIds strips virtual abee', () => {
        expect(withoutAbeeMentionIds(['abee', 'u-1', 'abee'])).toEqual(['u-1']);
    });

    it('textForAbeeAgent removes Abee mention markdown', () => {
        expect(textForAbeeAgent('请 [@Abee](#activity-mention-abee) 帮我看看进度')).toBe('请 帮我看看进度');
    });

    it('textForAbeeAgent returns empty when content is only the Abee mention', () => {
        expect(textForAbeeAgent('[@Abee](#activity-mention-abee)')).toBe('');
        expect(textForAbeeAgent('@Abee')).toBe('');
    });

    it('stripLeadingAbeeDisplay removes leading @Abee for comment and limen payloads', () => {
        expect(stripLeadingAbeeDisplay('@Abee hi')).toBe('hi');
        expect(stripLeadingAbeeDisplay('@Abee')).toBe('');
        expect(stripLeadingAbeeDisplay('[@Abee](#activity-mention-abee) hi')).toBe('hi');
        expect(stripLeadingAbeeDisplay('@Abee @Abee hi')).toBe('hi');
    });

    it('buildActivityAbeePersistContent keeps a single @Abee when editor already mentions Abee', () => {
        expect(buildActivityAbeePersistContent('[@Abee](#activity-mention-abee) 这是什么图片')).toBe(
            '[@Abee](#activity-mention-abee) 这是什么图片',
        );
        expect(buildActivityAbeePersistContent('[@Abee](#activity-mention-abee) 这是什么图片\n![x](https://cdn/a.png)')).toBe(
            '[@Abee](#activity-mention-abee) 这是什么图片\n![x](https://cdn/a.png)',
        );
        expect(buildActivityAbeePersistContent('@Abee @Abee hi')).toBe('[@Abee](#activity-mention-abee) hi');
        expect(buildActivityAbeePersistContent('[@Abee](#activity-mention-abee) 123 [@Abee](#activity-mention-abee)')).toBe(
            '[@Abee](#activity-mention-abee) 123',
        );
        expect(buildActivityAbeePersistContent('@Abee 123 @Abee')).toBe('[@Abee](#activity-mention-abee) 123');
    });

    it('draftForAbeeComposer shows @Abee with a trailing space for continued typing', () => {
        expect(draftForAbeeComposer('[@Abee](#activity-mention-abee)')).toBe('@Abee ');
        expect(draftForAbeeComposer('请 [@Abee](#activity-mention-abee) 帮我看看')).toBe('@Abee 请 帮我看看');
        expect(draftForAbeeComposer('请 [@Abee](#activity-mention-abee)')).toBe('@Abee 请');
    });

    it('startsWithAbeeDisplay requires @Abee at the beginning', () => {
        expect(startsWithAbeeDisplay('@Abee')).toBe(true);
        expect(startsWithAbeeDisplay('@Abee hi')).toBe(true);
        expect(startsWithAbeeDisplay('@Abee ')).toBe(true);
        expect(startsWithAbeeDisplay(' @Abee')).toBe(true);
        expect(startsWithAbeeDisplay('hi @Abee')).toBe(false);
        expect(startsWithAbeeDisplay('@Abe')).toBe(false);
        expect(startsWithAbeeDisplay('')).toBe(false);
        expect(startsWithAbeeDisplay('hello')).toBe(false);
    });
});
