import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, waitFor } from '@testing-library/react';
import { createElement, type ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    get: vi.fn(),
}));

vi.mock('@/utils/request', () => ({
    request: { get: mocks.get },
}));
import { fetchAllUsersList, useAllUsersQuery } from '@/api/requirementApi';


beforeEach(() => {
    mocks.get.mockReset();
});
describe('fetchAllUsersList', () => {
    it('loads every user page with the supplied active-user filter', async () => {
        mocks.get
            .mockResolvedValueOnce({
                data: {
                    list: [
                        { id: 'user-1', userKey: 'alice', username: 'Alice' },
                        { id: 'user-2', userKey: 'bob', username: 'Bob' },
                    ],
                    total: 3,
                },
            })
            .mockResolvedValueOnce({
                data: {
                    list: [{ id: 'user-3', userKey: 'charlie', username: 'Charlie' }],
                    total: 3,
                },
            });

        await expect(fetchAllUsersList({ status: 'ACTIVE', pageSize: 2 })).resolves.toMatchObject([
            { id: 'user-1', username: 'Alice' },
            { id: 'user-2', username: 'Bob' },
            { id: 'user-3', username: 'Charlie' },
        ]);
        expect(mocks.get).toHaveBeenNthCalledWith(1, '/api/users?status=ACTIVE&page=1&pageSize=2');
        expect(mocks.get).toHaveBeenNthCalledWith(2, '/api/users?status=ACTIVE&page=2&pageSize=2');
    });

    it('requests remaining pages concurrently and keeps page order when responses arrive out of order', async () => {
        let resolvePage2!: (value: unknown) => void;
        let resolvePage3!: (value: unknown) => void;
        mocks.get.mockImplementation((url: string) => {
            if (url.includes('page=1&')) {
                return Promise.resolve({ data: {
                    list: [
                        { id: 'user-1', userKey: 'alice', username: 'Alice' },
                        { id: 'user-2', userKey: 'bob', username: 'Bob' },
                    ],
                    total: 5,
                    pageSize: 2,
                } });
            }
            return new Promise((resolve) => {
                if (url.includes('page=2&')) resolvePage2 = resolve;
                if (url.includes('page=3&')) resolvePage3 = resolve;
            });
        });

        const usersPromise = fetchAllUsersList({ status: 'ACTIVE', pageSize: 2 });
        await waitFor(() => expect(mocks.get).toHaveBeenCalledTimes(3));
        resolvePage3({ data: {
            list: [{ id: 'user-5', userKey: 'eve', username: 'Eve' }], total: 5,
        } });
        resolvePage2({ data: {
            list: [
                { id: 'user-3', userKey: 'charlie', username: 'Charlie' },
                { id: 'user-4', userKey: 'dana', username: 'Dana' },
            ], total: 5,
        } });

        await expect(usersPromise).resolves.toMatchObject([
            { id: 'user-1' }, { id: 'user-2' }, { id: 'user-3' }, { id: 'user-4' }, { id: 'user-5' },
        ]);
    });

    it('reuses cached all-user pages when the mention panel remounts', async () => {
        mocks.get.mockResolvedValue({
            data: {
                list: [{ id: 'user-1', userKey: 'alice', username: 'Alice' }],
                total: 1,
            },
        });
        const queryClient = new QueryClient({
            defaultOptions: { queries: { retry: false } },
        });
        const wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client: queryClient }, children);
        function MentionDirectory() {
            useAllUsersQuery({ status: 'ACTIVE', pageSize: 100 });
            return null;
        }

        const first = render(createElement(MentionDirectory), { wrapper });
        await waitFor(() => expect(mocks.get).toHaveBeenCalledTimes(1));
        first.unmount();

        render(createElement(MentionDirectory), { wrapper });
        await Promise.resolve();

        expect(mocks.get).toHaveBeenCalledTimes(1);
    });
});
