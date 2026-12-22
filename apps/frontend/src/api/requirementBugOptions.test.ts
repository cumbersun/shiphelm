import { beforeEach, expect, it, vi } from 'vitest';
import { fetchRequirementBugStatusOptions } from './queryPlatformApi';
import { request } from '@/utils/request';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));
beforeEach(() => vi.clearAllMocks());

it('returns the server status choices in their official order', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: { items: [
        { value: 'new', displayName: '新建' },
        { value: 'handling', displayName: '处理中' },
        { value: 'resolved', displayName: '已解决' },
        { value: 'closed', displayName: '已关闭' },
        { value: 'reopened', displayName: '重新打开' },
        { value: 'suspended', displayName: '已挂起' },
    ] } });
    expect(await fetchRequirementBugStatusOptions()).toEqual([
        { value: 'new', label: '新建' }, { value: 'handling', label: '处理中' },
        { value: 'resolved', label: '已解决' }, { value: 'closed', label: '已关闭' },
        { value: 'reopened', label: '重新打开' }, { value: 'suspended', label: '已挂起' },
    ]);
    expect(request.get).toHaveBeenCalledWith('/api/query/options?entity=requirement_bug&fieldKey=status');
});

it('preserves empty options and propagates failures without inventing status choices', async () => {
    vi.mocked(request.get).mockResolvedValueOnce({ data: { items: [] } });
    expect(await fetchRequirementBugStatusOptions()).toEqual([]);
    vi.mocked(request.get).mockRejectedValueOnce(new Error('服务暂不可用'));
    await expect(fetchRequirementBugStatusOptions()).rejects.toThrow('服务暂不可用');
});
