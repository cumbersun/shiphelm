/** @file queryPlatformFilterModel.test.ts @module query-views @description 文本操作符保存重开与空值参数契约。 @owner hankin */
import assert from 'node:assert/strict';
import test from 'node:test';
import type { EntityFieldDef, FilterGroup, FilterOperator } from './advancedEntityTypes';
import { parseQueryPlatformFilter, serializeQueryPlatformFilter } from './queryPlatformFilterModel';
import { getNumericFilterRangeError, hasInvalidNumericFilter } from './numericFilterRange';

const pairs: Array<[FilterOperator, string]> = [
    ['contains', 'contains'], ['notContains', 'not_contains'],
    ['eq', 'equals'], ['neq', 'not_equals'], ['empty', 'is_empty'], ['notEmpty', 'is_not_empty'],
];
const fields: EntityFieldDef[] = [{ key: 'name', label: '项目名称', type: 'text', operators: pairs.map(([key]) => key) }];

test('rich text four operators round-trip, discard stale empty-check values and preserve historical HTML equality', () => {
    const description: EntityFieldDef = { key: 'description', label: '需求描述', type: 'text', operators: ['contains', 'notContains', 'empty', 'notEmpty'] };
    for (const [op, backendOperator] of pairs.filter(([op]) => description.operators.includes(op))) {
        const draft: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'description', op, value: '理财' }] };
        const saved = serializeQueryPlatformFilter(draft, [description]);
        assert.deepEqual(saved.warnings, []);
        assert.deepEqual(saved.filter, { field: 'description', operator: backendOperator, ...(['empty', 'notEmpty'].includes(op) ? {} : { value: '理财' }) });
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), [description]), saved);
    }
    for (const operator of ['equals', 'not_equals']) {
        const legacy = { field: 'description', operator, value: '<p>原始 HTML</p>' };
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(legacy), [description]).filter, legacy);
    }
});

test('all six text operators survive save and reopen with stable backend keys', () => {
    for (const [op, backendOperator] of pairs) {
        const value: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'name', op, value: '旧目标值' }] };
        const saved = serializeQueryPlatformFilter(value, fields);
        assert.deepEqual(saved.warnings, []);
        assert.equal(saved.filter?.operator, backendOperator);
        if (op === 'empty' || op === 'notEmpty') {
            assert.equal(Object.prototype.hasOwnProperty.call(saved.filter, 'value'), false, 'empty checks must discard stale target values');
        } else {
            assert.equal(saved.filter?.value, '旧目标值');
        }
        const reopened = parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter)));
        assert.deepEqual(serializeQueryPlatformFilter(reopened, fields).filter, saved.filter);
    }
});

test('numeric ranges round-trip as two numbers and reject missing, reversed and non-finite bounds', () => {
    const fields: EntityFieldDef[] = [{ key: 'cycle', label: '项目周期', type: 'number', operators: ['between'] }];
    for (const value of [[0, 0], [-2.5, 10], [7, 14]]) {
        const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'cycle', op: 'between', value }] };
        const saved = serializeQueryPlatformFilter(filter, fields);
        assert.deepEqual(saved, { filter: { field: 'cycle', operator: 'between', value }, warnings: [] });
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), fields), saved);
    }
    const typedRange: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'cycle', op: 'between', value: ['-2.50', '0'] }] };
    assert.deepEqual(serializeQueryPlatformFilter(typedRange, fields).filter?.value, [-2.5, 0]);
    for (const value of [undefined, 7, [], [7], [7, ''], [null, 14], [14, 7], [NaN, 14], [7, Infinity], ['-', '14']]) {
        assert.ok(getNumericFilterRangeError(value));
        const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'group', logic: 'or', children: [{ type: 'condition', field: 'cycle', op: 'between', value }] }] };
        assert.equal(hasInvalidNumericFilter(filter, fields), true);
        const saved = serializeQueryPlatformFilter(filter, fields);
        assert.equal(saved.filter, undefined);
        assert.equal(saved.warnings.length, 1);
    }
});

