import type { ReactNode } from 'react';
import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, expect, it, vi } from 'vitest';
import { useMulticaBindingQuery, useCreateMulticaIssueMutation, multicaBindingKey } from '@/api/multicaApi';
import { buildMulticaDraftStorageKey } from '@/views/requirement-lifecycle/work-item-execution-v5/multicaDraft';

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: http }));

beforeEach(() => vi.clearAllMocks());

it('routes Mission requests and isolates bindings from work items with the same ID', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const mission = { type: 'mission' as const, id: 'same-id' };
    const bound = { id: 'binding', mission_id: 'same-id', state: 'bound' };
    http.get.mockResolvedValue({ data: null });
    http.post.mockResolvedValue({ data: bound });
    client.setQueryData(multicaBindingKey('same-id'), { id: 'work-item-binding' });
    const query = renderHook(() => useMulticaBindingQuery(mission), { wrapper });
    await waitFor(() => expect(query.result.current.isSuccess).toBe(true));
    expect(http.get).toHaveBeenCalledWith('/api/integrations/multica/missions/same-id/binding', { skipErrorToast: true });
    const mutation = renderHook(() => useCreateMulticaIssueMutation(mission), { wrapper });
    const payload = { workspace_id: 'ws', workspace_slug: 'quality', agent_id: 'agent', project_id: null, start_immediately: true };
    await act(() => mutation.result.current.mutateAsync(payload));
    expect(http.post).toHaveBeenCalledWith('/api/integrations/multica/missions/same-id/issues', payload, { skipErrorToast: true });
    expect(client.getQueryData(multicaBindingKey(mission))).toEqual(bound);
    expect(client.getQueryData(multicaBindingKey('same-id'))).toEqual({ id: 'work-item-binding' });
});

it('retains work item endpoints and drafts while isolating Mission and user drafts', async () => {
    const client = new QueryClient();
    http.get.mockResolvedValue({ data: null });
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    renderHook(() => useMulticaBindingQuery('work-item'), { wrapper });
    await waitFor(() => expect(http.get).toHaveBeenCalledWith('/api/integrations/multica/work-items/work-item/binding', { skipErrorToast: true }));
    const legacy = 'codrive:requirement-test:multica-draft:v2:user:id';
    expect(buildMulticaDraftStorageKey('user', 'id')).toBe(legacy);
    expect(buildMulticaDraftStorageKey('user', { type: 'work_item', id: 'id' })).toBe(legacy);
    const key = buildMulticaDraftStorageKey('user', { type: 'mission', id: 'id' });
    expect(key).not.toBe(legacy);
    expect(key).not.toBe(buildMulticaDraftStorageKey('other', { type: 'mission', id: 'id' }));
});
