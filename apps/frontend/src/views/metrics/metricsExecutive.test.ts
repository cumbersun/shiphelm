import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { buildBenchmarkCopy, buildExecutiveSummary, findTopNodeDwell, formatDwellDays, formatPercent, formatSegmentBarValue, sortDeliveryComplexitySegments } from './metricsExecutive.ts';
import { filterMetricsSpaceOptions, METRICS_TEST_SPACE_ID, normalizeMetricsSpaceId } from './metricsSpaceFilter.ts';

const metricsPageSource = readFileSync(new URL('./MetricsPage.tsx', import.meta.url), 'utf8');

test('metrics date range allows filtering a single day', () => {
    assert.match(
        metricsPageSource,
        /<DateRangePickerDesktop[\s\S]*?placeholder="选择日期范围"[\s\S]*?allowSingleDateInRange/,
    );
});

test('uses one compact date-range control without a conflicting month picker', () => {
    assert.match(metricsPageSource, /metrics-filter-date-group/);
    assert.doesNotMatch(metricsPageSource, /MonthPickerDesktop/);
    assert.match(metricsPageSource, /<DateRangePickerDesktop[\s\S]*?type="primary"[\s\S]*?size="md"[\s\S]*?dropdownPosition="bottom-start"/);
});

test('renders delivery result cards without a separate P50 toggle', () => {
    assert.match(metricsPageSource, /deliveryResults.map/);
    assert.match(metricsPageSource, /buildDeliveryResultCards/);
    assert.doesNotMatch(metricsPageSource, /showP50/);
});

