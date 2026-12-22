import { act, renderHook, waitFor } from '@testing-library/react';
import { focusManager, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { PropsWithChildren } from 'react';
import { afterEach, expect, it, vi } from 'vitest';

import { useAgentSkillOptionsQuery } from '@/api/agentApi';

const requestMocks = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: requestMocks }));

afterEach(() => {
    focusManager.setFocused(undefined);
    vi.clearAllMocks();
});

it('refreshes Workflow Skill choices when returning from SkillHub', async () => {
    requestMocks.get
        .mockResolvedValueOnce({ data: { list: [{ id: 'old', skillKey: 'old', name: '已有 Skill' }] } })
        .mockResolvedValueOnce({ data: { list: [{ id: 'old', skillKey: 'old', name: '已有 Skill' }, { id: 'new', skillKey: 'new', name: '新建 Skill' }] } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result, unmount } = renderHook(() => useAgentSkillOptionsQuery(), { wrapper });

    try {
        await waitFor(() => expect(result.current.data?.map((skill) => skill.id)).toEqual(['old']));
        act(() => focusManager.setFocused(false));
        act(() => focusManager.setFocused(true));
        await waitFor(() => expect(result.current.data?.map((skill) => skill.id)).toEqual(['old', 'new']));
        expect(requestMocks.get).toHaveBeenCalledTimes(2);
        expect(requestMocks.get).toHaveBeenCalledWith('/api/agents/skill-options');
    } finally {
        unmount();
        client.clear();
    }
});
