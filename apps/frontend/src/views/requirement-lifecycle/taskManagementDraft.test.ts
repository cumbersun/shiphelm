import assert from 'node:assert/strict';
import test from 'node:test';
import { parseWorkItemScheduleDate, serializeWorkItemScheduleDate } from './workItemScheduleDate.ts';
import {
    buildWorkItemAssigneePatchPayload,
    buildWorkItemSchedulePatchPayload,
    buildWorkItemTitlePatchPayload,
    buildInlineTaskCreatePayload,
    createInlineTaskDraft,
    findRequirementNodeByCode,
    resolveInlineTaskNodeId,
    resolveSelectedRequirementNodeId,
    fromInlineTaskDraftSnapshot,
    shouldPromptCurrentUserTaskCreation,
    toInlineTaskDraftSnapshot,
} from './taskManagementDraft.ts';

test('creates an inline task draft without a default assignee', () => {
    const draft = createInlineTaskDraft({
        draftId: 'draft-1',
        preferredAssignee: {
            assigneeUserId: 'u1',
            assigneeName: 'Black',
            assigneeUserKey: 'black-rdj',
        },
        fallbackAssignee: {
            value: 'u2',
            username: 'Fallback',
            userKey: 'fallback-rdj',
        },
    });

    assert.equal(draft.id, 'draft-1');
    assert.equal(draft.title, '');
    assert.equal(draft.assigneeUserId, undefined);
    assert.equal(draft.assigneeName, undefined);
    assert.equal(draft.assigneeUserKey, undefined);
});

test('creates an agent-prompted task draft for the current user', () => {
    const draft = createInlineTaskDraft({
        draftId: 'draft-agent',
        prefillPreferredAssignee: true,
        preferredAssignee: {
            assigneeUserId: 'u1',
            assigneeName: 'LocalDev',
            assigneeUserKey: 'local-dev',
        },
    });

    assert.deepEqual(draft, {
        id: 'draft-agent',
        title: '',
        assigneeUserId: 'u1',
        assigneeName: 'LocalDev',
        assigneeUserKey: 'local-dev',
    });
});

test('finds the requirement node by exact node code', () => {
    const node = findRequirementNodeByCode(
        [
            { id: 'node-v1', nodeCode: 'V1' },
            { id: 'node-p3', nodeCode: 'P3' },
        ],
        'P3',
    );

    assert.deepEqual(node, { id: 'node-p3', nodeCode: 'P3' });
});

test('prompts task creation only when the current user has no task', () => {
    assert.equal(
        shouldPromptCurrentUserTaskCreation({
            enabled: true,
            currentUserId: 'u1',
            items: [{ assigneeUserId: 'u2' }],
        }),
        true,
    );
    assert.equal(
        shouldPromptCurrentUserTaskCreation({
            enabled: true,
            currentUserId: 'u1',
            items: [{ assigneeUserId: 'u1' }, { assigneeUserId: 'u2' }],
        }),
        false,
    );
});

test('builds a create payload from the three inline task fields', () => {
    const result = buildInlineTaskCreatePayload({
        reqId: 'req-1',
        nodeId: 'node-1',
        draft: {
            id: 'draft-1',
            title: '补充冒烟测试',
            assigneeUserId: 'u1',
            assigneeName: 'Black',
            plannedStartAt: '2026-06-22',
            plannedEndAt: '2026-06-23',
            estimateDays: '1.5',
        } as any,
    });

    assert.equal(result.ok, true);
    if (!result.ok) return;
    assert.deepEqual(result.payload, {
        requirement_id: 'req-1',
        requirement_node_id: 'node-1',
        work_item_type: 'requirement',
        title: '补充冒烟测试',
        assignee_user_id: 'u1',
        planned_start_at: '2026-06-22T00:00:00+08:00',
        planned_end_at: '2026-06-23T23:59:59+08:00',
            estimate_days: 2,
    });
});

