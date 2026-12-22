import { beforeEach, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: mocks }));
import { actOnNotifications, fetchNotificationDetail, fetchNotificationReports, replyToNotification } from './notificationsApi';

const id = '11111111-1111-4111-8111-111111111111';
beforeEach(() => {
    mocks.get.mockReset().mockResolvedValue({ data: {} });
    mocks.post.mockReset().mockResolvedValue({ data: {} });
});

it.each([id, `task_urge:${id}`])('requests a colon-free detail path for %s', async (sourceId) => {
    const signal = new AbortController().signal;
    await fetchNotificationDetail(sourceId, undefined, signal, 'version', sourceId === id ? 'task_urge' : undefined);
    expect(mocks.get).toHaveBeenCalledWith(`/api/notifications/${id}`, { params: { cursor: undefined, sourceVersion: 'version', kind: 'task_urge' }, signal, skipErrorToast: true });
});

it('preserves kind and concurrency tokens for mixed and legacy action targets', async () => {
    await actOnNotifications({ action: 'undo', operationId: 'operation', undoOperationId: 'previous', targets: [
        { id, kind: 'task_urge', version: 'v1', revision: 2 },
        { id: `task_urge:${id}`, version: 'v2', revision: 3 },
        { id: 'ordinary', version: 'v3', revision: 4 },
    ] });
    expect(mocks.post).toHaveBeenCalledWith('/api/notifications/actions', {
        action: 'undo', operationId: 'operation', undoOperationId: 'previous', targets: [
            { id, kind: 'task_urge', version: 'v1', revision: 2 },
            { id, kind: 'task_urge', version: 'v2', revision: 3 },
            { id: 'ordinary', kind: undefined, version: 'v3', revision: 4 },
        ],
    }, { skipErrorToast: true });
});

it('keeps snapshot-based all-read requests intact', async () => {
    await actOnNotifications({ action: 'read', operationId: 'operation', snapshotToken: 'snapshot' });
    expect(mocks.post.mock.calls[0][1]).toEqual({ action: 'read', operationId: 'operation', snapshotToken: 'snapshot', targets: undefined });
});

it('keeps ordinary paths encoded and passes reply/report parameters', async () => {
    await fetchNotificationDetail('ordinary/with space', 'next', undefined, 'v');
    expect(mocks.get.mock.calls[0][0]).toBe('/api/notifications/ordinary%2Fwith%20space');
    await fetchNotificationReports('ordinary', 'cursor', 'v');
    expect(mocks.get.mock.calls[1]).toEqual(['/api/notifications/ordinary/reports', { params: { cursor: 'cursor', sourceVersion: 'v', kind: undefined }, skipErrorToast: true }]);
    const payload = { content: 'reply', contentFormat: 'markdown' as const, mentionedUserIds: [], attachments: [] };
    await replyToNotification('ordinary', 'target', 'comment', payload, 'retry', 'v');
    expect(mocks.post).toHaveBeenCalledWith('/api/notifications/ordinary/replies', { ...payload, targetId: 'target', targetType: 'comment', clientRequestId: 'retry' }, { params: { sourceVersion: 'v', kind: undefined }, skipErrorToast: true });
});


it.each([id, `announcement:${id}`, `ANNOUNCEMENT:${id}`])('requests a colon-free announcement detail path for %s', async (sourceId) => {
    await fetchNotificationDetail(sourceId, undefined, undefined, 'v1', sourceId === id ? 'announcement' : undefined);
    expect(mocks.get).toHaveBeenCalledWith(`/api/notifications/${id}`, { params: { cursor: undefined, sourceVersion: 'v1', kind: 'announcement' }, signal: undefined, skipErrorToast: true });
});

it('normalizes legacy announcement action targets while preserving their concurrency tokens', async () => {
    await actOnNotifications({ action: 'archive', operationId: 'operation', targets: [
        { id: `announcement:${id}`, kind: 'announcement', version: 'v1', revision: 7 },
        { id, kind: 'task_urge', version: 'v2', revision: 3 },
    ] });
    expect(mocks.post.mock.calls[0][1].targets).toEqual([
        { id, kind: 'announcement', version: 'v1', revision: 7 },
        { id, kind: 'task_urge', version: 'v2', revision: 3 },
    ]);
});
