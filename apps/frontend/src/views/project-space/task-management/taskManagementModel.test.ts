import assert from 'node:assert/strict';
import test from 'node:test';
import { newTaskDraft, validateTask, canTransition, taskPermissions, queryTasks } from './taskManagementModel';
import { createTaskFake } from './taskManagementFake';
const context = { spaceId: 'space', userId: 'me', userName: '我' };
test('创建默认值及空值，不制造需求关联', () => {
    const draft = newTaskDraft(context);
    assert.equal(draft.status, 'pending');
    assert.equal(draft.priority, 'P2');
    assert.equal(draft.estimate, null);
    assert.equal(draft.iterationId, null);
    assert.equal('requirementId' in draft, false);
    assert.ok(validateTask(draft).title);
    assert.ok(validateTask({ ...draft, title: ' ', businessLineId: 'b' }).title);
    assert.ok(validateTask({ ...draft, title: '任务', startDate: '2026-09-20', endDate: '2026-09-19' }).schedule);
    assert.ok(validateTask({ ...draft, title: '任务', estimate: 0.12 }).estimate);
});
test('Mission 使用后端四态枚举，完成和取消均为终态', () => {
    assert.equal(canTransition('in_progress', 'canceled'), true);
    assert.equal(canTransition('canceled', 'pending'), false);
    assert.equal(canTransition('completed', 'pending'), false);
});
test('创建、编辑保留版本校验，资源权限由后端判定', async () => {
    const gateway = createTaskFake();
    const draft = { ...newTaskDraft(context), title: '任务', businessLineId: 'demo-business' };
    const task = await gateway.create(context, draft);
    assert.equal(taskPermissions(task, { ...context, userId: 'other' }).edit, true);
    const assigned = await gateway.update(context, task.id, task.version, { ...draft, assigneeId: 'demo-colleague' });
    assert.equal(taskPermissions(assigned, { ...context, userId: 'demo-colleague' }).delete, true);
    await assert.rejects(gateway.update(context, task.id, task.version, draft), /已更新/);
    const done = await gateway.update(context, assigned.id, assigned.version, { ...assigned, status: 'completed' });
    await assert.rejects(gateway.update(context, done.id, done.version, { ...done, status: 'pending' }), /状态/);
    await assert.rejects(gateway.get({ ...context, spaceId: 'other' }, task.id), /不可见/);
});
test('列表关系筛选不把评论当参与；过滤后分页，保留空间边界', async () => {
    const gateway = createTaskFake();
    const a = await gateway.create(context, { ...newTaskDraft(context), title: 'Alpha', businessLineId: 'demo-business' });
    const b = await gateway.create(context, { ...newTaskDraft(context), title: 'Beta', businessLineId: 'demo-business', assigneeId: 'demo-colleague', participantIds: ['me'], followerIds: ['me'] });
    const rows = [a, b, { ...a, id: 'hidden', spaceId: 'other' }];
    assert.deepEqual(queryTasks(rows, context, { baseView: 'participating' }).map(x => x.id).sort(), [a.id, b.id].sort());
    assert.deepEqual(queryTasks(rows, context, { baseView: 'following' }).map(x => x.id), [b.id]);
    assert.equal(queryTasks(rows, context, { keyword: 'alp' }).length, 1);
});
test('预估工时范围按数字比较，日期范围包含结束日', async () => {
    const gateway = createTaskFake();
    const task = await gateway.create(context, { ...newTaskDraft(context), title: '预估工时', businessLineId: 'demo-business', estimate: 2 });
    const filter = { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: 'estimate', op: 'between' as const, value: [1, 10] }] };
    assert.equal(queryTasks([task], context, { filter }).length, 1);
    filter.children[0] = { type: 'condition', field: 'createdAt', op: 'between', value: [Date.parse(task.createdAt.slice(0, 10)), Date.parse(task.createdAt.slice(0, 10))] };
    assert.equal(queryTasks([task], context, { filter }).length, 1);
});
test('文档保护、评论不改变参与关系，视图按空间及用户隔离', async () => {
    const gateway = createTaskFake();
    const task = await gateway.create(context, { ...newTaskDraft(context), title: '任务', businessLineId: 'demo-business', assigneeId: 'other' });
    await gateway.comment(context, task.id, '测试 @ 人员', ['other']);
    let latest = await gateway.get(context, task.id);
    assert.equal(queryTasks([latest], context, { baseView: 'participating' }).length, 0);
    await assert.rejects(gateway.addFile(context, task.id, latest.version, { kind: 'document', name: '危险链接', url: 'javascript:alert(1)' }), /HTTP/);
    await gateway.addFile(context, task.id, latest.version, { kind: 'document', name: '文档', url: 'https://example.com/doc' });
    latest = await gateway.get(context, task.id);
    assert.equal(taskPermissions(latest, context).delete, true);
    await gateway.removeFile(context, task.id, latest.version, latest.files[0].id);
    latest = await gateway.get(context, task.id);
    assert.equal(taskPermissions(latest, context).delete, true);
    const config = { keyword: '任务', groupBy: ['status'], sort: [{ field: 'priority', order: 'asc' as const }], columns: { visible: ['title'], order: ['title'], widths: { title: 260 } } };
    await gateway.saveView(context, { id: 'v', name: '自定义', entity: 'tasks', visibility: 'private', config });
    assert.deepEqual((await gateway.views(context))[0].config, config);
    assert.equal((await gateway.views({ ...context, userId: 'other' })).length, 0);
    assert.equal((await gateway.views({ ...context, spaceId: 'other' })).length, 0);
});
test('视图修改删除不跨空间，空身份不可创建', async () => {
    const gateway = createTaskFake();
    const view = await gateway.saveView(context, { id: 'private-view', name: '私有视图', entity: 'tasks', visibility: 'private', config: {} });
    await assert.rejects(gateway.saveView({ ...context, spaceId: 'other' }, view), /无权/);
    await assert.rejects(gateway.removeView({ ...context, spaceId: 'other' }, view.id), /无权/);
    await assert.rejects(gateway.create({ ...context, userId: '' }, newTaskDraft(context)), /登录/);
});