test('builds a work item schedule patch payload from selected dates', () => {
    assert.deepEqual(
        buildWorkItemSchedulePatchPayload({
            plannedStartAt: '2026-06-22',
            plannedEndAt: '2026-06-23',
        }),
        {
            planned_start_at: '2026-06-22T00:00:00+08:00',
            planned_end_at: '2026-06-23T23:59:59+08:00',
            estimate_days: 2,
        },
    );
    assert.deepEqual(
        buildWorkItemSchedulePatchPayload({
            plannedStartAt: null,
            plannedEndAt: null,
            estimateDays: 2,
        }),
        {
            planned_start_at: null,
            planned_end_at: null,
            estimate_days: null,
        },
    );
});

test('requires both schedule dates before saving a work item schedule', () => {
    assert.deepEqual(
        buildWorkItemSchedulePatchPayload({
            plannedStartAt: '2026-06-22',
            plannedEndAt: null,
        }),
        { ok: false, message: '请选择完整排期' },
    );
});

test('builds a work item title patch payload', () => {
    assert.deepEqual(
        buildWorkItemTitlePatchPayload({ title: '  新任务名称  ' }),
        { title: '新任务名称' },
    );
    assert.deepEqual(
        buildWorkItemTitlePatchPayload({ title: '   ' }),
        { ok: false, message: '请输入任务名称' },
    );
});

test('builds a work item assignee patch payload', () => {
    assert.deepEqual(
        buildWorkItemAssigneePatchPayload({ assigneeUserId: '  user-1  ' }),
        { assignee_user_id: 'user-1' },
    );
    assert.deepEqual(
        buildWorkItemAssigneePatchPayload({ assigneeUserId: '' }),
        { ok: false, message: '请选择负责人' },
    );
});

test('resolves selected requirement node id without falling back to card id', () => {
    assert.equal(
        resolveSelectedRequirementNodeId({
            id: 'P1',
            cardId: 'P1',
            nodeCode: 'P1',
            nodeId: 'node-1',
        }),
        'node-1',
    );
    assert.equal(resolveSelectedRequirementNodeId({ id: 'P1', cardId: 'P1', nodeCode: 'P1' }), '');
});

test('resolves inline task node id from selected card detail when the flow card only has card id', () => {
    assert.equal(
        resolveInlineTaskNodeId({
            currentItemNodeId: '',
            selectedNodeId: '',
            selectedCardDetailNodeId: 'node-detail-1',
        }),
        'node-detail-1',
    );
    assert.equal(
        resolveInlineTaskNodeId({
            currentItemNodeId: 'node-item-1',
            selectedNodeId: 'node-selected-1',
            selectedCardDetailNodeId: 'node-detail-1',
        }),
        'node-item-1',
    );
});

test('requires title and assignee before saving an inline task draft', () => {
    assert.deepEqual(
        buildInlineTaskCreatePayload({
            reqId: 'req-1',
            nodeId: 'node-1',
            draft: {
                id: 'draft-1',
                title: '   ',
                assigneeUserId: 'u1',
                assigneeName: 'Black',
            },
        }),
        { ok: false, message: '请输入任务名称' },
    );

    assert.deepEqual(
        buildInlineTaskCreatePayload({
            reqId: 'req-1',
            nodeId: 'node-1',
            draft: {
                id: 'draft-1',
                title: '补充冒烟测试',
                assigneeUserId: '',
                assigneeName: '',
            },
        }),
        { ok: false, message: '请选择负责人' },
    );
});

test('inline task draft keeps the assignee avatar for restore', () => {
    const draft = createInlineTaskDraft({
        draftId: 'draft-1',
        prefillPreferredAssignee: true,
        preferredAssignee: {
            assigneeUserId: 'u-1',
            assigneeName: '张三',
            assigneeUserKey: 'zhangsan',
            assigneeAvatarUrl: 'a.png',
        },
    });
    assert.equal(draft.assigneeAvatarUrl, 'a.png');
    assert.equal(toInlineTaskDraftSnapshot(draft).assigneeAvatarUrl, 'a.png');
    assert.equal(
        fromInlineTaskDraftSnapshot(toInlineTaskDraftSnapshot(draft), 'draft-2').assigneeAvatarUrl,
        'a.png',
    );
});

