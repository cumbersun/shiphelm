import { createElement } from 'react';
import { renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { previewRequirementTypeSwitch, switchRequirementType, useRequirementTypeSwitchMutation, useCardDetailQuery } from './requirementApi';

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));

vi.mock('@/utils/request', () => ({ request: { get: mocks.get, post: mocks.post } }));

describe('requirement type switch API', () => {
    beforeEach(() => {
        mocks.get.mockReset();
        mocks.post.mockReset();
    });

    it('lets the backend pick the opposite type when no target is given', async () => {
        mocks.get.mockResolvedValueOnce({ data: { currentType: 'PRODUCT', targetType: 'QUICK_OPT', noop: false } });
        await previewRequirementTypeSwitch('req-1');
        expect(mocks.get).toHaveBeenCalledWith('/api/requirements/req-1/type-switch/preview', { params: {}, skipErrorToast: true });
    });

    it('passes an explicit target type to preview', async () => {
        mocks.get.mockResolvedValueOnce({ data: { currentType: 'QUICK_OPT', targetType: 'PRODUCT', noop: false } });
        await previewRequirementTypeSwitch('req-1', 'PRODUCT');
        expect(mocks.get).toHaveBeenCalledWith('/api/requirements/req-1/type-switch/preview', { params: { targetType: 'PRODUCT' }, skipErrorToast: true });
    });

    it('posts source version, plan version and idempotency key for execution', async () => {
        mocks.post.mockResolvedValueOnce({ data: { id: 'req-1' } });
        const input = { targetType: 'PRODUCT' as const, sourceVersion: 'v1', planVersion: 'p1', idempotencyKey: 'op-1' };
        await switchRequirementType('req-1', input);
        expect(mocks.post).toHaveBeenCalledWith('/api/requirements/req-1/type-switch', input, { skipErrorToast: true });
    });

    it('invalidates the current-type preview after a successful switch', async () => {
        mocks.post.mockResolvedValueOnce({ data: { id: 'req-1' } });
        const client = new QueryClient();
        const invalidate = vi.spyOn(client, 'invalidateQueries');
        const { result } = renderHook(() => useRequirementTypeSwitchMutation('req-1'), {
            wrapper: ({ children }) => createElement(QueryClientProvider, { client }, children),
        });
        await result.current.mutateAsync({ targetType: 'PRODUCT', sourceVersion: 'v1', planVersion: 'p1', idempotencyKey: 'op-1' });
        expect(invalidate).toHaveBeenCalledWith({ queryKey: ['requirement-type-switch-preview', 'req-1'] });
        client.clear();
    });
});

describe('useCardDetailQuery', () => {
    beforeEach(() => {
        mocks.get.mockReset();
    });

    it('stops retrying when the card is archived (404)', async () => {
        mocks.get.mockRejectedValue({ status: 404, message: 'card not found' });
        const client = new QueryClient();
        const { result } = renderHook(() => useCardDetailQuery('req-1', 'research_1', false), {
            wrapper: ({ children }) => createElement(QueryClientProvider, { client }, children),
        });
        await vi.waitFor(() => expect(result.current.isError).toBe(true), { timeout: 2000 });
        // 404 表示卡片已被归档，不应重试
        expect(mocks.get).toHaveBeenCalledTimes(1);
        expect(result.current.error).toMatchObject({ status: 404 });
        client.clear();
    });

    it('retries non-404 errors', async () => {
        mocks.get.mockRejectedValueOnce({ status: 500, message: 'server error' });
        mocks.get.mockResolvedValueOnce({ data: { id: 'research_1', title: '需求设计' } });
        const client = new QueryClient();
        const { result } = renderHook(() => useCardDetailQuery('req-1', 'research_1', false), {
            wrapper: ({ children }) => createElement(QueryClientProvider, { client }, children),
        });
        await vi.waitFor(() => expect(result.current.isSuccess).toBe(true), { timeout: 2000 });
        expect(mocks.get).toHaveBeenCalledTimes(2);
        client.clear();
    });
});
