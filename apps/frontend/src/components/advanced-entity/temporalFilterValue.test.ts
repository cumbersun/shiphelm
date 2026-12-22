import assert from 'node:assert/strict';
import test from 'node:test';
import type { EntityFieldDef, FilterCondition, FilterGroup } from './advancedEntityTypes';
import { TEMPORAL_PRESET_OPTIONS, changeTemporalPreset, getTemporalPresetLabel, getTemporalFilterOperatorOptions, formatPickedTemporalCondition, formatPickedFilterDate, getTemporalFilterError, hasInvalidTemporalFilter, needsWideTemporalFilterPanel, parsePickedFilterDate } from './temporalFilterValue';
import { parseQueryPlatformFilter, serializeQueryPlatformFilter } from './queryPlatformFilterModel';

const date: EntityFieldDef = { key: 'approval_date', label: '立项日期', type: 'date', dateType: 'date', operators: ['eq', 'neq', 'gt', 'gte', 'lt', 'lte', 'between', 'empty', 'notEmpty'] };
const timestamp: EntityFieldDef = { ...date, key: 'created_at', dateType: 'timestamptz' };
const range = (value: unknown): FilterCondition => ({ type: 'condition', field: 'created_at', op: 'between', value });

test('strict dates and timestamp ranges respect timezone, leap days and calendar boundaries', () => {
    for (const value of [['2026-10-23', '2026-10-23'], ['2026-10-23T04:00:00Z', '2026-10-23T12:00:00+08:00'], ['2026-10-23T12:00:00+08:00', '2026-10-23'], ['2024-02-29', '2024-03-01']]) assert.equal(getTemporalFilterError(timestamp, range(value)), undefined);
    for (const value of [[], ['2026-10-23'], ['2026-10-23', null], ['2026-10-24', '2026-10-23'], ['2026-02-30', '2026-03-01'], ['2026-10-23T25:00:00Z', '2026-10-24'], ['2026-10-23T12:00:00+24:00', '2026-10-24'], ['2026-10-23T12:00:00+08:60', '2026-10-24'], ['2026-10-23', '2026-10-24', '2026-10-25']]) assert.ok(getTemporalFilterError(timestamp, range(value)), JSON.stringify(value));
    assert.equal(getTemporalFilterError(date, range(['2026-10-23T08:00:00Z', '2026-10-23T00:00:00+08:00'])), undefined, 'natural dates ignore time of day');
    assert.ok(getTemporalFilterError(timestamp, range(['2026-10-23T08:00:00Z', '2026-10-23T00:00:00+08:00'])));
});

test('date-only pickers use Beijing midnight and round-trip without rewriting untouched legacy ISO', () => {
    const selected = new Date(2026, 9, 23, 12, 34, 56);
    assert.equal(formatPickedFilterDate(selected, false), '2026-10-23');
    assert.equal(formatPickedFilterDate(selected, true), '2026-10-23T00:00:00+08:00');
    assert.equal(formatPickedFilterDate(parsePickedFilterDate('2026-10-22T16:00:00Z', false)!, false), '2026-10-23');
    assert.equal(formatPickedFilterDate(parsePickedFilterDate('2026-10-23T12:34:56+08:00', true)!, true), '2026-10-23T00:00:00+08:00');
    assert.equal(formatPickedFilterDate(parsePickedFilterDate('2026-10-23T18:34:56Z', true)!, true), '2026-10-24T00:00:00+08:00');
    assert.equal(formatPickedFilterDate(parsePickedFilterDate('2026-10-22T16:00:00Z', true)!, true), '2026-10-23T00:00:00+08:00');
    for (const field of [date, timestamp]) for (const op of field.operators) {
        const value = op === 'between' ? ['2026-10-23T00:00:00+08:00', '2026-10-23T23:59:59+08:00'] : '2026-10-23T12:34:56+08:00';
        const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: field.key, op, value }] };
        const saved = serializeQueryPlatformFilter(filter, [field]);
        assert.deepEqual(saved.warnings, []);
        if (op !== 'empty' && op !== 'notEmpty') assert.deepEqual(saved.filter?.value, value);
        else assert.equal(Object.prototype.hasOwnProperty.call(saved.filter, 'value'), false);
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), [field]), saved);
    }
});

test('temporal ranges have room for full values while empty checks retain the compact panel', () => {
    const filter: FilterGroup = { type: 'group', logic: 'and', children: [range(['2026-10-23', '2026-10-24'])] };
    assert.equal(needsWideTemporalFilterPanel(filter, [timestamp]), true);
    filter.children = [{ type: 'condition', field: timestamp.key, op: 'eq', value: '2026-10-23T00:00:00+08:00' }];
    assert.equal(needsWideTemporalFilterPanel(filter, [timestamp]), false);
    filter.children = [{ type: 'condition', field: timestamp.key, op: 'empty' }];
    assert.equal(needsWideTemporalFilterPanel(filter, [timestamp]), false);
});

