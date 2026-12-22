import { act, renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { PropsWithChildren } from 'react';
import { expect, it, vi } from 'vitest';

import { usePatchAgentMutation, type AgentItemDTO } from '@/api/agentApi';

const requestMocks = vi.hoisted(() => ({ patch: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: requestMocks }));

it('updates Agent list and detail versions from the server response', async () => {
    const previous = { id: 'agent-1', version: '1.2.0', changeLogs: [], isFavorited: true, favoriteCount: 3, skills: ['已有 Skill'] } as unknown as AgentItemDTO;
    const saved = { ...previous, version: '1.2.1', changeLogs: [{ version: '1.2.1', note: '更新 Agent 配置', createdAt: 1 }], isFavorited: false, skills: undefined };
    requestMocks.patch.mockResolvedValueOnce({ data: saved });
    const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
    client.setQueryData(['agents'], [previous]);
    client.setQueryData(['agents', previous.id, 'detail'], previous);
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result, unmount } = renderHook(() => usePatchAgentMutation(), { wrapper });

    try {
        await act(async () => {
            await result.current.mutateAsync({ id: previous.id, patch: { instruction: '新指令' } });
        });
        expect(requestMocks.patch).toHaveBeenCalledWith('/api/agents/agent-1', { instruction: '新指令' });
        expect(client.getQueryData<AgentItemDTO[]>(['agents'])?.[0].version).toBe('1.2.1');
        expect(client.getQueryData<AgentItemDTO[]>(['agents'])?.[0]).toMatchObject({ isFavorited: true, skills: ['已有 Skill'] });
        expect(client.getQueryData<AgentItemDTO>(['agents', previous.id, 'detail'])?.changeLogs?.[0].version).toBe('1.2.1');
    } finally {
        unmount();
        client.clear();
    }
});
