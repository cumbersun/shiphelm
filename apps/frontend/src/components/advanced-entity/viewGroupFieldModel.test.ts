/** @file viewGroupFieldModel.test.ts @module query-views @description 字段分类与作用域文案。 @owner hankin */
import assert from 'node:assert/strict';
import test from 'node:test';
import { getViewGroupFieldLabel, getViewGroupScope } from './viewGroupFieldModel';
test('groups by source or linked entity and retains field identity', () => {
    assert.equal(getViewGroupScope('priority', '需求'), '需求');
    assert.equal(getViewGroupScope('view_task__status', '需求'), '任务');
    assert.equal(getViewGroupScope('view_bug__status', '需求'), 'BUG');
    assert.equal(getViewGroupFieldLabel('view_project__status', '项目状态', '需求'), '项目状态/项目');
    assert.equal(getViewGroupFieldLabel('priority', '优先级', '需求'), '优先级');
});
