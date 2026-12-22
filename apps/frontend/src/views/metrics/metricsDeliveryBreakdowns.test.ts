import assert from 'node:assert/strict';
import test from 'node:test';
import { buildFormRows, getBusinessTargetStatus, buildBusinessTargetRows, buildVisibleBusinessTargetRows } from './metricsDeliveryBreakdowns.ts';
test('business target boundaries use the confirmed 10 percent threshold', () => {
    assert.equal(getBusinessTargetStatus(15.3), '达标');
    assert.equal(getBusinessTargetStatus(15.31), '略超');
    assert.equal(getBusinessTargetStatus(16.83), '略超');
    assert.equal(getBusinessTargetStatus(16.84), '偏慢');
});
test('forms always have separate rows and absent samples stay empty', () => {
    const rows = buildFormRows(undefined);
    assert.deepEqual(rows.map(row => row.label), ['产品需求', '快速优化']);
    assert.equal(rows[0].avgDays, null);
    assert.equal(rows[1].count, 0);
});
test('business comparison retains no-sample rows and calculates target delta', () => {
    const base = {businessId: 'a', businessName: '增长', level: 'parent', total: 4, completed: 3, sampleCount: 3, excludedCount: 0, avgDeliveryDays: 14.2};
    const rows = buildBusinessTargetRows([base, {...base, businessId: 'b', sampleCount: 0}]);
    assert.equal(rows.length, 2);
    assert.equal(rows[1].days, null);
    assert.equal(rows[1].status, '暂无数据');
    assert.equal(rows[0].delta, -1.1);
    assert.equal(rows[0].status, '达标');
});

test('business table expands children without pagination or altering parent aggregates', () => {
    const base = {businessId: 'a', businessName: '一级', level: 'parent', total: 4, completed: 3, sampleCount: 3, excludedCount: 0, avgDeliveryDays: 14.2};
    const items = [{...base, children: [{...base, businessId: 'child', level: 'child', sampleCount: 0}]}, ...Array.from({length: 15}, (_, i) => ({...base, businessId: `p${i}`}))];
    assert.equal(buildVisibleBusinessTargetRows(items, []).length, 16);
    const expanded = buildVisibleBusinessTargetRows(items, ['a']);
    assert.equal(expanded.length, 17);
    assert.equal(expanded[1].businessId, 'child');
    assert.equal(expanded[1].depth, 1);
    assert.equal(expanded[1].days, null);
    assert.equal(expanded[0].days, 14.2);
});

test('default cycle sorting is descending within each level with missing samples last', () => {
    const base = {businessId: 'short', businessName: '短', level: 'parent', total: 1, completed: 1, sampleCount: 1, excludedCount: 0, avgDeliveryDays: 2};
    const items = [base, {...base, businessId: 'empty', sampleCount: 0, avgDeliveryDays: 100}, {...base, businessId: 'long', avgDeliveryDays: 20, children: [
        {...base, businessId: 'child-empty', sampleCount: 0}, {...base, businessId: 'child-short'}, {...base, businessId: 'child-long', avgDeliveryDays: 30},
    ]}];
    const original = JSON.stringify(items);
    assert.deepEqual(buildVisibleBusinessTargetRows(items, ['long']).map(row => row.businessId), ['long', 'child-long', 'child-short', 'child-empty', 'short', 'empty']);
    assert.equal(JSON.stringify(items), original);
});