test('all numeric comparisons retain zero and round-trip while invalid scalar values are blocked', () => {
    const ops: FilterOperator[] = ['eq', 'neq', 'gt', 'gte', 'lt', 'lte', 'between', 'empty', 'notEmpty'];
    const fields: EntityFieldDef[] = [{ key: 'estimate_days', label: '估分（人天）', type: 'number', operators: ops }];
    for (const op of ops) {
        const value = op === 'between' ? ['0', '0.5'] : '0';
        const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'estimate_days', op, value }] };
        assert.equal(hasInvalidNumericFilter(filter, fields), false);
        const saved = serializeQueryPlatformFilter(filter, fields);
        assert.deepEqual(saved.warnings, []);
        if (op === 'empty' || op === 'notEmpty') assert.equal(Object.prototype.hasOwnProperty.call(saved.filter, 'value'), false);
        else assert.deepEqual(saved.filter?.value, op === 'between' ? [0, 0.5] : 0);
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), fields), saved);
    }
    for (const value of [undefined, null, '', ' ', '-', 'abc', true, [], NaN, Infinity, '0x10']) {
        const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'estimate_days', op: 'eq', value }] };
        assert.equal(hasInvalidNumericFilter(filter, fields), true);
        assert.equal(serializeQueryPlatformFilter(filter, fields).filter, undefined);
    }
});


test('selection filters normalize IDs, round-trip all six operators and reject invalid cardinality', () => {
    for (const type of ['enum', 'user', 'relation'] as const) {
        const field: EntityFieldDef = { key: 'selection', label: '选项', type, operators: ['eq', 'neq', 'in', 'notIn', 'empty', 'notEmpty'] };
        const fields = [field];
        for (const op of field.operators) {
            const value = op === 'in' || op === 'notIn' ? [' id1 ', 'id1', 'id2'] : ' id1 ';
            const group: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: field.key, op, value, dicts: { id1: '姓名或标签' } }] };
            const saved = serializeQueryPlatformFilter(group, fields);
            assert.deepEqual(saved.warnings, []);
            if (op === 'empty' || op === 'notEmpty') assert.equal('value' in saved.filter!, false);
            else assert.deepEqual(saved.filter?.value, op === 'in' || op === 'notIn' ? ['id1', 'id2'] : 'id1');
            assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), fields), saved);
        }
        for (const op of ['eq', 'in'] as const) {
            const invalid = op === 'eq' ? [undefined, '', ' ', ['id1'], {}] : [undefined, 'id1', [], [''], ['id1', null], ...(type === 'enum' ? [] : [[true]])];
            for (const value of invalid) {
                const saved = serializeQueryPlatformFilter({ type: 'group', logic: 'and', children: [{ type: 'condition', field: field.key, op, value }] }, fields);
                assert.equal(saved.filter, undefined, `${type}/${op}/${JSON.stringify(value)}`);
                assert.equal(saved.warnings.length, 1);
            }
        }
    }
});

test('legacy tag array equality preserves its backend key and enum zero/false stay valid values', () => {
    const field: EntityFieldDef = { key: 'tags', label: '标签', type: 'enum', operators: ['eq', 'neq', 'in'] };
    const legacy = { field: 'tags', operator: 'equals', value: ['id1', 'id2'] };
    assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(legacy), [field]).filter, legacy);
    for (const value of [0, false]) {
        const saved = serializeQueryPlatformFilter({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'tags', op: 'eq', value }] }, [field]);
        assert.equal(saved.filter?.value, String(value));
    }
});


test('collection operators round-trip stable keys, dedupe IDs and reject incomplete lists', () => {
    const pairs = [['containsAll','contains_all'],['notContainsAll','not_contains_all'],['setEquals','set_equals']] as const;
    for (const type of ['enum', 'user', 'relation'] as const) {
        const field: EntityFieldDef = { key: 'collection', label: '集合', type, operators: pairs.map(([op]) => op) };
        for (const [op, operator] of pairs) {
            const make = (value: unknown): FilterGroup => ({ type: 'group', logic: 'and', children: [{ type: 'condition', field: field.key, op, value }] });
            const saved = serializeQueryPlatformFilter(make([' id1 ', 'id1', 'id2']), [field]);
            assert.deepEqual(saved, { filter: { field: 'collection', operator, value: ['id1','id2'] }, warnings: [] });
            assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), [field]), saved);
            for (const value of [undefined, [], 'id1', ['id1', '']]) {
                const invalid = serializeQueryPlatformFilter(make(value), [field]);
                assert.equal(invalid.filter, undefined);
                assert.equal(invalid.warnings.length, 1);
            }
        }
    }
});


