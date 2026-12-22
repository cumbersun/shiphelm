import { describe, expect, it } from 'vitest';
import type { FeedbackDetail } from '@/api/feedbackApi';
import { feedbackActionInput, feedbackActionsForDraft, feedbackModuleViews, feedbackSuggestionPayload } from './feedbackModules';

function detail(kind: 'suggestion' | 'issue', step = 'ts_confirmation'): FeedbackDetail {
    return { feedbackType: kind, stage: 'pending_confirmation', currentStep: step, version: 4,
        nodeData: { confirmation: { comment: '草稿' } }, nodeResults: {}, nodeResultValidity: {},
        allowedActions: [{ code: 'confirm_pass', requiredFields: [] }, { code: 'return_processing', requiredFields: [] }],
    } as unknown as FeedbackDetail;
}

describe('feedback modules and accepted branch payloads', () => {
    it.each([
        ['suggestion', 'suggestion_evaluation', 'suggestionEvaluation', { conclusion: '有效建议', suggestionType: '功能优化', priority: 'P1', complexity: 'L1', reply: '原回复' }],
        ['issue', 'issue_evaluation', 'issueEvaluation', { engineeringConclusion: '确认 Bug', issueType: '交互问题', comment: 'QC 原意见' }],
        ['issue', 'issue_processing', 'issueEvaluation', { engineeringConclusion: '确认 Bug', issueType: '性能问题', comment: '原根因' }],
    ] as const)('only shows the current %s %s form when its old result is invalid', (kind, step, key, data) => {
        const result = { submissionId: 'old', data, submittedBy: 'user', submittedAt: '', attachmentIds: [] };
        const value = { ...detail(kind, step), stage: 'processing', nodeData: { [key]: data }, nodeResults: { [key]: result }, nodeResultValidity: { [key]: { submissionId: 'old', valid: false, submittedVersion: 2, cycleNo: 1, nodeAttempt: 3 } } } as FeedbackDetail;
        const views = feedbackModuleViews(value);
        expect(views.map((view) => `${view.key}:${view.source}`)).toEqual([`${key}:draft`]);
        expect(views[0].data).toEqual(data);
        expect(value.nodeResults).toEqual({ [key]: result });
    });
    it.each(['suggestion', 'issue'] as const)('shows one current confirmation for a returned %s while retaining its stored result', (kind) => {
        const value = detail(kind);
        value.nodeResults.confirmation = { submissionId: 'old-confirm', data: { comment: '旧确认' }, submittedBy: 'ts', submittedAt: '2026-10-12', attachmentIds: [] };
        value.nodeResultValidity.confirmation = { submissionId: 'old-confirm', valid: false, submittedVersion: 2, cycleNo: 1, nodeAttempt: 3 };
        expect(feedbackModuleViews(value).filter((view) => view.key === 'confirmation').map(({ source, data }) => ({ source, data }))).toEqual([{ source: 'draft', data: { comment: '草稿' } }]);
        expect(value.nodeResults.confirmation.data.comment).toBe('旧确认');
        value.stage = 'pending_review'; value.currentStep = 'ts_review';
        expect(feedbackModuleViews(value).filter((view) => view.key === 'confirmation').map((view) => view.source)).toEqual(['formal']);
    });
    it('rejects a legacy upgrade action even when returned by an old backend', () => {
        const value = detail('suggestion');
        value.allowedActions.push({ code: 'escalate', requiredFields: [] });
        expect(feedbackActionsForDraft(value, {}).map((item) => item.code)).toEqual(['confirm_pass', 'return_processing']);
        expect(() => feedbackActionInput(value, 'escalate', {})).toThrow('当前节点不支持该操作');
    });
    it('keeps issue QC, old processing and current confirmation independently visible', () => {
        const value = detail('issue');
        if (value.feedbackType !== 'issue') throw new Error('fixture');
        value.nodeResults = {
            issueEvaluation: { submissionId: 'qc', data: { comment: '保留 QC' }, submittedBy: 'qc-user', submittedAt: '2026-10-09', attachmentIds: [] },
            issueProcessing: { submissionId: 'old', data: { rootCause: '旧根因' }, submittedBy: 'handler', submittedAt: '2026-10-09', attachmentIds: [] },
        };
        value.nodeResultValidity = { issueEvaluation: { submissionId: 'qc', valid: true, submittedVersion: 1, cycleNo: 1, nodeAttempt: 2 }, issueProcessing: { submissionId: 'old', valid: false, submittedVersion: 2, cycleNo: 1, nodeAttempt: 3 } };
        expect(feedbackModuleViews(value).map(({ key, source, valid }) => ({ key, source, valid }))).toEqual([
            { key: 'issueEvaluation', source: 'formal', valid: true }, { key: 'issueProcessing', source: 'formal', valid: false }, { key: 'confirmation', source: 'draft', valid: false },
        ]);
        value.stage = 'processing'; value.currentStep = 'issue_processing';
        value.nodeData = { issueProcessing: { rootCause: '重新处理' } };
        const views = feedbackModuleViews(value);
        expect(views.find((v) => v.key === 'issueProcessing' && v.source === 'formal')).toBeUndefined();
        expect(value.nodeResults.issueProcessing?.data.rootCause).toBe('旧根因');
        expect(views.map((v) => `${v.key}:${v.source}`)).toEqual(['issueEvaluation:draft']);
        expect(views[0].data.comment).toBe('保留 QC');
    });
    it('never shows issue modules for suggestions and keeps closed formal review', () => {
        const value = detail('suggestion', 'closed');
        value.stage = 'closed';
        if (value.feedbackType !== 'suggestion') throw new Error('fixture');
        value.nodeResults.review = { submissionId: 'review', data: { timeliness: '持续提升' }, submittedBy: 'reviewer', submittedAt: '2026-10-09', attachmentIds: [] };
        expect(feedbackModuleViews(value).map((v) => v.key)).toEqual(['review']);
    });
    it('uses the actual stage for cumulative results and hides later modules after a return', () => {
        const value = detail('issue', 'ts_review');
        value.stage = 'pending_review';
        value.nodeData = { review: { timeliness: { result: '检查通过' } } };
        const result = { submissionId: 'submission', submittedBy: 'user', submittedAt: '2026-10-09', attachmentIds: [] };
        value.nodeResults = { issueEvaluation: { ...result, data: { engineeringConclusion: '确认 Bug' } }, issueProcessing: { ...result, data: { rootCause: '根因' } }, confirmation: { ...result, data: { comment: '确认' } } };
        expect(feedbackModuleViews(value).map((view) => view.key)).toEqual(['issueEvaluation', 'issueProcessing', 'confirmation', 'review']);
        value.stage = 'processing'; value.currentStep = 'issue_processing'; value.nodeData = { issueProcessing: { rootCause: '重新处理' } };
        expect(feedbackModuleViews(value).map((view) => `${view.key}:${view.source}`)).toEqual(['issueEvaluation:draft']);
        value.stage = 'pending_acceptance'; value.currentStep = 'acceptance';
        expect(feedbackModuleViews(value)).toEqual([]);
    });
    it.each(['无效建议', '无法判断'])('submits only visible fields for %s without clearing local values', (conclusion) => {
        const draft = { conclusion, reply: '说明', priority: 'P1', suggestionType: '交互优化', complexity: 'L3' };
        expect(feedbackSuggestionPayload(draft)).toEqual({ conclusion, reply: '说明' });
        expect(draft.priority).toBe('P1');
    });
    it('cannot override a server destination or use an unavailable action', () => {
        const value = detail('issue');
        expect(feedbackActionInput(value, 'return_processing', { comment: '退回', targetStage: 'closed', passed: true })).toEqual({ action: 'return_processing', expectedVersion: 4, fields: { confirmation: { comment: '退回' } } });
        expect(() => feedbackActionInput(value, 'close', {})).toThrow('当前节点');
    });
    it('allows suspension for valid or unknown suggestions only when authorized', () => {
        const value = detail('suggestion', 'suggestion_evaluation');
        value.stage = 'processing';
        value.allowedActions = [{ code: 'submit_processing', requiredFields: [] }, { code: 'suspend', requiredFields: ['suspendReason'] }];
        for (const conclusion of ['有效建议', '无法判断']) expect(feedbackActionsForDraft(value, { conclusion }).map((action) => action.code)).toContain('suspend');
        for (const conclusion of ['无效建议', '计划支持', '长期规划', '']) {
            expect(feedbackActionsForDraft(value, { conclusion }).map((action) => action.code)).not.toContain('suspend');
            expect(() => feedbackActionInput(value, 'suspend', { conclusion }, '等待')).toThrow('当前节点');
        }
        value.allowedActions = [{ code: 'submit_processing', requiredFields: [] }];
        expect(feedbackActionsForDraft(value, { conclusion: '无法判断' }).map((action) => action.code)).not.toContain('suspend');
    });
});

it('browses future nodes without exposing editable drafts or mutating the actual stage', () => {
 const value=detail('issue');
 const before=JSON.stringify(value);
 expect(feedbackModuleViews(value,'pending_review')).toMatchObject([{key:'review',data:{}}]);
 expect(JSON.stringify(value)).toBe(before);
});
