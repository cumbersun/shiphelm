import { createElement } from 'react';
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ActivityMentionChip } from './ActivityMentionChip';

vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: { user: null }) => unknown) => selector({ user: null }),
}));
vi.mock('@/api/requirementApi', () => ({
    useAllUsersQuery: () => ({ data: [{ id: 'abee', username: 'Abee' }] }),
}));
afterEach(cleanup);

describe('ActivityMentionChip', () => {
    it.each(['mentioned', 'directory'])('renders a readable, inert @mention from the %s source', (source) => {
        const { container } = render(createElement(ActivityMentionChip, {
            userId: 'abee',
            mentionedUsers: source === 'mentioned' ? [{ id: 'abee', username: 'Abee' }] : undefined,
        }, 'Abee'));
        const mention = screen.getByLabelText('提及 Abee');
        expect(mention.textContent).toBe('@Abee');
        expect(mention.getAttribute('contenteditable')).toBe('false');
        expect(mention.closest('a')).toBeNull();
        expect(container.querySelector('img')).toBeNull();
    });
});