test('work item 排期默认计算人天且保留已有估分', () => {
    for (const estimateDays of [null, undefined, 0, 0.5]) {
        const patch = buildWorkItemSchedulePatchPayload({ plannedStartAt: '2026-09-20', plannedEndAt: '2026-09-20', estimateDays });
        assert.deepEqual(patch, { planned_start_at: '2026-09-20T00:00:00+08:00', planned_end_at: '2026-09-20T23:59:59+08:00', ...(estimateDays == null ? { estimate_days: 1 } : {}) });
    }
});


test('release draft uses its selected date for both dates, including restored drafts with an old start', () => {
    for (const plannedStartAt of [undefined, '2026-09-23']) {
        const draft = { id: 'draft-release', title: '发布', assigneeUserId: 'user', releaseTag: 'SERVER' as const, plannedStartAt, plannedEndAt: '2026-10-13' };
        const restored = fromInlineTaskDraftSnapshot(toInlineTaskDraftSnapshot(draft), 'restored');
        const result = buildInlineTaskCreatePayload({ reqId: 'req', nodeId: 'release', draft: restored, interactionType: 'release' });
        assert.equal(result.ok, true);
        if (!result.ok) continue;
        assert.equal(result.payload.release_tag, 'SERVER');
        assert.equal(result.payload.planned_start_at, '2026-10-13T00:00:00+08:00');
        assert.equal(result.payload.planned_end_at, '2026-10-13T23:59:59+08:00');
        assert.equal(result.payload.estimate_days, undefined);
    }
});

test('cleared release draft does not submit an old start date', () => {
    const result = buildInlineTaskCreatePayload({
        reqId: 'req', nodeId: 'release', interactionType: 'release',
        draft: { id: 'draft-release', title: '发布', assigneeUserId: 'user', plannedStartAt: '2026-09-23', plannedEndAt: null },
    });
    assert.equal(result.ok, true);
    if (!result.ok) return;
    assert.equal(result.payload.planned_start_at, undefined);
    assert.equal(result.payload.planned_end_at, undefined);
});

test('saved Shanghai day boundaries keep calendar dates and integer estimates on resubmission', () => {
    assert.deepEqual(buildWorkItemSchedulePatchPayload({
        plannedStartAt: '2026-10-12T16:00:00Z', plannedEndAt: '2026-10-13T15:59:59Z',
    }), {
        planned_start_at: '2026-10-13T00:00:00+08:00', planned_end_at: '2026-10-13T23:59:59+08:00', estimate_days: 1,
    });
    assert.deepEqual(buildWorkItemSchedulePatchPayload({
        plannedStartAt: '2026-10-12T16:00:00Z', plannedEndAt: '2026-10-15T15:59:59Z',
    }), {
        planned_start_at: '2026-10-13T00:00:00+08:00', planned_end_at: '2026-10-15T23:59:59+08:00', estimate_days: 3,
    });
});

test('schedule display preserves Shanghai calendar dates for ISO, seconds and milliseconds', () => {
    for (const iso of ['2026-10-12T16:00:00Z', '2026-10-13T15:59:59Z', '2026-10-13T00:00:00+08:00', '2026-10-13T23:59:59+08:00']) {
        const milliseconds = Date.parse(iso);
        for (const value of [iso, milliseconds, milliseconds / 1000, String(milliseconds / 1000)]) {
            assert.equal(parseWorkItemScheduleDate(value)?.format('YYYY-MM-DD'), '2026-10-13');
        }
    }
    for (const value of [undefined, null, '', 'invalid']) assert.equal(parseWorkItemScheduleDate(value), null);
    assert.equal(serializeWorkItemScheduleDate(' 2026-10-13 ', 'start'), '2026-10-13T00:00:00+08:00');
    assert.equal(serializeWorkItemScheduleDate(' 2026-10-13 ', 'end'), '2026-10-13T23:59:59+08:00');
});
