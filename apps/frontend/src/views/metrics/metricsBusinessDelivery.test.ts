import assert from 'node:assert/strict';
import { describe, test } from 'node:test';
import { readFileSync } from 'node:fs';

import type { BusinessDeliveryMetric } from '@/api/metricsApi';
import { buildBusinessDeliveryChartRows, buildBusinessDeliveryPage, getBusinessDeliveryBarTone, getBusinessDeliveryIssues, getDeliveryDetailDiagnosis } from './metricsBusinessDelivery';

function metric(
    businessId: string,
    avgDeliveryDays: number,
    children?: BusinessDeliveryMetric[],
): BusinessDeliveryMetric {
    return {
        businessId,
        businessName: businessId,
        level: children ? 'parent' : 'child',
        total: 1,
        completed: 1,
        sampleCount: 1,
        excludedCount: 0,
        avgDeliveryDays,
        children,
    };
}

describe('buildBusinessDeliveryPage', () => {
    test('colors cycles above the platform average orange and the rest green', () => {
        const row = buildBusinessDeliveryChartRows([metric('line', 13.32)])[0];

        assert.equal(getBusinessDeliveryBarTone({ ...row, avgDeliveryDays: 13.33 }, 13.32), 'warning');
        assert.equal(getBusinessDeliveryBarTone(row, 13.32), 'success');
        assert.equal(getBusinessDeliveryBarTone({ ...row, avgDeliveryDays: 3 }, 13.32), 'success');
        assert.equal(getBusinessDeliveryBarTone({ ...row, hasData: false }, 13.32), 'muted');
    });

    test('keeps every parent business in the chart and sorts available cycles descending', () => {
        const withoutSample = { ...metric('no-data', 0), sampleCount: 0, avgDeliveryDays: null };
        const rows = buildBusinessDeliveryChartRows([
            metric('fast', 3),
            withoutSample,
            metric('slow', 18),
        ]);

        assert.deepEqual(rows.map((row) => row.businessId), ['slow', 'fast', 'no-data']);
        assert.equal(rows.length, 3);
        assert.equal(rows[2].hasData, false);
    });

    test('exposes exact progress drilldowns and anomaly explanations in the metrics page', () => {
        const pageSource = readFileSync(new URL('./MetricsPage.tsx', import.meta.url), 'utf8');
        const apiSource = readFileSync(new URL('../../api/metricsApi.ts', import.meta.url), 'utf8');

        assert.match(pageSource, /title="查看已完成需求"/);
        assert.match(pageSource, /title="查看全部需求"/);
        assert.match(pageSource, /异常诊断/);
        assert.match(pageSource, /明细异常摘要/);
        assert.match(pageSource, />柱状图</);
        assert.match(pageSource, /BusinessDeliveryBarChart/);
        assert.ok(pageSource.indexOf("header: '平均交付周期'") < pageSource.indexOf("header: '异常诊断'"));
        assert.match(pageSource, /averageDays=\{data\?\.deliveryCycle\.count \? data\.deliveryCycle\.avgDays : null\}/);
        assert.match(pageSource, /getBusinessDeliveryBarTone\(row, averageDays\)/);
        assert.match(apiSource, /\/api\/metrics\/business-delivery\/details/);
    });

    test('explains detail-level data contradictions and long cycles', () => {
        assert.deepEqual(getDeliveryDetailDiagnosis({ story_id: '1', segment: 'all', status: 'DONE' }), {
            label: '字段矛盾',
            detail: '状态为已完成，但缺少完成时间',
            severity: 'danger',
        });
        assert.equal(getDeliveryDetailDiagnosis({ story_id: '2', segment: 'all', delivery_days: 5 }), null);
        assert.equal(getDeliveryDetailDiagnosis({ story_id: '3', segment: 'all', delivery_days: 20 })?.label, '周期偏高');
    });

    test('classifies contradictory counts before performance warnings', () => {
        const row = {
            ...metric('broken', 20),
            total: 4,
            completed: 5,
            sampleCount: 6,
            excludedCount: 1,
        };

        assert.deepEqual(getBusinessDeliveryIssues(row).map((issue) => issue.code), [
            'count_mismatch',
            'slow_delivery',
        ]);
    });

    test('surfaces missing samples, high exclusion, slow delivery and low completion', () => {
        const noSample = { ...metric('no-sample', 0), total: 10, completed: 3, sampleCount: 0, excludedCount: 2 };
        assert.deepEqual(getBusinessDeliveryIssues(noSample).map((issue) => issue.code), [
            'missing_samples',
            'low_completion',
        ]);

        const highExclusion = { ...metric('excluded', 10), total: 10, completed: 10, sampleCount: 6, excludedCount: 4 };
        assert.deepEqual(getBusinessDeliveryIssues(highExclusion).map((issue) => issue.code), [
            'high_exclusion',
            'slow_delivery',
        ]);
    });

    test('sorts severe aggregate anomalies before normal rows', () => {
        const page = buildBusinessDeliveryPage(
            [
                metric('healthy', 5),
                { ...metric('warning', 20), total: 10, completed: 10 },
                { ...metric('broken', 5), total: 1, completed: 2 },
            ],
            [{ id: 'diagnosis', desc: true }],
            [],
            1,
            8,
        );

        assert.deepEqual(page.rows.map((row) => row.businessId), ['broken', 'warning', 'healthy']);
    });

    test('keeps expanded children directly below their sorted parent', () => {
        const page = buildBusinessDeliveryPage(
            [
                metric('parent-a', 10, [metric('child-a', 100)]),
                metric('parent-b', 20, [metric('child-b', 1)]),
            ],
            [{ id: 'avgDeliveryDays', desc: true }],
            ['parent-a', 'parent-b'],
            1,
            8,
        );

        assert.deepEqual(page.rows.map((row) => row.businessId), [
            'parent-b',
            'child-b',
            'parent-a',
            'child-a',
        ]);
    });

    test('paginates parents before inserting expanded children', () => {
        const page = buildBusinessDeliveryPage(
            [
                metric('parent-a', 30, [metric('child-a', 20)]),
                metric('parent-b', 10),
            ],
            [{ id: 'avgDeliveryDays', desc: true }],
            ['parent-a'],
            2,
            1,
        );

        assert.deepEqual(page.rows.map((row) => row.businessId), ['parent-b']);
        assert.equal(page.pageCount, 2);
        assert.equal(page.totalParents, 2);
    });
});


test('detail anomaly text uses configured cycle limits and keeps the upper boundary', () => {
    const item = { story_id: 'threshold', segment: 'all', delivery_days: 35 };
    assert.match(getDeliveryDetailDiagnosis(item)?.detail ?? '', /超过 31 天/);
    assert.equal(getDeliveryDetailDiagnosis(item, { deliveryCycleMaxDays: 40 })?.label, '周期偏高');
    assert.equal(getDeliveryDetailDiagnosis({ ...item, delivery_days: 40 }, { deliveryCycleMaxDays: 40 })?.label, '周期偏高');
});
