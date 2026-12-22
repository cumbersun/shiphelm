import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { PropsWithChildren } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { useWorkflowListQuery, useWorkflowFormFieldsQuery, useDeleteWorkflowMutation, usePublishWorkflowMutation, useSetWorkflowFavoriteMutation, useWorkflowDetailQuery } from './workflowApi';
import { DEFAULT_WORKFLOW_LIST_QUERY } from './workflowListQuery';
import type { WorkflowDraft } from './workflowTypes';

const requestMocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: requestMocks }));

const workflow: WorkflowDraft = {
    id: 'workflow-1', name: '测试流程', description: '', scopeType: 'PERSONAL', scene: '质量测试', status: 'DRAFT', owner: '我',
    nodeCount: 1, callCount: 12, favoriteCount: 3, isOwned: true, isFavorited: false,
    graph: { nodes: [], edges: [] }, createdAt: '2026-09-20T08:00:00Z', updatedAt: '2026-09-20T08:00:00Z',
};

function setupClient(initial: WorkflowDraft) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    client.setQueryData(['workflows'], [initial]);
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    return { client, wrapper };
}

describe('Workflow favorite mutation', () => {
    beforeEach(() => vi.clearAllMocks());

    it('optimistically updates and reconciles the server count', async () => {
        requestMocks.put.mockResolvedValue({ data: { workflowId: 'workflow-1', isFavorited: true, favoriteCount: 5 } });
        const { client, wrapper } = setupClient(workflow);
        const { result } = renderHook(() => useSetWorkflowFavoriteMutation(), { wrapper });

        act(() => result.current.mutate({ id: 'workflow-1', favorite: true }));
        await waitFor(() => expect(result.current.isSuccess).toBe(true));

        expect(requestMocks.put).toHaveBeenCalledWith('/api/user/workflow-favorites/workflow-1');
        expect(client.getQueryData<WorkflowDraft[]>(['workflows'])?.[0]).toMatchObject({ isFavorited: true, favoriteCount: 5 });
    });

    it('restores the list when the request fails', async () => {
        requestMocks.delete.mockRejectedValue(new Error('network'));
        const { client, wrapper } = setupClient({ ...workflow, isFavorited: true });
        const { result } = renderHook(() => useSetWorkflowFavoriteMutation(), { wrapper });

        act(() => result.current.mutate({ id: 'workflow-1', favorite: false }));
        await waitFor(() => expect(result.current.isError).toBe(true));

        expect(client.getQueryData<WorkflowDraft[]>(['workflows'])?.[0]).toMatchObject({ isFavorited: true, favoriteCount: 3 });
    });
});

describe('Workflow publish mutation', () => {
    beforeEach(() => vi.clearAllMocks());

    it('publishes without bindings or starting workflow execution', async () => {
        const published = { ...workflow, status: 'PUBLISHED' as const, currentVersion: 'v1.0.0', binding: '产品需求流程 → 测试设计' };
        requestMocks.post.mockResolvedValue({ data: published });
        const { client, wrapper } = setupClient(workflow);
        const { result } = renderHook(() => usePublishWorkflowMutation(), { wrapper });

        await act(() => result.current.mutateAsync({ workflowId: 'workflow-1', payload: {} }));

        expect(requestMocks.post).toHaveBeenCalledWith('/api/workflows/workflow-1/publish', {}, { skipErrorToast: true });
        expect(client.getQueryData<WorkflowDraft>(['workflows', 'workflow-1'])).toMatchObject({ status: 'PUBLISHED', currentVersion: 'v1.0.0' });
    });
});

describe('Workflow delete mutation', () => {
    beforeEach(() => vi.clearAllMocks());

    it('deletes the workflow and clears its cached detail', async () => {
        requestMocks.delete.mockResolvedValue({ data: { id: 'workflow-1' } });
        const { client, wrapper } = setupClient(workflow);
        client.setQueryData(['workflows', 'workflow-1'], workflow);
        const { result } = renderHook(() => useDeleteWorkflowMutation(), { wrapper });

        await act(() => result.current.mutateAsync('workflow-1'));

        expect(requestMocks.delete).toHaveBeenCalledWith('/api/workflows/workflow-1');
        expect(client.getQueryData(['workflows', 'workflow-1'])).toBeUndefined();
    });

    it('does not refetch detail while the editor is leaving after deletion', async () => {
        requestMocks.get.mockResolvedValue({ data: workflow });
        const { wrapper } = setupClient(workflow);
        const { result, rerender } = renderHook(
            ({ enabled }) => useWorkflowDetailQuery('workflow-1', enabled),
            { initialProps: { enabled: true }, wrapper },
        );

        await waitFor(() => expect(result.current.isSuccess).toBe(true));
        requestMocks.get.mockClear();
        rerender({ enabled: false });

        expect(result.current.fetchStatus).toBe('idle');
        expect(requestMocks.get).not.toHaveBeenCalled();
    });
});

describe('Workflow field catalog', () => {
    it('fetches server field definitions without executing or updating business objects', async () => {
        requestMocks.get.mockResolvedValue({ data: { list: [{ value: 'REQUIREMENT', label: '需求', fields: [] }] } });
        const { wrapper } = setupClient(workflow);
        const { result } = renderHook(() => useWorkflowFormFieldsQuery(), { wrapper });
        await waitFor(() => expect(result.current.isSuccess).toBe(true));
        expect(requestMocks.get).toHaveBeenCalledWith('/api/workflows/form-fields');
        expect(result.current.data?.[0].value).toBe('REQUIREMENT');
    });
});


describe('Workflow paged query', () => {
    it('sends page, filters and global sort to the server and preserves totals', async () => {
        const data = { list: [workflow], total: 45, page: 2, pageSize: 20 };
        requestMocks.get.mockResolvedValue({ data });
        const { wrapper } = setupClient(workflow);
        const { result } = renderHook(() => useWorkflowListQuery({ ...DEFAULT_WORKFLOW_LIST_QUERY, page: 2, view: 'favorites', search: ' 风险 ', scope: 'PERSONAL', scene: '质量测试', sort: { field: 'callCount', direction: 'asc' } }), { wrapper });
        await waitFor(() => expect(result.current.isSuccess).toBe(true));
        expect(requestMocks.get).toHaveBeenCalledWith('/api/workflows', { params: { page: 2, pageSize: 20, view: 'favorites', q: '风险', scopeType: 'PERSONAL', scene: '质量测试', sortBy: 'callCount', sortOrder: 'asc' } });
        expect(result.current.data).toEqual(data);
    });

    it('reconciles paged favorites and rolls back a failed mutation', async () => {
        requestMocks.delete.mockRejectedValue(new Error('offline'));
        const { client, wrapper } = setupClient(workflow);
        const key = ['workflows', 'list', DEFAULT_WORKFLOW_LIST_QUERY];
        const page = { list: [{ ...workflow, isFavorited: true }], total: 1, page: 1, pageSize: 20 };
        client.setQueryData(key, page);
        const { result } = renderHook(() => useSetWorkflowFavoriteMutation(), { wrapper });
        act(() => result.current.mutate({ id: workflow.id, favorite: false }));
        await waitFor(() => expect(result.current.isError).toBe(true));
        expect(client.getQueryData(key)).toEqual(page);
        expect(client.getQueryState(key)?.isInvalidated).toBe(true);
    });
});
