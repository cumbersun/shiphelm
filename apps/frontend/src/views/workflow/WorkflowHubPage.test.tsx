import { fireEvent, render, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';

import { WorkflowHubPage } from './WorkflowHubPage';

vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: { username: 'Alice', roles: [] } }),
}));

vi.mock('./workflowApi', () => ({
    useSetWorkflowFavoriteMutation: () => ({ mutate: vi.fn() }),
    useWorkflowBusinessLinesQuery: () => ({ data: [], isPending: false, isError: false }),
    useWorkflowsQuery: () => ({ data: [] }),
    useWorkflowListQuery: () => ({
        data: { total: 1, page: 1, pageSize: 20, list: [{
            id: 'workflow-1', name: '后端真实草稿', description: '来自 Workflow API', scene: '需求设计', scopeType: 'PERSONAL',
            owner: '我', nodeCount: 2, callCount: 0, favoriteCount: 0, status: 'DRAFT', isOwned: true, isFavorited: false,
            graph: { nodes: [], edges: [] }, createdAt: '2026-09-20T08:00:00Z', updatedAt: '2026-09-20T08:00:00Z',
        }] },
        isPending: false,
        isError: false,
        refetch: vi.fn(),
    }),
}));

describe('WorkflowHub page', () => {
    it('renders workflows returned by the real-data query and opens the creation dialog', () => {
        render(<MemoryRouter><WorkflowHubPage /></MemoryRouter>);

        expect(screen.getByText('后端真实草稿')).toBeTruthy();
        expect(screen.getByText('来自 Workflow API')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '新建' }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByText('新建 Workflow')).toBeTruthy();
    });
});