test('uses the shared compact empty state for agent effectiveness cards', () => {
    assert.match(metricsPageSource, /import \{ EmptyState \} from '@\/ui\/EmptyState';/);
    assert.match(
        metricsPageSource,
        /value == null \? \([\s\S]*?<EmptyState[\s\S]*?label="暂无可计算数据"[\s\S]*?\) : \([\s\S]*?<RingGauge/,
    );
    assert.match(metricsPageSource, /<EmptyState label="暂无任务" className="px-6 py-4" \/>/);
    assert.doesNotMatch(metricsPageSource, /value == null \? '暂无数据' : formatPct/);
});

test('uses server pagination for Codrive metric drilldowns', () => {
    assert.match(metricsPageSource, /useDeliveryCycleDetailsQuery\([\s\S]*?limit: DRILLDOWN_PAGE_SIZE, offset: \(drilldownPage - 1\) \* DRILLDOWN_PAGE_SIZE/);
    assert.match(metricsPageSource, /total=\{drilldownTotal\}/);
    assert.doesNotMatch(metricsPageSource, /showSizeChanger/);
});

test('filters the test space from metrics page options', () => {
    const spaces = filterMetricsSpaceOptions([
        { id: 'production-space', name: '正式空间' },
        { id: METRICS_TEST_SPACE_ID, name: '测试空间' },
    ]);

    assert.deepEqual(spaces, [{ id: 'production-space', name: '正式空间' }]);
    assert.equal(normalizeMetricsSpaceId(METRICS_TEST_SPACE_ID), undefined);
    assert.equal(normalizeMetricsSpaceId('production-space'), 'production-space');
});

test('offers latest and legacy node dwell metric tabs', () => {
    assert.match(metricsPageSource, /<Tabs\.Tab value="latest">新口径（含等待）<\/Tabs\.Tab>/);
    assert.match(metricsPageSource, /<Tabs\.Tab value="legacy">旧口径（执行耗时）<\/Tabs\.Tab>/);
    assert.match(metricsPageSource, /data\?\.nodeDwellLegacy \?\? \[\]/);
});

test('supports drilling into node dwell scope, included, and excluded requirements', () => {
    assert.match(metricsPageSource, /useNodeDwellDetailsQuery/);
    assert.match(metricsPageSource, /text-\[var\(--color-text-text-brand,#0068ff\)\][\s\S]*?>范围 \{row\.scopeCount\}/);
    assert.match(metricsPageSource, /text-\[var\(--color-text-text-success,var\(--app-success\)\)\][\s\S]*?>符合 \{row\.count\}/);
    assert.match(metricsPageSource, /text-\[var\(--color-text-text-secondary,var\(--app-text-muted\)\)\][\s\S]*?>不符合 \{row\.excludedCount\}/);
    assert.match(metricsPageSource, /source: 'node'/);
    assert.match(metricsPageSource, /onDrilldown\(row, 'all'\)/);
    assert.match(metricsPageSource, /onDrilldown\(row, 'included'\)/);
    assert.match(metricsPageSource, /onDrilldown\(row, 'excluded'\)/);
});

test('labels node drilldown timestamps with their actual meanings', () => {
    assert.match(metricsPageSource, /header: '需求创建时间'/);
    assert.match(metricsPageSource, /header: '上一节点完成时间'/);
    assert.match(metricsPageSource, /header: '当前节点开始时间'/);
    assert.match(metricsPageSource, /header: '当前节点完成时间'/);
    assert.doesNotMatch(metricsPageSource, /drilldownTarget\?\.source === 'node'[\s\S]{0,1200}header: '完成时间'/);
});

test('explains product-only stages using one additive delivery cohort', () => {
    const formula = metricsPageSource.match(/nodeDwellBreakdown: '([^']+)'/)?.[1];
    assert.ok(formula, 'the stage explanation must exist');
    assert.match(formula, /仅统计产品需求.*有效需求作为统一母集/);
    assert.match(formula, /缺少阶段节点时将区间归入下一个有效阶段/);
    assert.match(formula, /末段补齐至需求完成时间.*七阶段逐需求合计等于产品需求交付周期/);
    assert.match(formula, /阶段平均值使用同一批需求作为分母/);
    assert.match(formula, /实际执行时长限制在对应阶段区间内.*等待时长 = 阶段区间 - 实际执行时长/);
});

test('formats executive percentages with two decimals', () => {
    assert.equal(formatPercent(0.3585), '35.85%');
});

test('formats segment benchmark chart values with day unit', () => {
    assert.equal(formatSegmentBarValue(18.34), '18.34 天');
});

test('sorts requirement delivery segments from L1 to L4', () => {
    const rows = sortDeliveryComplexitySegments([
        { segment: 'L4', label: 'L4', avgDays: 8 },
        { segment: 'L2', label: 'L2', avgDays: 3 },
        { segment: 'L1', label: 'L1', avgDays: 1 },
        { segment: 'L3', label: 'L3', avgDays: 5 },
    ] as any);

    assert.deepEqual(rows.map((row) => row.segment), ['L1', 'L2', 'L3', 'L4']);
});

test('renders requirement complexity delivery cycle section', () => {
    assert.match(metricsPageSource, /需求复杂度交付周期/);
    assert.match(metricsPageSource, /deliveryCycleComplexitySegments/);
    assert.match(metricsPageSource, /L1: '配置\/文案\/参数级'/);
    assert.match(metricsPageSource, /L2: '功能\/规则级'/);
    assert.match(metricsPageSource, /L3: '跨端\/跨系统级'/);
    assert.match(metricsPageSource, /L4: '建站\/专项级'/);
    assert.match(metricsPageSource, /labelDescriptions=\{COMPLEXITY_DESCRIPTIONS\}/);
    assert.match(metricsPageSource, /setDrilldownTarget\(\{ source: 'codrive', segment: row\.segment, title: `复杂度 \$\{row\.label\}` \}\)/);
});

test('supports drilling into requirement priority delivery samples', () => {
    assert.match(metricsPageSource, /setDrilldownTarget\(\{ source: 'codrive', segment: row\.segment, title: `优先级 \$\{row\.label\}` \}\)/);
});

test('formats node dwell durations in days without rounding short values to zero', () => {
    assert.equal(formatDwellDays(0.85), '<0.01 天');
    assert.equal(formatDwellDays(288), '<0.01 天');
    assert.equal(formatDwellDays(86400), '1.00 天');
});

test('finds the node with the longest average dwell time', () => {
    const node = findTopNodeDwell({
        nodeDwell: [
            { title: '需求新建', nodeCode: 'start_1', avgHours: 88.68, p50Hours: 0.58, count: 1, avgSeconds: 0, p50Seconds: 0, p90Seconds: 0, p90Hours: 0 },
            { title: '需求测试', nodeCode: 'design_3', avgHours: 16.1, p50Hours: 1.08, count: 1, avgSeconds: 0, p50Seconds: 0, p90Seconds: 0, p90Hours: 0 },
        ],
    } as any);

    assert.equal(node?.title, '需求新建');
});

test('builds neutral benchmark copy when Meegle baseline is available', () => {
    const copy = buildBenchmarkCopy(
        [{ segment: 'simple', label: '简单需求', p50Days: 0.02, avgDays: 2.3, count: 35 } as any],
        new Map([['快速', { segment: '快速', median_days: 13, avg_days: 20.1, p90_days: 46.1, count: 12508, buckets: [] }]]),
    );

    assert.equal(copy, '已接入 Meegle 历史基线（周期起点口径不同）');
});

test('reports an available Meegle baseline even when Codrive has no segment sample', () => {
    const copy = buildBenchmarkCopy(
        [],
        new Map([['总体', { segment: '总体', median_days: 13, avg_days: 20.1, p90_days: 46.1, count: 12508, buckets: [] }]]),
    );

    assert.equal(copy, '已接入 Meegle 历史基线（周期起点口径不同）');
});

test('distinguishes an unmatched Meegle segment from a missing baseline', () => {
    const copy = buildBenchmarkCopy(
        [{ segment: 'simple', label: '简单需求', p50Days: 0.02, avgDays: 2.3, count: 35 } as any],
        new Map([['总体', { segment: '总体', median_days: 13, avg_days: 20.1, p90_days: 46.1, count: 12508, buckets: [] }]]),
    );

    assert.equal(copy, 'Meegle 基线已接入，当前分层暂无匹配项');
});

test('shows delivery cycle sample count by default', () => {
    const summary = buildExecutiveSummary({
        filter: {},
        requirementSummary: { total: 3, completed: 3 },
        deliveryCycle: {
            count: 3,
            avgSeconds: 172800,
            avgDays: 2,
            p50Seconds: 86400,
            p50Days: 1,
            p80Seconds: 259200,
            p80Days: 3,
        },
        deliveryCycleSegments: [],
        nodeDwell: [],
        nodeDwellLegacy: [],
        agentTaskSuccess: {
            total: 0,
            success: 0,
            failed: 0,
            cancelled: 0,
            running: 0,
            pending: 0,
            other: 0,
            finished: 0,
            successRate: 0,
            successRateFinished: 0,
        },
        agentCoverage: { totalRequirements: 0, coveredRequirements: 0, coverageRate: 0 },
        agentArtifactAdoption: { total: 0, adopted: 0, adoptionRate: 0 },
    }, '已接入 Meegle 历史基线');

    assert.equal(summary[0].label, '交付周期');
    assert.equal(summary[0].detail, '样本 3 个');
});

test('keeps the executive delivery summary focused on sample count', () => {
    const summary = buildExecutiveSummary({
        filter: {},
        requirementSummary: { total: 3, completed: 3 },
        deliveryCycle: {
            count: 3,
            avgSeconds: 172800,
            avgDays: 2,
            p50Seconds: 86400,
            p50Days: 1,
            p80Seconds: 259200,
            p80Days: 3,
        },
        deliveryCycleSegments: [],
        nodeDwell: [],
        nodeDwellLegacy: [],
        agentTaskSuccess: {
            total: 0,
            success: 0,
            failed: 0,
            cancelled: 0,
            running: 0,
            pending: 0,
            other: 0,
            finished: 0,
            successRate: 0,
            successRateFinished: 0,
        },
        agentCoverage: { totalRequirements: 0, coveredRequirements: 0, coverageRate: 0 },
        agentArtifactAdoption: { total: 0, adopted: 0, adoptionRate: 0 },
    }, '已接入 Meegle 历史基线');

    assert.equal(summary[0].detail, '样本 3 个');
});

test('builds four executive summary items', () => {
    const summary = buildExecutiveSummary(undefined, 'Meegle 基线未接入');

    assert.equal(summary.length, 4);
    assert.deepEqual(summary.map((item) => item.label), ['交付周期', 'Agent 任务成功率', 'Agent 需求覆盖率', '主要瓶颈']);
    assert.equal(summary[1].value, '暂无数据');
    assert.equal(summary[1].detail, '暂无已结束任务 · 任务总数 0');
});

test('does not render zero as a real metric when denominators are empty', () => {
    const summary = buildExecutiveSummary({
        filter: {},
        requirementSummary: { total: 0, completed: 0 },
        deliveryCycle: { count: 0, avgSeconds: 0, avgDays: 0, p50Seconds: 0, p50Days: 0, p80Seconds: 0, p80Days: 0 },
        deliveryCycleSegments: [],
        nodeDwell: [],
        nodeDwellLegacy: [],
        agentTaskSuccess: { total: 0, success: 0, failed: 0, cancelled: 0, running: 0, pending: 0, other: 0, finished: 0, successRate: 0, successRateFinished: 0 },
        agentCoverage: { totalRequirements: 0, coveredRequirements: 0, coverageRate: 0 },
        agentArtifactAdoption: { total: 0, adopted: 0, adoptionRate: 0 },
    }, 'Meegle 基线未接入');

    assert.equal(summary[0].value, '暂无数据');
    assert.equal(summary[0].detail, '暂无有效交付样本');
    assert.equal(summary[2].value, '暂无数据');
    assert.match(summary[2].detail, /产物采纳率（FINAL 近似） 暂无数据/);
});

test('metrics defaults to global scope rather than an invisible remembered workspace', () => {
    assert.doesNotMatch(metricsPageSource, /readSelectedProjectSpaceId/);
    assert.match(metricsPageSource, /normalizeMetricsSpaceId\(spaceIdFromUrl\)/);
});

test('non-baseline delivery result cards open the current Codrive sample cohort with metric context', () => {
    const cards = metricsPageSource.slice(metricsPageSource.indexOf('{deliveryResults.map'), metricsPageSource.indexOf('<section', metricsPageSource.indexOf('{deliveryResults.map')));
    assert.match(cards, /const canDrilldown = item.drilldown !== false/);
    assert.match(cards, /const CardContainer = canDrilldown \? 'button' : 'div'/);
    assert.match(cards, /onClick=\{canDrilldown \? \(\) => setDrilldownTarget\(\{ source: 'codrive', segment: 'all', title: item.label, description: item.formula \}\) : undefined\}/);
    assert.match(metricsPageSource, /drilldownTarget\?\.description/);
});


test('stage waiting uses the confirmed current cohort and matching node drilldown', () => {
    assert.match(metricsPageSource, /<StageWaitingTable stages=\{data\?\.nodeDwell\}/);
    assert.match(metricsPageSource, /title: `\$\{stage.title\} · 周期与等待`, nodeCode: stage.nodeCode, nodeScope: 'included', nodeMode: 'latest'/);
});
