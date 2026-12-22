import assert from 'node:assert/strict';
import test from 'node:test';
import {
    REQUIREMENT_CREATE_SEEDED_FIELDS,
    resolveRequirementCreateInitialValues,
} from './requirementCreateInitialValues.js';

const defaults = {
    title: '',
    priority: 'P2',
    project: 'default-project',
    templateId: 'default-template',
    leadBusinessId: 'recent-business',
    participants: { PD: ['me'] },
};

test('copy wins over draft and defaults', () => {
    const { values, sourceByField } = resolveRequirementCreateInitialValues({
        copy: { leadBusinessId: 'copied-business', project: 'copied-project' },
        draft: { leadBusinessId: 'draft-business', title: '草稿标题' },
        defaults,
    });
    assert.equal(values.leadBusinessId, 'copied-business');
    assert.equal(values.project, 'copied-project');
    assert.equal(sourceByField.leadBusinessId, 'copy');
    // 复制没提供的字段继续往下找，标题落到草稿
    assert.equal(values.title, '草稿标题');
    assert.equal(sourceByField.title, 'draft');
    // 两者都没提供的落默认
    assert.equal(values.templateId, 'default-template');
    assert.equal(sourceByField.templateId, 'defaults');
});

test('draft wins over defaults', () => {
    const { values, sourceByField } = resolveRequirementCreateInitialValues({
        draft: { leadBusinessId: 'draft-business' },
        defaults,
    });
    assert.equal(values.leadBusinessId, 'draft-business');
    assert.equal(sourceByField.leadBusinessId, 'draft');
    assert.equal(values.project, 'default-project');
});

test('an empty value from a source is still that source decision', () => {
    // 用户把 PD 里的自己删掉了，草稿存下空数组 —— 不能因为它「空」就用默认值补回来
    const { values, sourceByField } = resolveRequirementCreateInitialValues({
        draft: { participants: { PD: [] }, leadBusinessId: undefined, title: '' },
        defaults,
    });
    assert.deepEqual(values.participants, { PD: [] });
    assert.equal(sourceByField.participants, 'draft');
    assert.equal(values.leadBusinessId, undefined);
    assert.equal(sourceByField.leadBusinessId, 'draft', 'undefined 也是草稿的决定，不该落回最近使用');
    assert.equal(values.title, '');
});

test('only defaults are applied when there is neither copy nor draft', () => {
    const { sourceByField } = resolveRequirementCreateInitialValues({ defaults });
    for (const field of Object.keys(sourceByField)) {
        assert.equal(sourceByField[field], 'defaults');
    }
});

test('fields missing from every source are left out entirely', () => {
    const { values } = resolveRequirementCreateInitialValues({ defaults: { title: 'x' } });
    assert.deepEqual(Object.keys(values), ['title']);
    assert.ok(REQUIREMENT_CREATE_SEEDED_FIELDS.includes('participants'));
});
