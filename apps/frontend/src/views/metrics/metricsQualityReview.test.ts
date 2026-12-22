import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { buildQualityReviewMetricCards } from './metricsQualityReview.ts';

test('builds the three PRD quality review metrics with empty-safe values', () => {
        const cards = buildQualityReviewMetricCards({
            aiMetricsAvailable: true,
            reviewDuration: {
                available: true,
                count: 8,
                avgSeconds: 10_800,
                avgHours: 3,
                p50Seconds: 7_200,
                p50Hours: 2,
                p95Seconds: 21_600,
                p95Hours: 6,
            },
            suggestionAdoption: { total: 12, valid: 10, adopted: 7, adoptionRate: 0.7 },
            checkItemDistribution: [
                { type: 'PD', label: '产品完整性', count: 4, rate: 0.4 },
                { type: 'RD', label: '研发可实现性', count: 6, rate: 0.6 },
            ],
        });

        assert.deepEqual(cards, [
            { label: '审查节点耗时', value: '3.00 小时', detail: '8 个样本 · P95 6.00 小时' },
            { label: 'AI 建议采纳率', value: '70.0%', detail: '已采纳 7 / 有效建议 10' },
            { label: '检查项占比', value: '研发可实现性 60.0%', detail: '产品完整性 4（40.0%） · 研发可实现性 6（60.0%）' },
        ]);
});

test('shows no-data copy when no review samples or findings exist', () => {
        const cards = buildQualityReviewMetricCards({
            aiMetricsAvailable: true,
            reviewDuration: { count: 0, avgSeconds: 0, avgHours: 0, p50Seconds: 0, p50Hours: 0, p95Seconds: 0, p95Hours: 0 },
            suggestionAdoption: { total: 0, valid: 0, adopted: 0, adoptionRate: 0 },
            checkItemDistribution: [],
    });

    assert.deepEqual(cards.map((card) => card.value), ['暂无数据', '暂无数据', '暂无数据']);
});

test('shows a source unavailable state instead of zero or no-data AI metrics', () => {
    const cards = buildQualityReviewMetricCards({
        aiMetricsAvailable: false,
        reviewDuration: { count: 2, avgSeconds: 3600, avgHours: 1, p50Seconds: 3600, p50Hours: 1, p95Seconds: 3600, p95Hours: 1 },
        suggestionAdoption: { total: 0, valid: 0, adopted: 0, adoptionRate: 0 },
        checkItemDistribution: [],
    });

    assert.equal(cards[0].value, '1.00 小时');
    assert.deepEqual(cards.slice(1).map((card) => card.value), ['数据源不可用', '数据源不可用']);
    assert.deepEqual(cards.slice(1).map((card) => card.detail), ['质量审查明细数据源未连接', '质量审查明细数据源未连接']);
});

test('does not present unfiltered duration when auto-pass metadata is unavailable', () => {
    const cards = buildQualityReviewMetricCards({
        aiMetricsAvailable: false,
        reviewDuration: { available: false, count: 99, avgSeconds: 3600, avgHours: 1, p50Seconds: 2, p50Hours: 0, p95Seconds: 7200, p95Hours: 2 },
        suggestionAdoption: { total: 0, valid: 0, adopted: 0, adoptionRate: 0 },
        checkItemDistribution: [],
    });

    assert.equal(cards[0].value, '数据源不可用');
    assert.equal(cards[0].detail, '无法排除自动通过样本');
});

test('renders the PRD quality review metric section on the metrics page', () => {
    const source = readFileSync(new URL('./MetricsPage.tsx', import.meta.url), 'utf8');
    assert.match(source, />PRD 质量审查</);
    assert.match(source, /buildQualityReviewMetricCards/);
    assert.match(source, /审查节点耗时/);
    assert.match(source, /AI 建议采纳率/);
    assert.match(source, /检查项占比/);
    assert.match(source, /所选时间范围内的全部审查轮次/);
    assert.match(source, /aria-label="检查项类型分布"/);
    assert.match(source, /查看明细/);
    assert.match(source, /QualityReviewDrilldownDialog/);
});

test('quality review drilldown exposes rejection reason and Excel export', () => {
    const source = readFileSync(new URL('./QualityReviewDrilldownDialog.tsx', import.meta.url), 'utf8');
    assert.match(source, /不采纳理由/);
    assert.match(source, /导出 Excel/);
    assert.match(source, /fetchAllQualityReviewDetails/);
});
