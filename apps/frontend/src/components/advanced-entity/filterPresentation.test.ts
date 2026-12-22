import assert from 'node:assert/strict';
import test from 'node:test';
import { describeFilter } from './filterPresentation';
import type { EntityFieldDef, FilterGroup } from './advancedEntityTypes';
const fields: EntityFieldDef[] = [
    { key: 'status', label: '状态', type: 'enum', operators: ['eq'], options: [{ value: 'design', label: '设计中' }] },
    { key: 'user', label: '创建人', type: 'user', operators: ['in'] },
];
test('preserves nested AND/OR semantics and resolves saved labels', () => {
    const group: FilterGroup = { type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'status', op: 'eq', value: 'design' },
        { type: 'group', logic: 'or', children: [
            { type: 'condition', field: 'user', op: 'in', value: ['u1', 'u2'], dicts: { u1: '甲', u2: '乙' } },
            { type: 'condition', field: 'user', op: 'empty' },
        ] },
    ] };
    assert.equal(describeFilter(group, fields), '（状态等于：设计中 且 （创建人属于：甲、乙 或 创建人为空））');
});
test('retains unknown conditions, zero and range values rather than hiding them', () => {
    assert.equal(describeFilter({ type: 'condition', field: 'unknown', op: 'eq', value: 0 }, fields), 'unknown等于：0');
    assert.equal(describeFilter({ type: 'condition', field: '日期', op: 'between', value: ['2026-10-01','2026-10-28'] }, fields), '日期介于：2026-10-01 至 2026-10-28');
    assert.equal(describeFilter({ type: 'group', logic: 'or', children: [] }, fields), '');
});
