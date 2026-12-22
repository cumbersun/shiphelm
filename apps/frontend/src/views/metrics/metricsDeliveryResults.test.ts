import assert from 'node:assert/strict';
import test from 'node:test';
import { buildDeliveryResultCards } from './metricsDeliveryResults.ts';
const cycle = { count: 3, avgDays: 16.4, p50Days: 13.8, p80Days: 32.4, avgSeconds: 0, p50Seconds: 0, p80Seconds: 0 };
test('result strip shows average, P50 and P80 with baseline detail', () => {
    const cards = buildDeliveryResultCards(cycle);
    assert.deepEqual(cards.map(card => card.label), ['平均交付周期', 'P50 交付周期', 'P80 交付周期']);
    assert.deepEqual(cards.map(card => card.value), ['16.40 天', '13.80 天', '32.40 天']);
    assert.match(cards[0].detail, /样本 3 · 基线 21\.79 天/);
    assert.match(cards[0].detail, /基线 21.79 天/);
    assert.match(cards[0].detail, /提升 24\.7%/);
});
test('missing samples do not show zero; fixed baseline remains visible', () => {
    assert.deepEqual(buildDeliveryResultCards({ ...cycle, count: 0 }).map(card => card.value), ['暂无数据', '暂无数据', '暂无数据']);
    assert.match(buildDeliveryResultCards(undefined)[0].formula, /21.79/);
    assert.match(buildDeliveryResultCards(cycle)[0].detail, /基线 21.79 天/);
    assert.match(buildDeliveryResultCards(cycle)[0].formula, /21.79/);
});
test('baseline remains fixed regardless of delivery duration', () => {
    assert.match(buildDeliveryResultCards({ ...cycle, avgDays: 43.58 })[0].detail, /基线 21.79 天/);
});


test('result formula shows the same configurable inclusive cycle bounds', () => {
    const card = buildDeliveryResultCards(cycle, { deliveryCycleMinDays: 0.25, deliveryCycleMaxDays: 40, deliveryStageWaitMaxDays: 12.5 })[0];
    assert.match(card.formula, /小于 0.25 天、大于 40 天/);
    assert.match(card.formula, /等待超过 12.5 天/);
    assert.match(card.formula, /边界值保留/);
});
