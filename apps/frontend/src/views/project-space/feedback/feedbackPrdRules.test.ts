import { describe, expect, it } from 'vitest';
import type { FeedbackAttributes, FeedbackDetail } from '@/api/feedbackApi';
import { FEEDBACK_CLIENTS, FEEDBACK_SITES, FEEDBACK_TAGS, feedbackCreationAttributeError, feedbackSiteValues } from './feedbackAttributeChoices';
import { feedbackActionInput, feedbackDefaultModuleData } from './feedbackModules';

describe('PRD field contracts', () => {
    const attributes: FeedbackAttributes = { site: ['欧洲站', '日本站'], clientTypes: ['FE', 'iOS'], tagIds: ['其他'], businessModuleId: 'module-1', businessModule: '模块', collaborationBusinessIds: [] };
    it('accepts multiple sites within one branch category, multiple clients and a single feedback tag', () => {
        expect([FEEDBACK_SITES.length, FEEDBACK_CLIENTS.length, FEEDBACK_TAGS.length]).toEqual([14, 16, 6]);
        expect(feedbackCreationAttributeError(attributes)).toBe('');
        expect(feedbackSiteValues('日本站')).toEqual(['日本站']);
        for (const change of [{ site: [] }, { site: ['未知站点'] }, { clientTypes: [] }, { clientTypes: ['web'] }, { tagIds: ['其他', '涉及资损'] }]) {
            expect(feedbackCreationAttributeError({ ...attributes, ...change })).not.toBe('');
        }
        for (const site of [['主站CEX', '主站DEX（Web3）'], ['主站', '日本站']]) {
            expect(feedbackCreationAttributeError({ ...attributes, site })).toBe('所属站点只能选择一个一级分类');
        }
    });
    it('allows an empty lead module and the new sites', () => {
        for (const site of ['主站CEX', '主站DEX（Web3）', '全局']) expect(feedbackCreationAttributeError({ ...attributes, site: [site], businessModuleId: undefined })).toBe('');
    });
    it('preserves explicit No independently from pass/return actions', () => {
        const detail = { feedbackType: 'issue', currentStep: 'ts_confirmation', version: 1, allowedActions: [{ code: 'confirm_pass' }, { code: 'suspend' }] } as FeedbackDetail;
        const data = feedbackDefaultModuleData(detail, { completed: false, comment: '尚未完成' });
        expect(data.completed).toBe(false);
        expect(feedbackActionInput(detail, 'confirm_pass', data).fields).toEqual({ confirmation: data });
        expect(() => feedbackActionInput(detail, 'suspend', data, '等待处理', '2026-10-20T00:00:00Z')).toThrow('当前节点不支持该操作');
    });
    it('defaults only empty review fields and retains conditional descriptions', () => {
        const detail = { feedbackType: 'issue', currentStep: 'ts_review' } as FeedbackDetail;
        const data = feedbackDefaultModuleData(detail, { accuracy: { result: '修正回复', problemDescription: '需要修正' }, productSuggestion: '有' });
        expect(data).toMatchObject({ accuracy: { result: '修正回复', problemDescription: '需要修正' }, timeliness: { result: '检查通过' }, productSuggestion: '有' });
    });
});
