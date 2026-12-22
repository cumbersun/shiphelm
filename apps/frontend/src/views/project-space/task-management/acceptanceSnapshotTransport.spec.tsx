import { afterAll, afterEach, beforeAll, expect, test } from 'vitest';
import { setupServer } from 'msw/node';
import { http, HttpResponse } from 'msw';
import { request } from '@/utils/request';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import {
    getAcceptanceReviewContext, listAcceptanceSnapshots, getAcceptanceSnapshot,
    getAcceptanceSnapshotAttachment,
} from '@/api/acceptanceSnapshotApi';

const origin = 'https://acceptance-snapshot.test';
const server = setupServer();
const previousBaseURL = request.defaults.baseURL;
const previousUser = useCurrentUserStore.getState().user;
const requirementId = '11111111-1111-4111-8111-111111111111';
const snapshotId = '22222222-2222-4222-8222-222222222222';
const attachmentId = '33333333-3333-4333-8333-333333333333';
const base = `${origin}/api/requirements/${requirementId}`;
const metadata = { id: snapshotId, requirementId, workItemId: 'pd-work-item', reportVersion: 3, submittedBy: 'pd', submittedAt: '2026-11-02T01:00:00Z', completedAt: '2026-11-02T02:00:00Z' };
beforeAll(() => { request.defaults.baseURL = origin; server.listen({ onUnhandledRequest: 'error' }); });
afterEach(() => { server.resetHandlers(); useCurrentUserStore.setState({ user: previousUser }); });
afterAll(() => { server.close(); request.defaults.baseURL = previousBaseURL; });

test('冻结报告接口解包只读上下文、版本列表及报告原文，不读取可编辑报告', async () => {
    const context = { requirementId, requirementNo: 'REQ-1', title: '验收需求', spaceId: 'space', readOnly: true, snapshots: [metadata] };
    const report = { ...metadata, readOnly: true, content: { schemaVersion: 1, resultHtml: '<p>完成时提交版本</p>' }, bugIds: ['bug-1'], attachments: [] };
    server.use(
        http.get(`${base}/acceptance-review-context`, () => HttpResponse.json({ code: 200, data: context })),
        http.get(`${base}/acceptance-snapshots`, () => HttpResponse.json({ code: 200, data: { snapshots: [metadata] } })),
        http.get(`${base}/acceptance-snapshots/${snapshotId}`, () => HttpResponse.json({ code: 200, data: report })),
    );
    expect(await getAcceptanceReviewContext(requirementId)).toEqual(context);
    expect(await listAcceptanceSnapshots(requirementId)).toEqual([metadata]);
    expect(await getAcceptanceSnapshot(requirementId, snapshotId)).toEqual(report);
});

test('附件通过当前身份的受限接口取得字节，转派撤权后保留403，不返回历史缓存', async () => {
    const currentUser = '44444444-4444-4444-8444-444444444444';
    useCurrentUserStore.setState({ user: { userId: currentUser, user_key: 'reviewer', username: '复核人', roles: [], is_super_admin: false } });
    let allowed = true;
    server.use(http.get(`${base}/acceptance-snapshots/${snapshotId}/attachments/${attachmentId}/content`, ({ request: incoming }) => {
        expect(incoming.headers.get('X-User-Id')).toBe(currentUser);
        return allowed
            ? new HttpResponse(new Uint8Array([137, 80, 78, 71]).buffer, { headers: { 'Content-Type': 'image/png', 'Cache-Control': 'private, no-store' } })
            : HttpResponse.json({ code: 403, message: '无权查看报告' }, { status: 403 });
    }));
    const body = await getAcceptanceSnapshotAttachment(requirementId, snapshotId, attachmentId);
    expect(body.size).toBe(4);
    expect(body.type).toBe('image/png');
    allowed = false;
    await expect(getAcceptanceSnapshotAttachment(requirementId, snapshotId, attachmentId)).rejects.toMatchObject({ status: 403 });
});

test('未揭晓或无权限的上下文错误不降级为空列表，服务异常也不回退当前草稿', async () => {
    server.use(
        http.get(`${base}/acceptance-review-context`, () => HttpResponse.json({ code: 403, message: '无权查看报告' }, { status: 403 })),
        http.get(`${base}/acceptance-snapshots`, () => HttpResponse.json({ code: 500, message: '读取失败' }, { status: 500 })),
        http.get(`${base}/acceptance-snapshots/${snapshotId}`, () => HttpResponse.json({ code: 404, message: '版本不存在' }, { status: 404 })),
    );
    await expect(getAcceptanceReviewContext(requirementId)).rejects.toMatchObject({ status: 403 });
    await expect(listAcceptanceSnapshots(requirementId)).rejects.toMatchObject({ status: 500 });
    await expect(getAcceptanceSnapshot(requirementId, snapshotId)).rejects.toMatchObject({ status: 404 });
});

test('离开报告页可中止上下文、正文和附件请求', async () => {
    const controller = new AbortController();
    controller.abort();
    await expect(getAcceptanceReviewContext(requirementId, controller.signal)).rejects.toMatchObject({ code: 'ERR_CANCELED' });
    await expect(listAcceptanceSnapshots(requirementId, controller.signal)).rejects.toMatchObject({ code: 'ERR_CANCELED' });
    await expect(getAcceptanceSnapshot(requirementId, snapshotId, controller.signal)).rejects.toMatchObject({ code: 'ERR_CANCELED' });
    await expect(getAcceptanceSnapshotAttachment(requirementId, snapshotId, attachmentId, controller.signal)).rejects.toMatchObject({ code: 'ERR_CANCELED' });
});
