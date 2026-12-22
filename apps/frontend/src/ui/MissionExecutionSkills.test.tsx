import { renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { expect, it, vi } from 'vitest';
const http = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: http }));
import { useWorkItemSkillsInfiniteQuery } from '@/api/workItemsApi';

it('loads searchable visible skills for a mission without requesting a fabricated work item', async () => {
    http.get.mockResolvedValue({ data: { list: [
        { id: 'skill-1', skillKey: 'review', name: 'Review', status: 'ACTIVE', visibility: 'PRIVATE' },
        { id: 'skill-2', skillKey: 'review-old', name: 'Review old', status: 'INACTIVE', visibility: 'PUBLIC' },
        { id: 'skill-3', skillKey: 'build', name: 'Build', status: 'ACTIVE', visibility: 'PUBLIC' },
    ] } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useWorkItemSkillsInfiniteQuery(undefined, 'review', true, true), {
        wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data?.pages[0].skills.map(skill => skill.id)).toEqual(['skill-1']);
    expect(http.get).toHaveBeenCalledWith('/api/user/skills');
    expect(http.get).toHaveBeenCalledTimes(1);
    client.clear();
});