test('timestamp ranges save and reopen Beijing day start and end independently of the browser timezone', () => {
    for (const [startDay, endDay] of [['2026-10-23', '2026-10-23'], ['2026-10-23', '2026-10-24'], ['2024-02-29', '2024-03-01']]) {
        const start = parsePickedFilterDate(startDay, true)!;
        const end = parsePickedFilterDate(endDay, true)!;
        const bounds = [formatPickedFilterDate(start, true, 'start'), formatPickedFilterDate(end, true, 'end')];
        assert.deepEqual(bounds, [`${startDay}T00:00:00+08:00`, `${endDay}T23:59:59+08:00`]);
        const filter: FilterGroup = { type: 'group', logic: 'and', children: [range(bounds)] };
        assert.equal(getTemporalFilterError(timestamp, range(bounds)), undefined);
        const saved = serializeQueryPlatformFilter(filter, [timestamp]);
        assert.deepEqual(saved.filter?.value, bounds);
        assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), [timestamp]), saved);
        assert.equal(formatPickedFilterDate(parsePickedFilterDate(bounds[1], true)!, true, 'end'), bounds[1]);
        assert.equal(formatPickedFilterDate(end, false, 'end'), endDay);
    }
});

test('invalid or half-selected temporal drafts cannot apply or become query payloads', () => {
    for (const value of [undefined, null, '', 0, true, '2026-02-30']) {
        const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: timestamp.key, op: 'gte', value }] };
        assert.equal(hasInvalidTemporalFilter(filter, [timestamp]), true);
        assert.equal(serializeQueryPlatformFilter(filter, [timestamp]).filter, undefined);
    }
    const filter: FilterGroup = { type: 'group', logic: 'or', children: [{ type: 'group', logic: 'and', children: [range(['2026-10-23', undefined])] }] };
    assert.equal(hasInvalidTemporalFilter(filter, [timestamp]), true);
    assert.equal(serializeQueryPlatformFilter(filter, [timestamp]).filter, undefined);
});

test('temporal menu matches Meegle and equality submits a complete calendar day', () => {
    const field: EntityFieldDef = { ...timestamp, operators: ['between','gte','lte','gt','lt','eq','neq','empty','notEmpty'] };
    assert.deepEqual(getTemporalFilterOperatorOptions(field)?.map(option => option.label), ['等于','不等于','大于','大于等于','小于','小于等于','为空','不为空','在区间']);
    const picked = new Date(2026, 9, 23, 12, 30);
    for (const op of ['eq','neq'] as const) {
        const value = formatPickedTemporalCondition(picked);
        assert.equal(value, '2026-10-23');
        const result = serializeQueryPlatformFilter({ type:'group',logic:'and',children:[{type:'condition',field:field.key,op,value}] }, [field]);
        assert.equal(result.filter?.value, '2026-10-23');
        assert.equal(result.filter?.operator, op === 'eq' ? 'equals' : 'not_equals');
    }
    assert.equal(formatPickedTemporalCondition(picked), '2026-10-23');
});


test('relative date presets survive JSON save/reopen without resolving into fixed dates', () => {
    for (const option of TEMPORAL_PRESET_OPTIONS.filter((item) => item.value !== 'custom')) {
        for (const op of ['eq', 'neq', 'gt', 'gte', 'lt', 'lte', 'between'] as const) {
            const condition = changeTemporalPreset({ type: 'condition', field: timestamp.key, op }, option.value);
            assert.equal(getTemporalFilterError(timestamp, condition), undefined);
            const filter: FilterGroup = { type: 'group', logic: 'and', children: [condition] };
            const saved = serializeQueryPlatformFilter(filter, [timestamp]);
            assert.deepEqual(saved.warnings, []);
            assert.deepEqual(saved.filter?.value, condition.value);
            assert.deepEqual(serializeQueryPlatformFilter(parseQueryPlatformFilter(JSON.parse(JSON.stringify(saved.filter))), [timestamp]), saved);
        }
    }
    assert.equal(getTemporalPresetLabel({ relative: 'past_days', days: 14 }), '最近 14 天');
    assert.equal(changeTemporalPreset(range({ relative: 'today' }), 'custom').value, undefined);
    for (const value of [{ relative: 'bad' }, { relative: 'past_days' }, { relative: 'next_days', days: 0 }, { relative: 'past_days', days: 1.5 }, { relative: 'next_days', days: 36501 }]) {
        assert.ok(getTemporalFilterError(timestamp, range(value)));
        assert.equal(serializeQueryPlatformFilter({ type: 'group', logic: 'and', children: [range(value)] }, [timestamp]).filter, undefined);
    }
});
