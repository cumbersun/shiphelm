import assert from 'node:assert/strict';
import test from 'node:test';
import { buildComplexityRows, buildPercentileRows, buildTrendRows } from './metricsDeliveryCharts.ts';

test('complexity table preserves L1–L4, empty cohorts, small samples and target deltas', () => {
    const rows = buildComplexityRows([{ segment: 'L2', label: 'L2', count: 30, avgDays: 16.3, p50Days: 12, p80Days: 22, avgSeconds: 0, p50Seconds: 0, p80Seconds: 0 }]);
    assert.deepEqual(rows.map(row => row.segment), ['L1', 'L2', 'L3', 'L4', 'complexity_other']);
    assert.equal(rows[0].avgDays, null);
    assert.equal(rows[0].delta, null);
    assert.equal(rows[1].delta, 1);
    assert.equal(rows[1].smallSample, false);
    assert.equal(buildComplexityRows([{ ...rows[1], count: 20 } as any])[1].smallSample, true);
});

test('trend uses the selected grain in chronological order and keeps year in labels', () => {
    const points = [{ period: 'month', bucket: '2026-02-01', count: 2, avgDays: 10, p10Days: 4, p20Days: 5, p30Days: 6, p40Days: 7, p50Days: 8, p60Days: 9, p70Days: 10, p80Days: 14, p90Days: 16 }, { period: 'week', bucket: '2026-01-19', count: 1, avgDays: 12, p10Days: 5, p20Days: 6, p30Days: 7, p40Days: 8, p50Days: 9, p60Days: 10, p70Days: 11, p80Days: 15, p90Days: 17 }, { period: 'month', bucket: '2025-12-01', count: 3, avgDays: 20, p10Days: 10, p20Days: 12, p30Days: 14, p40Days: 16, p50Days: 18, p60Days: 20, p70Days: 22, p80Days: 24, p90Days: 26 }];
    assert.deepEqual(buildTrendRows(points, 'month').map(row => row.label), ['2025-12', '2026-02']);
    assert.equal(buildTrendRows(points, 'week')[0].label, '2026-01-19');
    assert.deepEqual(buildTrendRows(undefined, 'month'), []);
    assert.equal(buildTrendRows(points, 'month')[0].baselineDays, 15.3);
});

test('other complexity shows its own sample count and percentiles', () => {
    const rows = buildComplexityRows([{ segment: 'complexity_other', label: '其他', count: 237, avgDays: 18, p50Days: 12, p80Days: 25, avgSeconds: 0, p50Seconds: 0, p80Seconds: 0 }]);
    assert.equal(rows[4].label, '其他');
    assert.equal(rows[4].count, 237);
    assert.equal(rows[4].avgDays, 18);
    assert.equal(rows[4].p80Days, 25);
});

test('percentile rows use P10 through P90 as the x-axis and delivery days as values', () => {
    const rows = buildPercentileRows({
        count: 100,
        avgSeconds: 0,
        avgDays: 10,
        p10Days: 1,
        p20Days: 2,
        p30Days: 3,
        p40Days: 4,
        p50Days: 5,
        p60Days: 6,
        p70Days: 7,
        p80Days: 8,
        p90Days: 9,
        p50Seconds: 0,
        p80Seconds: 0,
    });
    assert.deepEqual(rows.map(row => row.label), ['P10', 'P20', 'P30', 'P40', 'P50', 'P60', 'P70', 'P80', 'P90']);
    assert.deepEqual(rows.map(row => row.days), [1, 2, 3, 4, 5, 6, 7, 8, 9]);
});
