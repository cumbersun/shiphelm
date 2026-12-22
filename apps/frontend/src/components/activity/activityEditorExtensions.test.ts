import { describe, expect, it } from 'vitest';
import { createActivityEditorExtensions, ABEE_MENTION_USER } from './activityEditorExtensions';

function mentionItems(enabled?: boolean, fail = false) {
    const extension = createActivityEditorExtensions({ abeeMentionEnabled: enabled, fetchMentions: async () => {
        if (fail) throw new Error('directory unavailable');
        return [ABEE_MENTION_USER, { id: 'user-1', username: '同事' }];
    } }).find((entry) => entry.name === 'activityMentionSuggestion');
    if (!extension) throw new Error('mention extension missing');
    const options = extension.options as { items: (input: { query: string }) => Promise<Array<{ id: string; label: string; avatarUrl?: string }>> };
    return options.items({ query: '' });
}
describe('feedback activity mention boundary', () => {
    it('removes virtual Abee from feedback suggestions and preserves real directory users', async () => {
        expect(await mentionItems(false)).toEqual([{ id: 'user-1', label: '同事', avatarUrl: undefined }]);
        expect(await mentionItems(false, true)).toEqual([]);
    });
    it('preserves the existing Abee entry for other object types', async () => {
        expect((await mentionItems()).map((entry: { id: string }) => entry.id)).toEqual(['abee', 'user-1']);
        expect((await mentionItems(undefined, true)).map((entry: { id: string }) => entry.id)).toEqual(['abee']);
    });
});
