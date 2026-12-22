import { showNotification } from '@gate/gate-ui';
import { describe, expect, it, vi } from 'vitest';
import { feedbackValidationMessage, notifyFeedbackValidation } from './feedbackValidation';

describe('feedback validation feedback', () => {
    it('reports all actionable field messages without API paths at the top center', () => {
        const message = feedbackValidationMessage({ fieldErrors: { 'issueEvaluation.issueType': '请选择问题类型', links: '请关联 Bug', 'duplicate.type': '请选择问题类型' } }, '请检查填写内容');
        expect(message).toBe('请选择问题类型；请关联 Bug');
        notifyFeedbackValidation(message);
        expect(vi.mocked(showNotification)).toHaveBeenLastCalledWith({ type: 'error', position: 'top-center', message, autoClose: 6000 });
    });
    it('uses a readable API error when no field errors were supplied', () => {
        expect(feedbackValidationMessage(new Error('请检查填写内容'), '失败')).toBe('请检查填写内容');
    });
});
