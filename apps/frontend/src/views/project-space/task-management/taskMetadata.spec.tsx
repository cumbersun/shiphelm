import { renderHook } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { useTaskMetadata } from './useTaskMetadata';

const api = vi.hoisted(() => ({ iterationQuery: vi.fn() }));

vi.mock('@/api/parentBusinessApi', async importOriginal => ({
    ...(await importOriginal<typeof import('@/api/parentBusinessApi')>()),
    useBusinessTreeQuery: () => ({
        data: {
            list: [{
                id: 'space', name: '空间', status: 'ACTIVE', businesses: [{
                    id: 'business', name: '支付', status: 'ACTIVE', iterationType: 'biweek', children: [],
                }],
            }],
        },
        isLoading: false,
        isError: false,
        refetch: vi.fn(),
    }),
}));

vi.mock('@/api/iterationApi', () => ({
    useIterationsQuery: (query: unknown, options: unknown) => {
        api.iterationQuery(query, options);
        return {
            data: { list: [{ id: 'iteration', year: 2026, name: 'Sprint 18', startDate: '2026-09-14', endDate: '2026-09-27' }] },
            isLoading: false,
            isError: false,
            refetch: vi.fn(),
        };
    },
    formatIterationOptionLabel: (item: { name: string }) => item.name,
}));

test('按主导业务线的迭代模式读取历史迭代接口', () => {
    const { result } = renderHook(() => useTaskMetadata('space', 'business'));
    expect(api.iterationQuery).toHaveBeenCalledWith(
        { iterationType: 'biweek' },
        { enabled: true },
    );
    expect(result.current.businessLines[0]?.children?.[0]).toMatchObject({ value: 'business', label: '支付' });
    expect(result.current.businessLineLabel).toBe('空间 / 支付');
    expect(result.current.iterations).toEqual([{
        value: 'iteration', label: 'Sprint 18', startDate: '2026-09-14', endDate: '2026-09-27',
    }]);
    expect(result.current.iterationEnabled).toBe(true);
});