test('nested AND/OR branches retain grouping, order and parameters after save/reopen', () => {
    const name: EntityFieldDef = { key: 'name', label: '名称', type: 'text', operators: ['eq', 'contains'] };
    const condition = (value: string) => ({ type: 'condition' as const, field: 'name', op: 'eq' as const, value });
    const filter: FilterGroup = { type: 'group', logic: 'or', children: [
        { type: 'group', logic: 'and', children: [condition('A'), condition('B')] },
        { type: 'group', logic: 'and', children: [condition('C'), condition('D')] },
    ] };
    const saved = serializeQueryPlatformFilter(filter, [name]);
    assert.deepEqual(saved, { filter: { logic: 'or', children: [
        { logic: 'and', children: [{ field: 'name', operator: 'equals', value: 'A' }, { field: 'name', operator: 'equals', value: 'B' }] },
        { logic: 'and', children: [{ field: 'name', operator: 'equals', value: 'C' }, { field: 'name', operator: 'equals', value: 'D' }] },
    ] }, warnings: [] });
    assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), [name]), saved);
    // A single-child group may be flattened, but must never alter adjacent OR logic.
    const single: FilterGroup = { type: 'group', logic: 'or', children: [filter.children[0], { type: 'group', logic: 'and', children: [condition('C')] }] };
    assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(serializeQueryPlatformFilter(single, [name]).filter), [name]).filter, serializeQueryPlatformFilter(single, [name]).filter);
});


test('related predicates preserve child scopes and stable quantifiers through save/reopen', () => {
    const childFields: EntityFieldDef[] = [{ key: 'status', label: '状态', type: 'enum', operators: ['eq', 'empty'] }, { key: 'severity', label: '严重程度', type: 'enum', operators: ['eq'] }];
    const related: EntityFieldDef = { key: 'related_bugs', label: '关联 BUG', type: 'relation', operators: ['any', 'none', 'all', 'empty', 'notEmpty'], related: { entity: 'bug', fields: childFields } };
    const predicate: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'status', op: 'eq', value: 'open' }, { type: 'condition', field: 'severity', op: 'eq', value: 'P0' }] };
    for (const op of related.operators) {
        const group: FilterGroup = { type: 'group', logic: 'or', children: [{ type: 'condition', field: related.key, op, value: predicate }] };
        const saved = serializeQueryPlatformFilter(group, [related]);
        assert.deepEqual(saved.warnings, []);
        assert.equal(saved.filter?.operator, op === 'empty' ? 'is_empty' : op === 'notEmpty' ? 'is_not_empty' : op);
        if (op === 'empty' || op === 'notEmpty') assert.equal('value' in saved.filter!, false);
        else assert.deepEqual(saved.filter?.value, { logic: 'and', children: [{ field: 'status', operator: 'equals', value: 'open' }, { field: 'severity', operator: 'equals', value: 'P0' }] });
        const reopened = parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter)));
        assert.deepEqual(serializeQueryPlatformFilter(reopened, [related]), saved);
        // Losing the editable Schema still preserves the original backend predicate.
        if (op === 'any') assert.deepEqual(serializeQueryPlatformFilter(reopened, []).filter, saved.filter);
    }
    for (const value of [undefined, { type: 'group', logic: 'and', children: [] }, { ...predicate, children: [{ type: 'condition', field: 'status', op: 'eq' }] }]) {
        const saved = serializeQueryPlatformFilter({ type: 'group', logic: 'and', children: [{ type: 'condition', field: related.key, op: 'all', value }] }, [related]);
        assert.equal(saved.filter, undefined);
        assert.equal(saved.warnings.length, 1);
    }
});

test('saving an existing related filter preserves unknown child predicates without dropping the relation', () => {
    const relatedFields: EntityFieldDef[] = [{ key: 'related_bugs', label: '关联 BUG', type: 'relation', operators: ['any'], related: { entity: 'bug', fields: [{ key: 'title', label: '标题', type: 'text', operators: ['contains'] }] } }];
    const raw = { field: 'related_bugs', operator: 'any', value: { logic: 'or' as const, children: [
        { field: 'legacy_status', operator: 'legacy_equals', value: { opaque: ['原值'] } },
        { field: 'title', operator: 'contains', value: '已知条件' },
    ] } };
    const saved = serializeQueryPlatformFilter(parseQueryPlatformFilter(raw), relatedFields);
    assert.deepEqual(saved.filter, raw);
    assert.equal(saved.warnings.length, 1);
});

