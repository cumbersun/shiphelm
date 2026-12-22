import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { usePatchProjectMemberMutation } from './requirementApi';

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

it.each([true, false])('成员更新报错时重新读取真实状态，写入成功=%s，且保留原始错误', async (committed) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const failure = new Error('Nexus permission error');
    let serverMember = 'old';
    vi.spyOn(request, 'patch').mockImplementation(async () => {
        if (committed) serverMember = 'new';
        throw failure;
    });
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => ({
        members: useQuery({ queryKey: ['project-members', 'p'], queryFn: async () => serverMember }),
        detail: useQuery({ queryKey: ['project-detail', 'p'], queryFn: async () => serverMember }),
        mutation: usePatchProjectMemberMutation('p'),
    }), { wrapper });
    await waitFor(() => expect(result.current.members.data).toBe('old'));
    await act(async () => {
        await expect(result.current.mutation.mutateAsync({ roleKey: 'PDO', memberType: 'OWNER', users: ['new'] })).rejects.toBe(failure);
    });
    await waitFor(() => {
        expect(result.current.members.data).toBe(committed ? 'new' : 'old');
        expect(result.current.detail.data).toBe(committed ? 'new' : 'old');
    });
    client.clear();
});
