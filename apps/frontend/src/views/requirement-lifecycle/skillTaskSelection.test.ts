import assert from 'node:assert/strict';
import test from 'node:test';
import type { WorkItem } from '@/api/workbenchApi';
import {
    buildSkillTaskExecutionPath,
    buildSkillTaskQuery,
    filterSkillTaskChoices,
    findPreselectedSkill,
} from './skillTaskSelection';

function task(overrides: Partial<WorkItem> = {}): WorkItem {
    return {
        id: 'work-1',
        taskTitle: '架构约束',
        workItemType: 'requirement',
        status: 'pending',
        assignee: { id: 'user-1', name: 'Molly' },
        requirement: { id: 'req-1', title: 'REQ-3281 · 能力中心基础体验统一', priority: 'P1', spaceId: 'space-1' },
        node: { id: 'node-1', cardId: 'architecture', title: '架构约束' },
        docs: [],
        ...overrides,
    };
}

test('queries the current user personal-board tasks excluding completed work', () => {
    const query = buildSkillTaskQuery();
    assert.equal(query.conditionLogic, 'and');
    assert.equal(query.page, 1);
    assert.equal(query.pageSize, 200);
    assert.deepEqual(query.conditions, [
        { spaceId: '', workItemType: 'requirement', field: 'assignee', op: 'in', values: ['$me'] },
        { spaceId: '', workItemType: 'requirement', field: 'workbenchGroupStatus', op: 'in', values: ['pending', 'in_progress'] },
    ]);
});

test('filters task choices by id, requirement title, or task title and removes completed work', () => {
    const rows = [
        task(),
        task({ id: 'work-2', taskTitle: '竞品分析', status: 'in_progress' }),
        task({ id: 'work-3', taskTitle: '已完成任务', status: 'completed' }),
        task({ id: 'work-skipped', status: 'skipped' }),
        task({ id: 'work-terminated', status: 'terminated' }),
        task({ id: 'bug-work', workItemType: 'bug', taskTitle: '缺陷任务' }),
    ];

    assert.deepEqual(filterSkillTaskChoices(rows, '架构').map((item) => item.id), ['work-1']);
    assert.deepEqual(filterSkillTaskChoices(rows, 'work-2').map((item) => item.id), ['work-2']);
    assert.deepEqual(filterSkillTaskChoices(rows, 'REQ-3281').map((item) => item.id), ['work-1', 'work-2']);
    assert.deepEqual(filterSkillTaskChoices(rows, '').map((item) => item.id), ['work-1', 'work-2']);
});

test('builds a task detail link carrying the selected skill', () => {
    const path = buildSkillTaskExecutionPath(task(), { skillId: 'skill-1', skillKey: 'architect' });
    assert.equal(
        path,
        '/project-space/requirements/req-1/work-items/work-1?spaceId=space-1&skillId=skill-1&skillKey=architect',
    );
});

test('finds the requested skill by id and falls back to skill key', () => {
    const skills = [
        { id: 'skill-1', skillKey: 'architect', name: '架构约束' },
        { id: 'skill-2', skillKey: 'coder', name: '代码实现' },
    ];
    assert.equal(findPreselectedSkill(skills, 'skill-2', '')?.id, 'skill-2');
    assert.equal(findPreselectedSkill(skills, 'missing', 'ARCHITECT')?.id, 'skill-1');
});
