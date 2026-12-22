import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react';
import { createElement, type ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    put: vi.fn(),
    delete: vi.fn(),
}));

vi.mock('@/utils/request', () => ({
    request: { put: mocks.put, delete: mocks.delete },
}));

import { useSetAgentFavoriteMutation } from './agentApi';
import { useSetSkillFavoriteMutation } from './spaceSkillApi';

function setupQueryClient() {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client: queryClient }, children);
    return { queryClient, wrapper };
}

beforeEach(() => {
    mocks.put.mockReset();
    mocks.delete.mockReset();
});

describe('favorite mutations preserve the visible list order', () => {
    it('updates a Skill favorite in place without invalidating the list', async () => {
        mocks.put.mockResolvedValue({ data: { skillId: 'skill-a', isFavorited: true, favoriteCount: 2 } });
        const { queryClient, wrapper } = setupQueryClient();
        queryClient.setQueryData(['globalSkills'], {
            list: [
                { skillId: 'skill-b', isFavorited: false, favoriteCount: 0 },
                { skillId: 'skill-a', isFavorited: false, favoriteCount: 1 },
            ],
        });
        const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
        const { result } = renderHook(() => useSetSkillFavoriteMutation(), { wrapper });

        await act(() => result.current.mutateAsync({ skillId: 'skill-a', favorite: true }));

        const cached = queryClient.getQueryData<{ list: Array<{ skillId: string; isFavorited: boolean }> }>(['globalSkills']);
        expect(cached?.list.map((skill) => skill.skillId)).toEqual(['skill-b', 'skill-a']);
        expect(cached?.list[1].isFavorited).toBe(true);
        expect(invalidate).not.toHaveBeenCalled();
    });

    it('updates an Agent favorite in place without invalidating the list', async () => {
        mocks.put.mockResolvedValue({ data: { agentId: 'agent-a', isFavorited: true, favoriteCount: 2 } });
        const { queryClient, wrapper } = setupQueryClient();
        queryClient.setQueryData(['agents'], [
            { id: 'agent-b', isFavorited: false, favoriteCount: 0 },
            { id: 'agent-a', isFavorited: false, favoriteCount: 1 },
        ]);
        const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
        const { result } = renderHook(() => useSetAgentFavoriteMutation(), { wrapper });

        await act(() => result.current.mutateAsync({ id: 'agent-a', favorite: true }));

        const cached = queryClient.getQueryData<Array<{ id: string; isFavorited: boolean }>>(['agents']);
        expect(cached?.map((agent) => agent.id)).toEqual(['agent-b', 'agent-a']);
        expect(cached?.[1].isFavorited).toBe(true);
        expect(invalidate).not.toHaveBeenCalled();
    });
});

it.each([[true, false], [true, true], [false, false], [false, true]])('synchronizes Agent detail during favorite=%s and rollback=%s', async (favorite, fail) => {
    const { queryClient, wrapper } = setupQueryClient();
    const original = { id: 'agent-a', isFavorited: !favorite, favoriteCount: 3, name: 'Agent', overview: { oneLineOverview: '保留概览' } };
    queryClient.setQueryData(['agents', 'agent-a', 'detail'], original);
    let resolve!: (value: unknown) => void;
    let reject!: (reason: Error) => void;
    (favorite ? mocks.put : mocks.delete).mockImplementation(() => new Promise((yes, no) => { resolve = yes; reject = no; }));
    const { result } = renderHook(() => useSetAgentFavoriteMutation(), { wrapper });
    let pending!: Promise<unknown>;
    await act(async () => { pending = result.current.mutateAsync({ id: 'agent-a', favorite }); });
    expect(queryClient.getQueryData(['agents', 'agent-a', 'detail'])).toEqual({ ...original, isFavorited: favorite, favoriteCount: favorite ? 4 : 2 });
    await act(async () => {
        if (fail) {
            reject(new Error('收藏失败'));
            await expect(pending).rejects.toThrow('收藏失败');
        } else {
            resolve({ data: { agentId: 'agent-a', isFavorited: favorite, favoriteCount: 7 } });
            await pending;
        }
    });
    expect(queryClient.getQueryData(['agents', 'agent-a', 'detail'])).toEqual(fail ? original : { ...original, isFavorited: favorite, favoriteCount: 7 });
    queryClient.clear();
});

