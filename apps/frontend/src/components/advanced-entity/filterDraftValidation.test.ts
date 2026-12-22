import assert from 'node:assert/strict';
import test from 'node:test';
import { getFilterDraftError, hasNestedFilterGroup } from './filterDraftValidation';
import type { EntityFieldDef, FilterGroup } from './advancedEntityTypes';
const fields: EntityFieldDef[] = [
    { key: 'name', label: '名称', type: 'text', operators: ['contains', 'empty'] },
    { key: 'amount', label: '数量', type: 'number', operators: ['eq', 'between'] },
    { key: 'mine', label: '我的', type: 'mine', operators: ['eq'] },
];
const valid = { type: 'condition' as const, field: 'name', op: 'contains' as const, value: 'A' };
test('only an explicit empty root is a valid clear; empty or incomplete subgroups are blocked', () => {
    assert.equal(getFilterDraftError(undefined, fields), undefined);
    assert.equal(getFilterDraftError({ type: 'group', logic: 'and', children: [] }, fields), undefined);
    for (const value of [undefined, null, '', ' ']) {
        const filter: FilterGroup = { type: 'group', logic: 'or', children: [valid, { type: 'group', logic: 'and', children: [{ ...valid, value }] }] };
        assert.match(getFilterDraftError(filter, fields)!, /2.1/);
        assert.equal(hasNestedFilterGroup(filter), true);
    }
    assert.match(getFilterDraftError({ type: 'group', logic: 'and', children: [valid, { type: 'group', logic: 'or', children: [] }] }, fields)!, /条件组 2 为空/);
});
test('zero, empty checks and mine are complete; malformed and unsupported leaves cannot be applied', () => {
    const check = (child: FilterGroup['children'][number]) => getFilterDraftError({ type: 'group', logic: 'and', children: [child] }, fields);
    assert.equal(check({ ...valid, field: 'amount', op: 'eq', value: 0 }), undefined);
    assert.equal(check({ ...valid, op: 'empty', value: undefined }), undefined);
    assert.equal(check({ ...valid, field: 'mine', op: 'eq', value: undefined }), undefined);
    assert.ok(check({ ...valid, field: 'amount', op: 'between', value: [3, 1] }));
    assert.ok(check({ ...valid, field: 'amount', op: 'between', value: [1, undefined] }));
    assert.ok(check({ ...valid, field: '' }));
    assert.ok(check({ ...valid, op: 'eq' }));
    assert.ok(check({ ...valid, renderError: '原始条件不可编辑', backendOperator: 'future_operator' }));
});

test('blank field drafts cannot be applied until a field is selected', () => {
    assert.match(getFilterDraftError({ type: 'group', logic: 'and', children: [{ type: 'condition', field: '', op: 'eq' }] }, fields)!, /请选择筛选项/);
});
