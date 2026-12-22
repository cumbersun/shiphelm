import assert from 'node:assert/strict';
import test from 'node:test';
import { buildRequirementCopyInitialValues } from './requirementCopyModel.js';

const baseRequirement: Record<string, unknown> = {
    id: 'req-1',
    title: '导出结果支持一键分享链接',
    description: '<p>用户希望把导出结果直接分享出去</p>',
    spaceId: 'space-1',
    projectId: 'project-1',
    templateId: 'template-1',
    priority: 'P1',
    businessId: 'biz-init',
    leadBusinessId: 'biz-lead',
    businessIds: ['biz-a', 'biz-b'],
    iterationId: 'iteration-1',
    members: [
        { roleKey: 'PD', users: [{ userId: 'u-1', username: '张三' }] },
        { memberType: 'WATCHER', users: [{ userId: 'u-2', username: '李四' }] },
    ],
};

test('copies the title and description along with the rest', () => {
    const values = buildRequirementCopyInitialValues(baseRequirement as never);
    assert.equal(values.title, '导出结果支持一键分享链接');
    assert.equal(values.description, '<p>用户希望把导出结果直接分享出去</p>');
});

test('missing title or description become empty strings, not undefined', () => {
    // undefined 会让初值仲裁把这个字段让给默认值，空串才表示「复制过来就是空的」
    const values = buildRequirementCopyInitialValues({ ...baseRequirement, title: undefined, description: undefined } as never);
    assert.equal(values.title, '');
    assert.equal(values.description, '');
});

test('still carries the business lines, iteration and members', () => {
    const values = buildRequirementCopyInitialValues(baseRequirement as never);
    assert.equal(values.leadBusinessId, 'biz-lead');
    assert.equal(values.initiatingBusinessId, 'biz-init');
    assert.deepEqual(values.collaborationBusinessIds, ['biz-a', 'biz-b']);
    assert.equal(values.iterationId, 'iteration-1');
    assert.deepEqual(values.participants?.PD, ['u-1']);
    assert.deepEqual(values.watcherIds, ['u-2']);
});
