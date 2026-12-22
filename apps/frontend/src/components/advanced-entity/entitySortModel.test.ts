import assert from 'node:assert/strict';
import test from 'node:test';
import type { EntityFieldDef, EntitySortRule } from './advancedEntityTypes.js';
import {
    addEntitySortRule,
    getEntitySortFieldOptions,
    moveEntitySortRule,
    removeEntitySortRule,
    updateEntitySortRule,
} from './entitySortModel.js';

const fields: EntityFieldDef[] = [
    { key: 'title', label: '标题', type: 'text', operators: ['contains'], sortable: true },
    { key: 'status', label: '状态', type: 'enum', operators: ['eq'] },
    { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'], sortable: true },
    { key: 'updated_at', label: '更新时间', type: 'date', operators: ['gte'], sortable: true },
];

test('adds the first unused sortable field', () => {
    const rules: EntitySortRule[] = [{ field: 'title', order: 'desc' }];
    assert.deepEqual(addEntitySortRule(rules, fields), [
        ...rules,
        { field: 'priority', order: 'asc' },
    ]);
});

test('updates, removes and reorders rules without mutating the source', () => {
    const rules: EntitySortRule[] = [
        { field: 'title', order: 'asc' },
        { field: 'priority', order: 'desc' },
        { field: 'updated_at', order: 'asc' },
    ];
    assert.deepEqual(updateEntitySortRule(rules, 1, { order: 'asc' })[1], {
        field: 'priority',
        order: 'asc',
    });
    assert.deepEqual(removeEntitySortRule(rules, 1).map((rule) => rule.field), ['title', 'updated_at']);
    assert.deepEqual(moveEntitySortRule(rules, 2, 0).map((rule) => rule.field), [
        'updated_at',
        'title',
        'priority',
    ]);
    assert.deepEqual(rules.map((rule) => rule.field), ['title', 'priority', 'updated_at']);
});

test('only offers sortable fields not used by another level', () => {
    const rules: EntitySortRule[] = [
        { field: 'title', order: 'asc' },
        { field: 'priority', order: 'desc' },
    ];
    assert.deepEqual(getEntitySortFieldOptions(fields, rules, 1), [
        { value: 'priority', label: '优先级' },
        { value: 'updated_at', label: '更新时间' },
    ]);
});
