import assert from 'node:assert/strict';
import test from 'node:test';
import { getBusinessFilterPresentation, sortBusinessFilterIds, sortBusinessFilterOptions } from './businessFilterPresentation';
import { mergeFilterConditionOptions, updateFilterConditionValue } from './advancedEntityModel';
import { describeFilter, getFilterConditionPresentation } from './filterPresentation';
import { serializeQueryPlatformFilter } from './queryPlatformFilterModel';
import type { EntityFieldDef, FilterCondition, FilterGroup } from './advancedEntityTypes';

const missing = '580bcb7e-d178-4c9a-b533-864305e16ece';
const second = 'e99da18e-5d4d-434a-97be-7ade579dd7b4';
const field: EntityFieldDef = { key: 'lead_business', label: '主导业务线', type: 'enum', operators: ['in', 'notIn', 'eq'], options: [
    { value: 'space', label: '空间', nonSelectable: true, children: [{ value: 'live', label: '最新名称' }] },
] };
const condition: FilterCondition = { type: 'condition', field: field.key, op: 'in', value: [missing, 'live', second, 'saved'], dicts: { live: '旧名称', saved: '历史名称' } };

test('business names share live/snapshot/fallback precedence and stable display order', () => {
    const options = mergeFilterConditionOptions(field.options, condition);
    const ids = sortBusinessFilterIds(condition.value as string[], options, field);
    assert.deepEqual(ids, ['live', 'saved', missing, second]);
    const summary = getFilterConditionPresentation(condition, [field]);
    assert.deepEqual(summary.values.map(v => v.value), ids);
    assert.match(describeFilter(condition, [field]), /最新名称、历史名称、名称不可用 · 580bcb7e、名称不可用 · e99da18e/);
    assert.equal(getBusinessFilterPresentation(options.find(o => o.value === missing)!, field).tooltip,
        `暂时无法获取业务线名称，仍按原筛选条件查询。\n${missing}`);
    assert.deepEqual(condition.value, [missing, 'live', second, 'saved']);
});

test('presentation and another selection edit never persist placeholder text or change existing predicate order', () => {
    const original = structuredClone(condition);
    const group: FilterGroup = { type: 'group', logic: 'and', children: [condition] };
    const requestBefore = serializeQueryPlatformFilter(group, [field]);
    const options = sortBusinessFilterOptions(mergeFilterConditionOptions(field.options, condition), field);
    describeFilter(condition, [field]);
    sortBusinessFilterIds(condition.value as string[], options, field);
    assert.deepEqual(condition, original);
    const edited = updateFilterConditionValue(condition, condition.value, options);
    assert.equal(JSON.stringify(edited).includes('名称不可用'), false);
    assert.deepEqual(serializeQueryPlatformFilter({ ...group, children: [edited] }, [field]), requestBefore);
    const removed = updateFilterConditionValue(condition, (condition.value as string[]).filter(id => id !== missing), options);
    assert.deepEqual(removed.value, ['live', second, 'saved']);
});

test('missing options during loading, errors or remote searches never imply deletion', () => {
    for (const options of [undefined, []]) {
        const fallback = mergeFilterConditionOptions(options, condition);
        assert.equal(fallback.find(o => o.value === 'saved')?.label, '历史名称');
        assert.equal(getBusinessFilterPresentation(fallback.find(o => o.value === missing)!, field).label, '名称不可用 · 580bcb7e');
        assert.equal(describeFilter(condition, [{ ...field, options }]).includes('已删除'), false);
    }
});

test('non-business fields and non-ID labels retain their display and order', () => {
    const values = [{ value: missing, label: missing }, { value: 'x', label: '名称' }];
    assert.deepEqual(sortBusinessFilterOptions(values, { key: 'project' }), values);
    assert.equal(getBusinessFilterPresentation(values[0], { key: 'project' }).label, missing);
    assert.equal(getBusinessFilterPresentation({ value: missing, label: '历史业务线' }, field).label, '历史业务线');
    for (const key of ['primary_business', 'initiator_business', 'collaborator_business', 'business_id']) {
        assert.equal(getBusinessFilterPresentation(values[0], { key }).unavailable, true);
    }
});
