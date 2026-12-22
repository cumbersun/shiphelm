import assert from 'node:assert/strict';
import test from 'node:test';
import type { QueryViewQuickFilterDto } from '@/api/queryPlatformApi.js';
import type {
    EntityFieldDef,
    EntityViewConfig,
    FilterGroup,
} from '@/components/advanced-entity/advancedEntityTypes.js';
import {
    buildQueryViewQuickFilterPayload,
    composeQueryViewQuickFilterConfig,
    normalizeQueryViewQuickFilterCombineLogic,
    parseQueryViewQuickFilter,
} from './queryViewQuickFilterModel.js';

const fields: EntityFieldDef[] = [{
    key: 'status',
    label: '状态',
    type: 'enum',
    operators: ['eq', 'in'],
}];

const parentFilter: FilterGroup = {
    type: 'group',
    logic: 'and',
    children: [{ type: 'condition', field: 'status', op: 'in', value: ['pending', 'in_progress'] }],
};

function createQuickFilter(
    combineLogic: string,
    filter: QueryViewQuickFilterDto['filter'],
): QueryViewQuickFilterDto {
    return {
        id: 'quick-1',
        viewId: 'view-1',
        name: '进行中',
        combineLogic,
        filter,
        createdBy: 'user-1',
        createdAt: 1,
        updatedAt: 1,
    };
}

test('combines parent and quick filters at runtime without mutating the view config', () => {
    const config: EntityViewConfig = { filter: parentFilter, pageSize: 20 };
    const snapshot = structuredClone(config);
    const result = composeQueryViewQuickFilterConfig(config, createQuickFilter('AND', {
        field: 'status',
        operator: 'equals',
        value: 'in_progress',
    }));

    assert.deepEqual(config, snapshot);
    assert.notEqual(result, config);
    assert.equal(result.filter?.logic, 'and');
    assert.equal(result.filter?.children.length, 2);
    assert.equal(result.pageSize, 20);
});

test('supports OR and defaults malformed combine logic to AND', () => {
    const config: EntityViewConfig = { filter: parentFilter };
    const child = { field: 'status', operator: 'equals', value: 'completed' };

    assert.equal(
        composeQueryViewQuickFilterConfig(config, createQuickFilter('or', child)).filter?.logic,
        'or',
    );
    assert.equal(
        composeQueryViewQuickFilterConfig(config, createQuickFilter('unexpected', child)).filter?.logic,
        'and',
    );
    assert.equal(normalizeQueryViewQuickFilterCombineLogic(undefined), 'AND');
});

test('ignores empty quick filters and uses a non-empty quick filter when the parent is empty', () => {
    const config: EntityViewConfig = { filter: parentFilter };
    assert.equal(composeQueryViewQuickFilterConfig(config, undefined), config);
    assert.equal(
        composeQueryViewQuickFilterConfig(config, createQuickFilter('AND', { logic: 'AND', children: [] })),
        config,
    );

    const result = composeQueryViewQuickFilterConfig({}, createQuickFilter('AND', {
        field: 'status',
        operator: 'equals',
        value: 'completed',
    }));
    assert.equal(result.filter?.children.length, 1);
});

test('serializes editable filters without persisting display dictionaries', () => {
    const built = buildQueryViewQuickFilterPayload('  已完成  ', {
        type: 'group',
        logic: 'and',
        children: [{
            type: 'condition',
            field: 'status',
            op: 'eq',
            value: 'completed',
            dicts: { completed: '已完成' },
        }],
    }, fields);

    assert.equal(built.payload.name, '已完成');
    assert.equal(built.payload.combineLogic, 'AND');
    assert.equal(built.isValid, true);
    assert.deepEqual(built.payload.filter, {
        field: 'status',
        operator: 'equals',
        value: 'completed',
    });
});

test('round-trips nested AND/OR groups and marks an empty filter invalid', () => {
    const nested: FilterGroup = {
        type: 'group',
        logic: 'and',
        children: [{
            type: 'group',
            logic: 'or',
            children: [
                { type: 'condition', field: 'status', op: 'eq', value: 'completed' },
                { type: 'condition', field: 'status', op: 'eq', value: 'terminated' },
            ],
        }],
    };
    const nestedBuilt = buildQueryViewQuickFilterPayload('嵌套条件', nested, fields);
    assert.deepEqual(nestedBuilt.payload.filter, {
        logic: 'or',
        children: [
            { field: 'status', operator: 'equals', value: 'completed' },
            { field: 'status', operator: 'equals', value: 'terminated' },
        ],
    });
    assert.equal(
        parseQueryViewQuickFilter(createQuickFilter('AND', nestedBuilt.payload.filter))?.logic,
        'or',
    );

    const emptyBuilt = buildQueryViewQuickFilterPayload('空条件', undefined, fields);
    assert.deepEqual(emptyBuilt.payload.filter, {
        logic: 'AND',
        children: [],
    });
    assert.equal(emptyBuilt.isValid, false);
});

test('rejects empty and incomplete filter conditions before submit', () => {
    const emptyValueBuilt = buildQueryViewQuickFilterPayload('空值条件', {
        type: 'group',
        logic: 'and',
        children: [{ type: 'condition', field: 'status', op: 'eq', value: '' }],
    }, fields);
    assert.equal(emptyValueBuilt.isValid, false);

    const validBuilt = buildQueryViewQuickFilterPayload('有效条件', {
        type: 'group',
        logic: 'and',
        children: [{ type: 'condition', field: 'status', op: 'eq', value: 'completed' }],
    }, fields);
    assert.equal(validBuilt.isValid, true);
});

test('preserves unsupported backend conditions for compatibility', () => {
    const built = buildQueryViewQuickFilterPayload('旧条件', {
        type: 'group',
        logic: 'and',
        children: [{
            type: 'condition',
            field: 'legacy_status',
            op: 'eq',
            value: 'legacy',
            backendOperator: 'legacy_equals',
            renderError: '当前 Schema 不支持',
        }],
    }, fields, 'OR');

    assert.equal(built.payload.combineLogic, 'OR');
    assert.deepEqual(built.payload.filter, {
        field: 'legacy_status',
        operator: 'legacy_equals',
        value: 'legacy',
    });
    assert.equal(built.warnings.length, 1);
});
