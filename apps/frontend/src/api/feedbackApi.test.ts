import { createElement, type ReactNode } from 'react';
import { renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useSearchRequirementsForRelatedQuery } from './requirementApi';
import { afterAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { AxiosError, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios';
import { request } from '@/utils/request';
import { getApiErrorCode } from '@/utils/request';
import { feedbackWriteFailureStatus } from '@/views/project-space/feedback/feedbackWriteAttempt';
import { activityTimelineKey, fetchActivityTimeline } from './activityApi';
import { deleteFeedback, createFeedback, createFeedbackBug, fetchFeedbackDetail, fetchFeedbackHistory, fetchFeedbackAttachments, fetchFeedbackAttachmentDownloadURL, getFeedbackAttachmentContentUrl, executeFeedbackAction, associateFeedback, dissociateFeedback, saveFeedbackDraft, type FeedbackDetail } from './feedbackApi';

const originalAdapter = request.defaults.adapter;
const adapter = vi.fn<(config: InternalAxiosRequestConfig) => Promise<AxiosResponse>>();
function reply(data: unknown) {
    adapter.mockImplementationOnce(async (config) => ({ data, status: 200, statusText: 'OK', headers: {}, config }));
}
const detail = {
    id: 'feedback/a', feedbackNo: 'FB-1', feedbackType: 'issue', spaceId: 'space-a', title: '反馈', description: '描述', businessId: null,
    userInfo: {}, stage: 'processing', currentStep: 'issue_processing', isSuspended: false, suspendReason: null, resolution: null,
    version: 3, cycleNo: 1, nodeAttempt: 5, createdBy: 'creator', updatedBy: 'reader', createdAt: '2026-10-09T00:00:00Z', updatedAt: '2026-10-09T01:00:00Z', closedAt: null,
    participants: [], currentAssignees: [], links: [], attachments: [], allowedActions: [], blockedReasons: [],
    fieldRules: { 'issueEvaluation.comment': { visible: true, readOnly: true, required: false } },
    nodeData: { issueProcessing: { rootCause: '重新处理' } },
    nodeResults: { issueEvaluation: { submissionId: 'qc', submittedBy: 'QC', submittedAt: '2026-10-09T00:00:00Z', data: { comment: '已评估' }, attachmentIds: [] } },
    nodeResultValidity: { issueEvaluation: { submissionId: 'qc', submittedVersion: 1, cycleNo: 1, nodeAttempt: 2, valid: true } },
} satisfies FeedbackDetail;

describe('feedback read contracts through shared Axios interceptors', () => {
    beforeEach(() => { adapter.mockReset(); request.defaults.adapter = adapter; });
    afterAll(() => { request.defaults.adapter = originalAdapter; });
    it('reuses Activity timeline pagination and keeps feedback cache separate from requirements', async () => {
        const timeline = { objectType: 'feedback', objectId: 'feedback-a', spaceId: 'space-a', requirementId: '', items: [], nextCursor: 'next', hasMore: true, permissions: { canComment: true, canCreateTopic: true, canViewSystemEvents: true }, serverTime: 0 };
        reply({ code: 200, data: timeline, message: 'success' });
        expect(await fetchActivityTimeline({ objectType: 'feedback', objectId: 'feedback-a', cursor: 'opaque', pageSize: 10 })).toEqual(timeline);
        expect(adapter.mock.calls[0][0]).toMatchObject({ url: '/api/activity/timeline', params: { objectType: 'feedback', objectId: 'feedback-a', cursor: 'opaque', pageSize: 10 } });
        expect(activityTimelineKey('feedback', 'feedback-a')).not.toEqual(activityTimelineKey('requirement', 'feedback-a'));
    });
    it('uses the encoded feedback path and the shared envelope unwrapping', async () => {
        reply({ code: 200, data: detail, message: 'success' });
        const signal = new AbortController().signal;
        expect(await fetchFeedbackDetail(detail.id, signal)).toEqual(detail);
        expect(adapter.mock.calls[0][0]).toMatchObject({ url: '/api/feedbacks/feedback%2Fa', signal, skipErrorToast: true });
    });
    it('creates feedback with optional text attributes and the stable client operation key', async () => {
        const input = { spaceId: 'space-a', feedbackType: 'issue' as const, title: '反馈', description: '<p>描述</p>', businessId: 'business-a', attributes: { site: '', businessModule: '', collaborationBusinessIds: [], clientTypes: ['web'], tagIds: ['tag-a'] }, userInfo: {} };
        reply({ code: 201, data: { operationId: 'created', detail } });
        await createFeedback(input, 'stable-create');
        const config = adapter.mock.calls[0][0];
        expect(config.url).toBe('/api/feedbacks');
        expect(config.headers.get('Idempotency-Key')).toBe('stable-create');
        expect(JSON.parse(config.data)).toEqual(input);
    });
    it('soft deletes with a version and a stable key and rejects a mismatched receipt', async () => {
        const receipt = { id: detail.id, deleted: true, operationId: 'deleted' };
        reply({ code: 200, data: receipt });
        expect(await deleteFeedback(detail.id, 3, 'stable-delete')).toEqual(receipt);
        const config = adapter.mock.calls[0][0];
        expect(config).toMatchObject({ method: 'delete', url: '/api/feedbacks/feedback%2Fa' });
        expect(config.headers.get('Idempotency-Key')).toBe('stable-delete');
        expect(JSON.parse(config.data)).toEqual({ expectedVersion: 3 });
        reply({ code: 200, data: { ...receipt, id: 'other' } });
        await expect(deleteFeedback(detail.id, 3, 'stable-delete')).rejects.toThrow();
    });
    it('composes original Bug fields with feedback version and validates the atomic response', async () => {
        const input = { expectedVersion: 3, bug: { title: '新 BUG', description: '步骤', severity: 'major' as const, bugType: 'functional', clientType: ['fe'], discoveryMethod: 'qc_test', discoveryPhase: 'test', reproducible: 'consistent' as const, assigneeUserIds: ['user-a'] } };
        reply({ code: 201, data: { operationId: 'created-bug', detail, linkId: 'link-a', bug: { id: 'bug-a' } } });
        await createFeedbackBug(detail.id, input, 'stable-bug');
        const config = adapter.mock.calls[0][0];
        expect(config.url).toBe('/api/feedbacks/feedback%2Fa/bugs');
        expect(config.headers.get('Idempotency-Key')).toBe('stable-bug');
        expect(JSON.parse(config.data)).toEqual(input);
        reply({ code: 201, data: { operationId: 'created-bug', detail, bug: { id: 'bug-a' } } });
        await expect(createFeedbackBug(detail.id, input, 'stable-bug')).rejects.toThrow('反馈 Bug 创建响应不匹配');
    });
    it.each([400, 409, 500])('preserves HTTP %i after the shared request interceptor for safe write retry', async (status) => {
        adapter.mockImplementationOnce(async (config) => {
            const response = { data: { code: status, errorCode: status === 409 ? 'VERSION_CONFLICT' : 'INVALID_REQUEST', message: '保存失败' }, status, statusText: 'Error', headers: {}, config };
            throw new AxiosError('failed', 'ERR_BAD_RESPONSE', config, undefined, response);
        });
        const failure = await saveFeedbackDraft(detail.id, { expectedVersion: 3, title: '更新' }, 'stable').catch((error: unknown) => error);
        expect(feedbackWriteFailureStatus(failure)).toBe(status);
        expect(getApiErrorCode(failure)).toBe(status === 409 ? 'VERSION_CONFLICT' : 'INVALID_REQUEST');
    });
    it('preserves structured feedback field errors through the shared interceptor', async () => {
        adapter.mockImplementationOnce(async (config) => {
            const response = { data: { code: 400, errorCode: 'FIELD_VALIDATION_ERROR', message: '请检查填写内容', data: { fieldErrors: { 'issueProcessing.rootCause': '请填写问题根因', invalid: 12 } } }, status: 400, statusText: 'Bad Request', headers: {}, config };
            throw new AxiosError('failed', 'ERR_BAD_RESPONSE', config, undefined, response);
        });
        await expect(executeFeedbackAction(detail.id, { action: 'submit_processing', expectedVersion: 3, fields: { issueProcessing: {} } }, 'stable')).rejects.toMatchObject({ status: 400, apiCode: 'FIELD_VALIDATION_ERROR', fieldErrors: { 'issueProcessing.rootCause': '请填写问题根因' } });
    });
    it('preserves cursor pagination and empty formal history', async () => {
        reply({ code: 200, data: { items: [], nextCursor: '' }, message: 'success' });
        expect(await fetchFeedbackHistory('feedback-a', { pageSize: 20, cursor: 'opaque' })).toEqual({ items: [], nextCursor: '' });
        expect(adapter.mock.calls[0][0]).toMatchObject({ url: '/api/feedbacks/feedback-a/history', params: { pageSize: 20, cursor: 'opaque' }, skipErrorToast: true });
    });
    it('uses the general attachment endpoint with feedback scope and module pagination', async () => {
        reply({ code: 200, data: { list: [], total: 0 }, message: 'success' });
        expect(await fetchFeedbackAttachments('feedback-a', { moduleKey: 'issueProcessing', page: 2, pageSize: 20 })).toEqual({ list: [], total: 0 });
        expect(adapter.mock.calls[0][0]).toMatchObject({ url: '/api/attachments', params: { entityType: 'feedback', entityId: 'feedback-a', moduleKey: 'issueProcessing', page: 2, pageSize: 20 } });
    });
    it('uses the binding ID and historical submission ID when requesting a signed download', async () => {
        const download = { url: 'https://objects.example.test/signed', fileName: '原始文件名.md', expiresIn: 180 };
        reply({ code: 200, data: download, message: 'success' });
        expect(await fetchFeedbackAttachmentDownloadURL('file/a', 'submission/a')).toEqual(download);
        expect(adapter.mock.calls[0][0]).toMatchObject({ url: '/api/attachments/file%2Fa/download-url', params: { submissionId: 'submission/a' } });
        expect(getFeedbackAttachmentContentUrl('file/a', 'submission/a')).toBe('/api/attachments/file%2Fa/content?submissionId=submission%2Fa');
        expect(getFeedbackAttachmentContentUrl('file/a')).toBe('/api/attachments/file%2Fa/content');
    });
    it('rejects empty attachment IDs without issuing a request', async () => {
        await expect(fetchFeedbackAttachments('')).rejects.toThrow('反馈 ID 不能为空');
        await expect(fetchFeedbackAttachmentDownloadURL(' ')).rejects.toThrow('附件 ID 不能为空');
        expect(() => getFeedbackAttachmentContentUrl('')).toThrow('附件 ID 不能为空');
        expect(adapter).not.toHaveBeenCalled();
    });
    it('posts the current version and a stable action key without a client target stage', async () => {
        reply({ code: 200, data: { operationId: 'server-operation', detail }, message: 'success' });
        const input = { action: 'return_processing', expectedVersion: 2, fields: { confirmation: { comment: '重新处理' } } } as const;
        const result = await executeFeedbackAction(detail.id, input, 'stable-key');
        expect(result.detail).toEqual(detail);
        const config = adapter.mock.calls[0][0];
        expect(config.url).toBe('/api/feedbacks/feedback%2Fa/actions');
        expect(config.method).toBe('post');
        expect(config.headers.get('Idempotency-Key')).toBe('stable-key');
        expect(JSON.parse(config.data)).toEqual(input);
    });
    it('requires a stable action key and validates the returned feedback identity', async () => {
        await expect(executeFeedbackAction(detail.id, { action: 'return_processing', expectedVersion: 2 }, '')).rejects.toThrow('操作标识不能为空');
        expect(adapter).not.toHaveBeenCalled();
        reply({ code: 200, data: { operationId: 'operation', detail: { ...detail, id: 'foreign' } } });
        await expect(executeFeedbackAction(detail.id, { action: 'return_processing', expectedVersion: 2 }, 'stable')).rejects.toThrow('反馈动作响应不匹配');
    });
    it('saves one node draft with a stable key and version without a workflow action', async () => {
        reply({ code: 200, data: { operationId: 'saved', detail } });
        const input = { expectedVersion: 3, nodeData: { issueProcessing: { rootCause: '待补充' } } };
        expect(await saveFeedbackDraft(detail.id, input, 'same-save')).toEqual({ operationId: 'saved', detail });
        const config = adapter.mock.calls[0][0];
        expect(config).toMatchObject({ method: 'patch', url: '/api/feedbacks/feedback%2Fa', skipErrorToast: true });
        expect(config.headers.get('Idempotency-Key')).toBe('same-save');
        expect(JSON.parse(config.data)).toEqual(input);
    });
    it('adds and removes relations through the feedback endpoint with the current version', async () => {
        reply({ code: 200, data: { operationId: 'linked', detail } });
        const input = { expectedVersion: 3, targetType: 'bug' as const, targetId: 'bug/a' };
        await associateFeedback(detail.id, input, 'link-key');
        let config = adapter.mock.calls[0][0];
        expect(config).toMatchObject({ method: 'post', url: '/api/feedbacks/feedback%2Fa/links' });
        expect(JSON.parse(config.data)).toEqual(input);
        expect(config.headers.get('Idempotency-Key')).toBe('link-key');
        reply({ code: 200, data: { operationId: 'unlinked', detail } });
        await dissociateFeedback(detail.id, 'link/a', 4, 'unlink-key');
        config = adapter.mock.calls[1][0];
        expect(config).toMatchObject({ method: 'delete', url: '/api/feedbacks/feedback%2Fa/links/link%2Fa' });
        expect(JSON.parse(config.data)).toEqual({ expectedVersion: 4 });
        expect(config.headers.get('Idempotency-Key')).toBe('unlink-key');
    });
    it.each(['accept', 'resume'] as const)('uses the common action endpoint for %s without editable fields or a target node', async (action) => {
        reply({ code: 200, data: { operationId: 'server-operation', detail }, message: 'success' });
        const input = { action, expectedVersion: 3 };
        expect(await executeFeedbackAction(detail.id, input, 'stable-key')).toEqual({ operationId: 'server-operation', detail });
        const config = adapter.mock.calls[0][0];
        expect(config.url).toBe('/api/feedbacks/feedback%2Fa/actions');
        expect(config.headers.get('Idempotency-Key')).toBe('stable-key');
        expect(JSON.parse(config.data)).toEqual(input);
    });
    it('rejects a failed business envelope or a different feedback detail', async () => {
        reply({ code: 403, message: '无读取权限' });
        await expect(fetchFeedbackDetail(detail.id)).rejects.toThrow('无读取权限');
        reply({ code: 200, data: { ...detail, id: 'foreign' } });
        await expect(fetchFeedbackDetail(detail.id)).rejects.toThrow('响应不匹配');
    });
    it('preserves HTTP errors and rejects missing IDs without issuing a request', async () => {
        adapter.mockImplementationOnce(async (config) => {
            throw new AxiosError('HTTP 403', undefined, config, undefined, { data: { message: '没有权限查看反馈' }, status: 403, statusText: 'Forbidden', headers: {}, config });
        });
        await expect(fetchFeedbackHistory('feedback-a')).rejects.toThrow('没有权限查看反馈');
        adapter.mockClear();
        await expect(fetchFeedbackDetail('')).rejects.toThrow('反馈 ID 不能为空');
        await expect(fetchFeedbackHistory(' ')).rejects.toThrow('反馈 ID 不能为空');
        expect(adapter).not.toHaveBeenCalled();
    });
});

// The same keyword in two feedback spaces must not reuse another space's options.
describe('feedback Bug related requirement search contract', () => {
    beforeEach(() => { adapter.mockReset(); request.defaults.adapter = adapter; });
    afterAll(() => { request.defaults.adapter = originalAdapter; });
    it('sends the space filter and isolates cached options per space', async () => {
        adapter.mockImplementation(async (config) => {
            const space = new URL(config.url!, 'https://test.invalid').searchParams.get('spaceId');
            return { data: { code: 200, data: { list: [{ id: space, title: space }], hasMore: false, total: 1 } }, status: 200, statusText: 'OK', headers: {}, config };
        });
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client }, children);
        const hook = renderHook(({ spaceId }) => useSearchRequirementsForRelatedQuery('同名需求', { enabled: true, spaceId }), { initialProps: { spaceId: 'space-a' }, wrapper });
        await waitFor(() => expect(hook.result.current.data?.[0].id).toBe('space-a'));
        hook.rerender({ spaceId: 'space-b' });
        await waitFor(() => expect(hook.result.current.data?.[0].id).toBe('space-b'));
        expect(adapter).toHaveBeenCalledTimes(2);
        expect(adapter.mock.calls.map(([config]) => new URL(config.url!, 'https://test.invalid').searchParams.get('spaceId'))).toEqual(['space-a', 'space-b']);
        hook.unmount();
    });
});
