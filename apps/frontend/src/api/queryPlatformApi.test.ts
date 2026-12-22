import { describe, expect, test, vi } from 'vitest';

const request = vi.hoisted(() => ({ post: vi.fn(), patch: vi.fn() }));
vi.mock('@/utils/request', () => ({
    request,
    getApiErrorCode: (error: unknown) => error instanceof Error ? String((error as Error & { apiCode?: string | number }).apiCode ?? '') : '',
}));

import { patchQueryView, queryGroupsPlatform, searchQueryPlatform } from './queryPlatformApi';

describe('通用查询错误提示', () => {
    test('空间无权时提示查询权限不足', async () => {
        request.post.mockRejectedValueOnce(Object.assign(new Error('forbidden'), { apiCode: 403 }));

        await expect(searchQueryPlatform({ entity: 'schedule', filter: {} }))
            .rejects.toThrow('无权查看该空间的查询数据。');
        expect(request.post).toHaveBeenCalledWith('/api/query/search', expect.anything(), { skipErrorToast: true });
    });

    test('关联需求不存在或不可访问时提示中文信息', async () => {
        request.post.mockRejectedValueOnce(Object.assign(new Error('requirement not found'), { apiCode: 404 }));

        await expect(queryGroupsPlatform({ entity: 'requirement_bug', filter: {}, groupBy: [] }))
            .rejects.toThrow('关联需求不存在或已不可访问。');
    });
});


test('name lookup can handle errors locally without changing ordinary requirement query toasts', async () => {
    request.post.mockRejectedValue(new Error('名称查询失败'));
    const payload = { entity: 'requirement', filter: { field: 'id', operator: 'equals', value: 'req-id' } };
    await expect(searchQueryPlatform(payload, { skipErrorToast: true })).rejects.toThrow('名称查询失败');
    expect(request.post).toHaveBeenLastCalledWith('/api/query/search', payload, { skipErrorToast: true });
    await expect(searchQueryPlatform(payload)).rejects.toThrow('名称查询失败');
    expect(request.post).toHaveBeenLastCalledWith('/api/query/search', payload, undefined);
});

test('accepts cancellation alongside local error handling', async () => {
    request.post.mockResolvedValue({ data: { items: [], pagination: { total: 0 } } });
    const signal = new AbortController().signal;
    const payload = { entity: 'requirement', filter: {} };
    await searchQueryPlatform(payload, signal);
    expect(request.post).toHaveBeenLastCalledWith('/api/query/search', payload, { signal });
    await searchQueryPlatform(payload, { signal, skipErrorToast: true });
    expect(request.post).toHaveBeenLastCalledWith('/api/query/search', payload, { signal, skipErrorToast: true });
});

test('description save can handle errors inline while ordinary view saves keep global feedback', async () => {
    request.patch.mockResolvedValue({ data: { id: 'view-a' } });
    await patchQueryView('view-a', {}, { skipErrorToast: true });
    expect(request.patch).toHaveBeenLastCalledWith('/api/query/views/view-a', {}, { skipErrorToast: true });
    await patchQueryView('view-a', {});
    expect(request.patch).toHaveBeenLastCalledWith('/api/query/views/view-a', {}, undefined);
});