test('historical business collection predicates remain intact after the selector returns to six choices', () => {
    const businessFields: EntityFieldDef[] = [{ key: 'collaborator_business', label: '协作业务线', type: 'enum', operators: ['in', 'notIn', 'eq', 'neq', 'empty', 'notEmpty'] }];
    for (const operator of ['contains_all', 'not_contains_all', 'set_equals']) {
        const raw = { field: 'collaborator_business', operator, value: ['business-a', 'business-b'] };
        const saved = serializeQueryPlatformFilter(parseQueryPlatformFilter(raw), businessFields);
        assert.deepEqual(saved.filter, raw);
        assert.equal(saved.warnings.length, 1);
    }
});

test('menu scope reductions preserve old UUID, count, derived boolean and handler-name predicates', () => {
    const narrowed: EntityFieldDef[] = [
        { key: 'requirement_count', label: '需求数', type: 'number', operators: ['eq', 'neq', 'gt', 'gte', 'lt', 'lte', 'between'] },
        { key: 'is_closed', label: '是否结项', type: 'enum', operators: ['eq', 'neq'] },
        { key: 'current_assignees', label: '当前处理人', type: 'user', operators: ['eq', 'neq', 'in', 'notIn', 'containsAll', 'notContainsAll', 'setEquals', 'empty', 'notEmpty'] },
    ];
    for (const raw of [
        { field: 'id', operator: 'in', value: ['internal-uuid'] },
        { field: 'requirement_count', operator: 'is_empty' },
        { field: 'is_closed', operator: 'in', value: ['true', 'false'] },
        { field: 'current_assignees', operator: 'contains', value: '历史姓名' },
    ]) {
        const result = serializeQueryPlatformFilter(parseQueryPlatformFilter(raw), narrowed);
        assert.deepEqual(result.filter, raw);
        assert.equal(result.warnings.length, 1);
    }
});

test('creator keeps dynamic current-user tokens through save and reopen', () => {
    const fields: EntityFieldDef[] = [{key:'created_by',label:'创建人',type:'user',operators:['eq','neq','in','notIn']}];
    for (const op of fields[0].operators) {
        const value = ['in','notIn'].includes(op) ? ['$current_user','fixed-user'] : '$current_user';
        const saved=serializeQueryPlatformFilter({type:'group',logic:'and',children:[{type:'condition',field:'created_by',op,value}]},fields);
        assert.deepEqual(saved.warnings,[]);
        assert.deepEqual(saved.filter?.value,value);
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))),fields),saved);
    }
});

test('all user fields retain current-user markers in nested groups and related predicates', () => {
    const users: EntityFieldDef[] = ['pd','pmo','dev','qc','schedule_users','assignee_user'].map(key=>({key,label:key,type:'user',operators:['eq','neq','in','notIn','containsAll','notContainsAll','setEquals']}));
    for(const field of users) for(const op of field.operators) {
        const value=['eq','neq'].includes(op)?'$current_user':['$current_user','fixed'];
        const related: EntityFieldDef={key:'related_tasks',label:'任务',type:'relation',operators:['any'],related:{entity:'task',fields:[field]}};
        const child: FilterGroup={type:'group',logic:'and',children:[{type:'condition',field:field.key,op,value}]};
        const filter: FilterGroup={type:'group',logic:'and',children:[{type:'condition',field:related.key,op:'any',value:child}]};
        const saved=serializeQueryPlatformFilter(filter,[related]);
        assert.deepEqual(saved.warnings,[]);
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))),[related]),saved);
        assert.ok(JSON.stringify(saved.filter).includes('$current_user'));
    }
});

test('legacy personnel presentation without a loaded identity requests an explicit person', async () => {
    const {presentCreatorFilter}=await import('./selectionFilterValue');
    const fields: EntityFieldDef[]=[{key:'pd',label:'PD',type:'user',operators:['eq']}];
    const original: FilterGroup={type:'group',logic:'and',children:[{type:'condition',field:'pd',op:'eq',value:'$current_user'}]};
    const display=presentCreatorFilter(original,fields,null);
    assert.equal(display.children[0].type==='condition' ? display.children[0].value : 'wrong type',undefined);
    assert.equal(original.children[0].type==='condition' ? original.children[0].value : 'wrong type','$current_user');
});