it('does not roll back B when A fails after B succeeds', async () => {
    const { queryClient, wrapper } = setupQueryClient();
    const agents = [
        { id: 'a', isFavorited: false, favoriteCount: 0 },
        { id: 'b', isFavorited: false, favoriteCount: 0 },
    ];
    queryClient.setQueryData(['agents'], agents);
    queryClient.setQueryData(['platform-agents'], agents);
    queryClient.setQueryData(['agents', 'a', 'detail'], agents[0]);
    queryClient.setQueryData(['agents', 'b', 'detail'], agents[1]);
    let rejectA!: (error: Error) => void;
    mocks.put.mockImplementation((url: string) => url.endsWith('/a')
        ? new Promise((_, reject) => { rejectA = reject; })
        : Promise.resolve({ data: { agentId: 'b', isFavorited: true, favoriteCount: 1 } }));
    const { result } = renderHook(() => useSetAgentFavoriteMutation(), { wrapper });
    let pendingA!: Promise<unknown>;
    await act(async () => { pendingA = result.current.mutateAsync({ id: 'a', favorite: true }); });
    await act(async () => { await result.current.mutateAsync({ id: 'b', favorite: true }); });
    await act(async () => {
        rejectA(new Error('failed'));
        await expect(pendingA).rejects.toThrow('failed');
    });
    const expected = [agents[0], { ...agents[1], isFavorited: true, favoriteCount: 1 }];
    expect(queryClient.getQueryData(['agents'])).toEqual(expected);
    expect(queryClient.getQueryData(['platform-agents'])).toEqual(expected);
    expect(queryClient.getQueryData(['agents', 'a', 'detail'])).toEqual(expected[0]);
    expect(queryClient.getQueryData(['agents', 'b', 'detail'])).toEqual(expected[1]);
    queryClient.clear();
});


it.each([false, true])('serializes A→B→A across hooks when first A fails=%s', async (fail) => {
    const { queryClient, wrapper } = setupQueryClient();
    const a = { id: 'a', isFavorited: false, favoriteCount: 0 };
    queryClient.setQueryData(['agents'], [a, { ...a, id: 'b' }]);
    queryClient.setQueryData(['agents', 'a', 'detail'], a);
    let resolveA!: (value: unknown) => void;
    let rejectA!: (error: Error) => void;
    mocks.put.mockImplementation((url: string) => url.endsWith('/a')
        ? new Promise((resolve, reject) => { resolveA = resolve; rejectA = reject; })
        : Promise.resolve({ data: { agentId: 'b', isFavorited: true, favoriteCount: 1 } }));
    mocks.delete.mockResolvedValue({ data: { agentId: 'a', isFavorited: false, favoriteCount: 0 } });
    const first = renderHook(() => useSetAgentFavoriteMutation(), { wrapper });
    const second = renderHook(() => useSetAgentFavoriteMutation(), { wrapper });
    let pendingA!: Promise<unknown>;
    let cancelA!: Promise<unknown>;
    await act(async () => { pendingA = first.result.current.mutateAsync({ id: 'a', favorite: true }); });
    await act(async () => { await first.result.current.mutateAsync({ id: 'b', favorite: true }); });
    await act(async () => { cancelA = second.result.current.mutateAsync({ id: 'a', favorite: false }); });
    expect(mocks.delete).not.toHaveBeenCalled();
    await act(async () => {
        if (fail) {
            rejectA(new Error('first failed'));
            await expect(pendingA).rejects.toThrow('first failed');
        } else {
            resolveA({ data: { agentId: 'a', isFavorited: true, favoriteCount: 1 } });
            await pendingA;
        }
        await cancelA;
    });
    expect(mocks.delete).toHaveBeenCalledTimes(1);
    expect(queryClient.getQueryData(['agents', 'a', 'detail'])).toEqual(a);
    expect(queryClient.getQueryData(['agents'])).toEqual([a, { id: 'b', isFavorited: true, favoriteCount: 1 }]);
    queryClient.clear();
});
