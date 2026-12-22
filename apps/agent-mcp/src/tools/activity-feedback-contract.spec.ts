import { describe, expect, it, vi } from 'vitest';
import { ActivityListTool } from './activity-list.tool';
import { feedbackGetResult } from './business-read.tools';
import { activityItem, activityListResult, requirementListResult } from './read-result';

const item = { id: 'comment-id', item_type: 'comment', object_type: 'feedback', object_id: 'feedback-id', content: 'only this run', mentioned_user_ids: [], attachments: [], reply_count: 0, occurred_at: '2026-11-10T00:00:00Z' };
describe('feedback activity read contract', () => {
    it('preserves feedback comment and reply identity in the tool response', async () => {
        const api = { request: vi.fn().mockResolvedValue({ object_type: 'feedback', object_id: 'feedback-id', items: [item, { ...item, id: 'reply-id', item_type: 'reply', parent_item_id: item.id }], has_more: false }) };
        const result = await new ActivityListTool(api as never).handle({ object_type: 'feedback', object_id: 'FB-635' });
        expect(result.isError).toBeUndefined();
        expect(result.structuredContent).toMatchObject({ ok: true, result: { object_type: 'feedback', items: [{ id: 'comment-id', object_type: 'feedback' }, { id: 'reply-id', parent_item_id: 'comment-id' }] } });
    });
    it('rejects unrelated object types in both page and item contracts', () => {
        expect(activityItem.safeParse({ ...item, object_type: 'credential' }).success).toBe(false);
        expect(activityListResult.safeParse({ object_type: 'credential', object_id: 'x', items: [], has_more: false }).success).toBe(false);
    });
});

it('preserves action-specific values for an independently discoverable suspend request', () => {
    const action = { code: 'suspend', requiredFields: ['suggestionEvaluation.conclusion'], allowedFieldValues: { 'suggestionEvaluation.conclusion': ['无法判断'] } };
    const parsed = feedbackGetResult.parse({ id: 'feedback-id', feedbackNo: 'FB-635', version: 3, allowedActions: [action], fieldRules: {}, blockedReasons: [] });
    expect(parsed.allowedActions[0]).toEqual(action);
});

it('keeps the opted-in native workflow axis in a requirement detail page', () => {
    const parsed = requirementListResult.parse({ total:1, requirements:[{ id:'req-id', requirement_no:'REQ-1', title:'x', status:'in_progress', priority:'P1', owner:null, current_phase_code:'qa', expected_go_live:null, updated_at:'2026-11-10T00:00:00Z', workflow_status:'测试中' }] });
    expect(parsed.requirements[0]).toMatchObject({ current_phase_code:'qa', workflow_status:'测试中' });
});
