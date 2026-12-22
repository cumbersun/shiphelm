import assert from 'node:assert/strict';
import test from 'node:test';
import type { EntityFieldDef } from './advancedEntityTypes.ts';
import {
    createEntityGroupPathId,
    ENTITY_GROUP_LEAF_PAGE_SIZE,
    getDefaultExpandedEntityGroupIds,
    getEntityGroupFieldsByCategory,
    getVisibleExpandedEntityLeafGroups,
    moveEntityGroupField,
    normalizeGroupFields,
    removeEntityGroupField,
    resolveEntityGroupTree,
    updateEntityGroupField,
} from './entityGroupModel.ts';

const fields: EntityFieldDef[] = [
    { key: 'title', label: '标题', type: 'text', operators: ['contains'] },
    { key: 'status', label: '状态', type: 'enum', operators: ['eq'], groupable: true, options: [{ value: 'todo', label: '未开始' }] },
    { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'], groupable: true },
    { key: 'owner', label: '负责人', type: 'user', operators: ['eq'], groupable: true },
];

test('defaults grouped leaf pagination to fifty rows per request', () => {
    assert.equal(ENTITY_GROUP_LEAF_PAGE_SIZE, 50);
});

test('resolves identity dictionaries through translated field options', () => {
    const tree = resolveEntityGroupTree([{ key: 'status', value: ['todo'], count: 1 }], { status: { todo: 'todo' } }, fields);
    assert.equal(tree[0]?.label, '未开始');
    assert.deepEqual(tree[0]?.valueLabels, ['未开始']);
});

test('normalizes legacy and composite group fields against Schema', () => {
    assert.deepEqual(normalizeGroupFields('status', fields), ['status']);
    assert.deepEqual(normalizeGroupFields(['status', 'priority', 'owner', 'status'], fields), ['status', 'priority', 'owner']);
    assert.deepEqual(normalizeGroupFields(['title'], fields), []);
});

test('updates, removes and reorders at most three unique grouping levels', () => {
    assert.deepEqual(updateEntityGroupField(['status'], 1, 'priority'), ['status', 'priority']);
    assert.deepEqual(updateEntityGroupField(['status', 'priority'], 1, 'status'), ['status']);
    assert.deepEqual(removeEntityGroupField(['status', 'priority'], 0), ['priority']);
    assert.deepEqual(moveEntityGroupField(['status', 'priority'], 0, 1), ['priority', 'status']);
});

test('filters groupable fields by category and excludes another selected row', () => {
    assert.deepEqual(
        getEntityGroupFieldsByCategory(fields, 'select', ['status', 'priority'], 0).map((field) => field.key),
        ['status'],
    );
    assert.deepEqual(
        getEntityGroupFieldsByCategory(fields, 'people', ['status'], 1).map((field) => field.key),
        ['owner'],
    );
});

test('resolves tree labels with dicts then options and keeps null explicit', () => {
    const tree = resolveEntityGroupTree([{
        key: 'status',
        value: 'todo',
        count: 3,
        children: [{ key: 'priority', value: null, count: 3 }],
    }], { status: { todo: '待处理' } }, fields);
    assert.equal(tree[0]?.label, '待处理');
    assert.equal(tree[0]?.children?.[0]?.label, '未分组');
    assert.deepEqual(tree[0]?.children?.[0]?.path, [
        { key: 'status', value: 'todo' },
        { key: 'priority', value: null },
    ]);
    assert.equal(tree[0]?.id, createEntityGroupPathId([{ key: 'status', value: 'todo' }]));
});

test('limits default expansion to five leaf groups across the entire tree', () => {
    const groups = Array.from({ length: 7 }, (_rootValue, rootIndex) => ({
        key: 'status',
        value: `status-${rootIndex + 1}`,
        count: 7,
        children: Array.from({ length: 7 }, (_childValue, childIndex) => ({
            key: 'priority',
            value: `priority-${childIndex + 1}`,
            count: 1,
        })),
    }));
    const tree = resolveEntityGroupTree(groups, undefined, fields);
    const expandedIds = getDefaultExpandedEntityGroupIds(tree);

    assert.deepEqual(tree.map((node) => expandedIds.has(node.id)), [true, false, false, false, false, false, false]);
    assert.deepEqual(
        tree[5]?.children?.map((node) => expandedIds.has(node.id)),
        [false, false, false, false, false, false, false],
    );
    assert.equal(getVisibleExpandedEntityLeafGroups(tree, expandedIds).length, 5);

    expandedIds.add(tree[5]!.id);
    assert.equal(getVisibleExpandedEntityLeafGroups(tree, expandedIds).length, 5);
});

test('keeps the same five-leaf budget with three grouping levels', () => {
    const groups = Array.from({ length: 6 }, (_, root) => ({
        key: 'status', value: String(root), count: 36,
        children: Array.from({ length: 6 }, (_, child) => ({
            key: 'priority', value: String(child), count: 6,
            children: Array.from({ length: 6 }, (_, leaf) => ({ key: 'owner', value: String(leaf), count: 1 })),
        })),
    }));
    const tree = resolveEntityGroupTree(groups, undefined, fields);
    const expanded = getDefaultExpandedEntityGroupIds(tree);
    assert.equal(getVisibleExpandedEntityLeafGroups(tree, expanded).length, 5);
    assert.equal(expanded.size, 7);
    assert.equal(getDefaultExpandedEntityGroupIds(tree, 0).size, 0);
});

test('combination groups keep every value label and an exact third-level path', () => {
    const tree = resolveEntityGroupTree([{ key: 'status', value: ['todo', 'done'], count: 1, children: [{ key: 'priority', value: ['P1'], count: 1, children: [{ key: 'owner', value: [], count: 1 }] }] }], { status: { todo: '待处理', done: '已完成' } }, fields);
    assert.equal(tree[0].label, '待处理、已完成');
    assert.deepEqual(tree[0].valueLabels, ['待处理', '已完成']);
    assert.equal(tree[0].children?.[0].children?.[0].label, '未设置');
    assert.equal(tree[0].children?.[0].children?.[0].path.length, 3);
    assert.deepEqual(tree[0].path[0].value, ['todo', 'done']);
});


test('boolean grouping displays yes/no and preserves empty groups', () => {
    const fields: EntityFieldDef[] = [{ key: 'requires_translation', label: '需要翻译', type: 'boolean', operators: [], groupable: true }];
    const groups = resolveEntityGroupTree([
        { key: 'requires_translation', value: ['true'], count: 1 },
        { key: 'requires_translation', value: ['false'], count: 2 },
        { key: 'requires_translation', value: [], count: 3 },
    ], undefined, fields);
    assert.deepEqual(groups.map((group) => group.label), ['是', '否', '未设置']);
    assert.deepEqual(groups[0].path, [{ key: 'requires_translation', value: ['true'] }]);
});
