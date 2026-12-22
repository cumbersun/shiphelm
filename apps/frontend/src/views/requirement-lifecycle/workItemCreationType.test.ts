import assert from 'node:assert/strict';
import test from 'node:test';
import { getNodeTaskCreationType, getWorkItemInteractionType } from './workItemInteractionType.ts';
import { buildInlineTaskCreatePayload, toInlineTaskDraftSnapshot, fromInlineTaskDraftSnapshot } from './taskManagementDraft.ts';

test('manual task types come from node rules, including empty nodes and mixed types', () => {
    assert.deepEqual(getNodeTaskCreationType({ title: '自定义', defaultTaskRules: [
        { taskKind: 'operation', taskSubType: 'release' },
        { taskKind: 'operation', taskSubType: 'review' },
        { taskKind: 'operation', taskSubType: 'release' },
    ] }), 'release');
    assert.deepEqual(getNodeTaskCreationType({ title: '需求发布' }), 'release');
    assert.deepEqual(getNodeTaskCreationType({ title: '开发' }), 'delivery');
    assert.deepEqual(getNodeTaskCreationType({ defaultTaskRules: [{ taskKind: 'operation' }] }), 'default');
    assert.equal(getNodeTaskCreationType({ title: '需求发布', defaultTaskRules: [
        { taskKind: 'delivery' }, { taskKind: 'operation', taskSubType: 'release' },
    ] }), 'delivery');
});

test('system information and quality review tasks without a type use delivery interaction', () => {
    assert.equal(getWorkItemInteractionType({ taskKind: null, taskSubType: null, nodeTitle: '需求提出' }), 'delivery');
    assert.equal(getWorkItemInteractionType({ taskKind: null, taskSubType: null, nodeTitle: '需求方案设计' }), 'delivery');
});

test('manual create submits only fields visible for the inherited type', () => {
    for (const interactionType of ['delivery', 'default', 'review', 'release'] as const) {
        const result = buildInlineTaskCreatePayload({ reqId: 'req', nodeId: 'node', interactionType,
            draft: { id: 'draft', title: '新任务', assigneeUserId: 'user', releaseTag: 'FE', reviewResult: 'passed', plannedStartAt: '2026-09-20', plannedEndAt: '2026-09-21' } });
        assert.equal(result.ok, true);
        if (!result.ok) return;
        assert.equal(result.payload.release_tag, interactionType === 'release' ? 'FE' : undefined);
        assert.equal(result.payload.review_result, interactionType === 'review' ? 'passed' : undefined);
        assert.equal(result.payload.planned_start_at, interactionType === 'delivery' ? '2026-09-20' : undefined);
        assert.equal(result.payload.planned_end_at, '2026-09-21');
        assert.equal(result.payload.estimate_days, interactionType === 'delivery' ? 2 : undefined);
    }
});

test('review result survives draft restore', () => {
    const draft = { id: 'draft', title: '评审', reviewResult: 'failed' as const };
    assert.equal(fromInlineTaskDraftSnapshot(toInlineTaskDraftSnapshot(draft), 'restored').reviewResult, 'failed');
});
