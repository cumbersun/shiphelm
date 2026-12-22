import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor } from '@testing-library/react';
import { createElement, type ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    get: vi.fn(),
}));

vi.mock('@/utils/request', () => ({
    request: { get: mocks.get },
}));

import { useReleaseDashboardQuery } from '@/api/releaseDashboardApi';

beforeEach(() => {
    mocks.get.mockReset();
});

describe('useReleaseDashboardQuery', () => {
    it('keeps the current dashboard visible while changed filters load new data', async () => {
        let resolveFilteredRequest: ((value: { data: { marker: string } }) => void) | undefined;
        const filteredRequest = new Promise<{ data: { marker: string } }>((resolve) => {
            resolveFilteredRequest = resolve;
        });
        mocks.get
            .mockResolvedValueOnce({ data: { marker: 'current-dashboard' } })
            .mockReturnValueOnce(filteredRequest);

        const queryClient = new QueryClient({
            defaultOptions: { queries: { retry: false } },
        });
        const wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client: queryClient }, children);
        function DashboardQueryState({ keyword }: { keyword?: string }) {
            const query = useReleaseDashboardQuery({ spaceIds: [], businessIds: [], keyword }, 1);
            return createElement('output', {
                'data-testid': 'dashboard-query-state',
                'data-loading': String(query.isLoading),
                'data-fetching': String(query.isFetching),
            }, JSON.stringify(query.data ?? null));
        }

        const view = render(createElement(DashboardQueryState, {}), { wrapper });
        await screen.findByText('{"marker":"current-dashboard"}');

        view.rerender(createElement(DashboardQueryState, { keyword: 'filtered' }));

        expect(screen.getByTestId('dashboard-query-state').textContent).toBe('{"marker":"current-dashboard"}');
        expect(screen.getByTestId('dashboard-query-state').getAttribute('data-loading')).toBe('false');
        expect(screen.getByTestId('dashboard-query-state').getAttribute('data-fetching')).toBe('true');

        await act(async () => {
            resolveFilteredRequest?.({ data: { marker: 'filtered-dashboard' } });
        });
        await waitFor(() => expect(screen.getByTestId('dashboard-query-state').textContent).toBe('{"marker":"filtered-dashboard"}'));
    });
});
