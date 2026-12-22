import test from 'node:test';
import assert from 'node:assert/strict';
import { independentBoardCards, independentScheduleRows } from './taskProjections';
import { createTaskFake } from './taskManagementFake';
import { newTaskDraft } from './taskManagementModel';
const context = { spaceId: 's', userId: 'me', userName: '我' };
test('工作台只收当前经办人，日历保留未排期、不伪造需求', async () => {
    const fake = createTaskFake();
    const a = await fake.create(context, { ...newTaskDraft(context), title: 'A', businessLineId: 'demo-business' });
    const b = await fake.create(context, { ...newTaskDraft(context), title: 'B', businessLineId: 'demo-business', assigneeId: 'other', startDate: '2026-09-01', endDate: '2026-09-20', estimate: 2.5 });
    assert.equal(independentBoardCards([a, b], context, []).length, 1);
    assert.equal(independentBoardCards([a], context, [])[0].source, 'independent');
    const rows = independentScheduleRows([a, b], { start: '2026-09-10', end: '2026-09-15', userIds: [], keyword: '', includeCompleted: false });
    assert.equal(rows.length, 2);
    assert.equal(rows[0].scheduled, false);
    assert.equal(rows[1].start, '2026-09-10');
    assert.equal(rows[1].end, '2026-09-15');
    assert.equal('requirementId' in rows[1], false);
    assert.equal(independentScheduleRows([a, b], { start: '2026-09-10', end: '2026-09-15', userIds: ['other'], keyword: 'B', includeCompleted: false }).length, 1);
    const canceled = await fake.update(context, a.id, a.version, { ...a, status: 'canceled' });
    assert.equal(independentBoardCards([canceled], context, []).length, 0);
    assert.equal(independentScheduleRows([canceled], { start: '2026-09-10', end: '2026-09-15', userIds: [], keyword: '', includeCompleted: true }).length, 0);
});
test('人员组没有授权成员时不放宽成全部人员', async () => {
    const fake = createTaskFake();
    const task = await fake.create(context, { ...newTaskDraft(context), title: 'A', businessLineId: 'demo-business' });
    assert.equal(independentScheduleRows([task], { start: '2026-09-01', end: '2026-09-30', userIds: [], restrictUsers: true, keyword: '', includeCompleted: false }).length, 0);
});
