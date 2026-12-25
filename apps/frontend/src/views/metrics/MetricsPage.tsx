import { MetricsOutlierFilter } from './MetricsOutlierFilter';
import { getDeliveryOutlierConfig, deliveryOutlierFormula } from './metricsOutlierRules';
import { FormulaHint } from './FormulaHint';
import { MetricsOverviewSkeleton } from '@/ui/ContentSkeletons';
import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { useMetricsDrilldownPagination } from './useMetricsDrilldownPagination';
import { MANAGEMENT_FILTER_SELECT_CLASS_NAMES } from '@/components/advanced-entity/managementListStyles';
import tableStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import type { SortingState } from '@tanstack/react-table';
import { useSearchParams } from 'react-router-dom';
import { collectDrilldownPages, createDrilldownWorkbook } from './metricsDrilldownExport';
import { fetchDeliveryCycleDetails, fetchDeliveryCycleExclusions, fetchNodeDwellDetails, fetchBusinessDeliveryDetails, fetchMeegleBaselineDetails, fetchPlatformUsageDetails } from '@/api/metricsApi';
// 图标统一使用 Tabler：业务线 IconSitemap、空间 IconStack2，与侧栏和其他管理页一致。
import {
    IconSitemap as Network,
    IconStack2 as Layers,
    IconAlertTriangle as AlertTriangle,
    IconExternalLink as ExternalLink,
    IconSparkles as Sparkles,
    IconRoute as Workflow,
} from '@/ui/icons';
import dayjs from 'dayjs';
import { Alert as GateAlert, Button, Select, Tabs, Tooltip, showNotification } from '@gate/gate-ui';
import { DateRangePickerDesktop } from '@/ui/DatePicker';
import {
    Bar,
    BarChart,
    CartesianGrid,
    Cell,
    LabelList,
    ResponsiveContainer,
    Tooltip as RechartsTooltip,
    XAxis,
    YAxis,
} from 'recharts';

import './MetricsPage.css';
import pageStyles from './MetricsPage.module.css';
import { MetricsCard, MetricsCardSkeleton, MetricsKpiStrip } from './MetricsLayout';
import { SkillCoverageSection } from './SkillCoverageSection';
import { PlatformUsageSection } from './PlatformUsageSection';
import { CoverageProcessSection } from './CoverageProcessSection';
import { StageWaitingTable } from './StageWaitingTable';
import { DeliveryBreakdownTables } from './DeliveryBreakdownTables';
import { DeliveryResultCharts } from './DeliveryResultCharts';

import {
    useMeegleBaselineDetailsQuery,
    useMeegleBaselineQuery,
    useMetricsOverviewQuery,
    useMetricsOverviewSummaryQuery,
    usePlatformUsageQuery,
    usePlatformUsageDetailsQuery,
    useBusinessDeliveryQuery,
    useBusinessDeliveryDetailsQuery,
    useDeliveryCycleDetailsQuery,
    useDeliveryCycleExclusionsQuery,
    useNodeDwellDetailsQuery,
    type BusinessDeliveryMetric,
    type BusinessDeliveryDetailScope,
    streamMetricsDiagnosis,
    type DeliveryCycleDetailItem,
    type DeliveryCycleSegmentMetric,
    type MetricsDiagnosisResponse,
    type MeegleTypeDist,
    type MetricsFilter,
    type RequirementThroughputMetricType,
    type NodeDwellMetric,
    type NodeDwellDetailScope,
} from '@/api/metricsApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { useParentBusinessesQuery } from '@/api/parentBusinessApi';
import { saveSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import { DataTable, DataTablePagination, Dialog, MetricSummaryCard, PageHeader, Pagination, SectionLoading, Tag, createDataTableColumn, type DataTableColumnDef } from '@/ui';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { EmptyState } from '@/ui/EmptyState';
import { ChatMarkdown } from '@/views/topics/ChatMarkdown';
import { buildDeliveryResultCards, DELIVERY_CYCLE_FORMULA } from './metricsDeliveryResults';
import { buildBenchmarkCopy, formatDays, formatDwellDays, sortDeliveryComplexitySegments } from './metricsExecutive';
import { getAgentTaskRateBreakdown } from './metricsRates';
import { buildBusinessDeliveryChartRows, buildBusinessDeliveryPage, getBusinessDeliveryBarTone, getBusinessDeliveryIssues, getDeliveryDetailDiagnosis, type BusinessDeliveryChartRow } from './metricsBusinessDelivery';
import { buildQualityReviewMetricCards } from './metricsQualityReview';
import { QualityReviewDrilldownDialog, type QualityReviewDrilldownTarget } from './QualityReviewDrilldownDialog';
import { filterMetricsSpaceOptions, normalizeMetricsSpaceId } from './metricsSpaceFilter';
import { hasMetricsFilterSearchState, readMetricsFilterSearchState, readMetricsFilterStorage, writeMetricsFilterSearchState, writeMetricsFilterStorage } from './metricsFilterPersistence';


const SEGMENT_ORDER = ['complex', 'simple'];
const PRIORITY_ORDER = ['P0', 'P1', 'P2', 'P3', 'P4', '未设置'];
type RequirementStatusScope = 'completed' | 'all';
type NodeDwellMetricMode = 'latest' | 'legacy';
type DeliveryDrilldownTarget = {
    source: 'codrive' | 'meegle' | 'excluded' | 'business' | 'node' | 'throughput';
    segment: string;
    title: string;
    description?: string;
    trendPeriod?: 'month' | 'week';
    trendBucket?: string;
    businessId?: string;
    businessScope?: BusinessDeliveryDetailScope;
    nodeCode?: string;
    nodeScope?: NodeDwellDetailScope;
    nodeMode?: NodeDwellMetricMode;
    throughputMetric?: RequirementThroughputMetricType;
};

const DRILLDOWN_PAGE_SIZE = 10;

const METRIC_FORMULAS = {
    agentExecutionSuccess: 'Agent 执行成功率 = 成功完成的 Agent 任务数 / 已结束的 Agent 任务数。已结束任务包含成功、失败、取消。',
    agentFailure: 'Agent 任务失败率 = 失败的 Agent 任务数 / 已结束的 Agent 任务数。已结束任务包含成功、失败、取消。',
    agentCancellation: 'Agent 任务取消率 = 取消的 Agent 任务数 / Agent 任务总数。',
    agentCoverage: 'Agent 有效覆盖率 = 当前需求范围内，有 Agent 执行且产出最终结果的需求数 / 当前需求范围内需求总数。',
    artifactAdoption: '平台暂无独立采纳记录；Agent 产物采纳率以 FINAL 类型 active 产物数 / 全部 active 产物数近似。',
    segmentCompare: '整体交付周期参考对比：Codrive 从产品需求的需求设计节点或快速优化的需求开发节点开始时间计算至需求完成时间，Meegle 从需求创建时间计算至需求完成时间。由于周期起点不同，仅作参考对比；异常样本是否纳入由顶部开关控制。',
    nodeDwellBreakdown: '仅统计产品需求，并使用产品需求平均交付周期的有效需求作为统一母集。按需求方案设计、UI设计、需求开发、需求测试、需求验收、需求发布、线上验收的完成边界切分每条需求的端到端交付区间；缺少阶段节点时将区间归入下一个有效阶段，末段补齐至需求完成时间，因此七阶段逐需求合计等于产品需求交付周期。阶段平均值使用同一批需求作为分母。实际执行时长限制在对应阶段区间内，等待时长 = 阶段区间 - 实际执行时长。',
    taskStatus: 'Agent 任务状态分布 = 按 Agent 任务当前状态分别统计数量。',
    deliveryCycle: DELIVERY_CYCLE_FORMULA,
} as const;

function normalizeDiagnosisMarkdown(text: string) {
    return text
        .split(/\r?\n/)
        .map((line) => {
            const match = line.trim().match(/^\*\*([^*]+)\*\*$/);
            return match ? `### ${match[1].trim()}` : line;
        })
        .join('\n');
}

function getInitialMetricsSpaceId(spaceIdFromUrl?: string) {
    return normalizeMetricsSpaceId(spaceIdFromUrl);
}

function MetricLoadingBoundary({ loading, label, quiet = false, skeleton, children }: { loading: boolean; label: string; quiet?: boolean; skeleton?: ReactNode; children: ReactNode }) {
    // quiet：不弹出加载遮罩；有骨架时加载中先显示骨架，否则淡化内容，避免把「暂无数据」误读为最终结果。
    if (quiet) {
        if (loading && skeleton) return <div role="status" aria-busy="true" aria-label={label}>{skeleton}</div>;
        return <div className={`transition-opacity duration-200 ${loading ? 'opacity-50' : ''}`} aria-busy={loading || undefined} aria-label={loading ? label : undefined}>{children}</div>;
    }
    return <div className="relative">
        {children}
        {loading && <div className="absolute inset-0 z-10 flex items-start justify-center rounded-[12px] bg-[color-mix(in_srgb,var(--app-surface)_72%,transparent)] pt-20 backdrop-blur-[1px]" role="status" aria-label={label} aria-busy="true">
            <div className="flex items-center gap-3 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] px-5 py-4 text-[14px] font-medium text-[var(--app-text)] shadow-lg">
                <Loading size={24} label={label} />
                <span>{label}…</span>
            </div>
        </div>}
    </div>;
}


// ─── Tone tokens ───────────────────────────────────────────────────────────────

type Tone = 'accent' | 'success' | 'warning' | 'danger' | 'info' | 'muted';

const TONE: Record<Tone, { fg: string; soft: string }> = {
    accent: { fg: 'var(--app-accent)', soft: 'var(--app-accent-soft)' },
    success: { fg: 'var(--app-success)', soft: 'var(--app-success-soft)' },
    warning: { fg: 'var(--app-warning)', soft: 'var(--app-warning-soft)' },
    danger: { fg: 'var(--app-danger)', soft: 'var(--app-danger-soft)' },
    info: { fg: 'var(--app-info)', soft: 'rgba(96,165,250,0.14)' },
    muted: { fg: 'var(--app-text-muted)', soft: 'var(--app-neutral-soft)' },
};

function formatPct(value: number, digits = 1): string {
    if (!Number.isFinite(value)) return '0%';
    return `${(value * 100).toFixed(digits)}%`;
}

function formatCount(value?: number | null): string {
    return `${value ?? 0}`;
}

function formatRatio(numerator?: number | null, denominator?: number | null): string {
    if (!denominator || denominator <= 0) return '0%';
    return formatPct((numerator ?? 0) / denominator, 0);
}

function clamp01(value: number): number {
    if (!Number.isFinite(value)) return 0;
    return Math.min(1, Math.max(0, value));
}

// ─── Primitives ──────────────────────────────────────────────────────────────

function DeliveryCycleKpiIcon() {
    return (
        <svg aria-hidden="true" viewBox="0 0 20 20" fill="none" className="size-6">
            <path d="M18.2002 10C18.2 5.47144 14.5286 1.80078 10 1.80078C5.47157 1.80099 1.80099 5.47157 1.80078 10C1.80078 14.5286 5.47144 18.2 10 18.2002C14.5287 18.2002 18.2002 14.5287 18.2002 10ZM20 10C20 15.5228 15.5228 20 10 20C4.47733 19.9998 0 15.5227 0 10C0.000211301 4.47746 4.47746 0.000211297 10 0C15.5227 0 19.9998 4.47733 20 10Z" fill="currentColor" />
            <path d="M10.9004 5.75V10.4375L14.0078 12.0049L13.1973 13.6123L9.59473 11.7959C9.29133 11.6429 9.09961 11.332 9.09961 10.9922V5.75H10.9004Z" fill="currentColor" />
        </svg>
    );
}




function SectionCard({
    title,
    desc,
    extra,
    formula,
    children,
    className = '',
}: {
    icon?: ReactNode;
    title: string;
    desc?: string;
    extra?: ReactNode;
    formula?: string;
    children: ReactNode;
    className?: string;
}) {
    return (
        <MetricsCard
            className={`metrics-section-card ${className}`}
            title={<>{title}{formula && <FormulaHint formula={formula} />}</>}
            desc={desc}
            extra={extra}
        >
            <div>{children}</div>
        </MetricsCard>
    );
}




function DiagnosisEmptyState({
    text = '暂无诊断结果',
    className = 'px-12 py-12',
}: {
    text?: string;
    className?: string;
}) {
    return <EmptyState label={text} className={className} />;
}

function BusinessDeliveryBarChart({
    rows,
    averageDays,
    onSelect,
}: {
    rows: BusinessDeliveryChartRow[];
    averageDays: number | null;
    onSelect: (row: BusinessDeliveryChartRow) => void;
}) {
    if (rows.length === 0) {
        return <DiagnosisEmptyState text="暂无业务线度量数据" className="px-12 py-10" />;
    }
    if (!rows.some((row) => row.hasData)) {
        return <DiagnosisEmptyState text="当前范围暂无可归属到业务线的有效交付样本" className="px-12 py-10" />;
    }

    const chartRows = rows.map((row) => ({
        ...row,
        valueLabel: row.hasData
            ? `${row.avgDeliveryDays.toFixed(2)} 天 · ${row.sampleCount} 样本`
            : '暂无有效样本',
    }));
    const chartHeight = Math.max(360, chartRows.length * 46);

    return (
        <div className="overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-border-strong,var(--app-border))]">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-solid border-[var(--color-line-divider-subtle,var(--app-border))] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-4 py-3 text-[11px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                <span>按平均交付周期从高到低排列，覆盖全部一级业务线</span>
                <span>{averageDays == null ? '绿色：有有效样本' : `橙色 > 平台平均 ${averageDays.toFixed(2)} 天 · 绿色 ≤ 平台平均`}</span>
            </div>
            <div className="max-h-[680px] overflow-y-auto px-3 py-2">
                <div style={{ height: chartHeight }}>
                    <ResponsiveContainer width="100%" height="100%">
                        <BarChart data={chartRows} layout="vertical" margin={{ top: 10, right: 170, bottom: 10, left: 12 }}>
                            <CartesianGrid horizontal={false} stroke="var(--color-line-divider-subtle,var(--app-border))" strokeOpacity={0.55} />
                            <XAxis
                                type="number"
                                axisLine={false}
                                tickLine={false}
                                tick={{ fontSize: 11, fill: 'var(--color-text-text-tertiary,var(--app-text-muted))' }}
                                tickFormatter={(value) => `${Number(value).toFixed(0)} 天`}
                            />
                            <YAxis
                                type="category"
                                dataKey="businessName"
                                width={148}
                                axisLine={false}
                                tickLine={false}
                                tick={{ fontSize: 12, fill: 'var(--color-text-text-primary,var(--app-text))' }}
                            />
                            <RechartsTooltip
                                cursor={{ fill: 'var(--color-bg-secondary,var(--app-surface-alt))' }}
                                content={({ active, payload }) => {
                                    if (!active || !payload?.length) return null;
                                    const row = payload[0]?.payload as BusinessDeliveryChartRow | undefined;
                                    if (!row) return null;
                                    return (
                                        <div className="rounded-[8px] border border-solid border-[var(--color-line-border-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-3 py-2 text-[12px] shadow-sm">
                                            <div className="font-semibold text-[var(--color-text-text-primary,var(--app-text))]">{row.businessName}</div>
                                            <div className="mt-1 text-[var(--color-text-text-secondary,var(--app-text-muted))]">平均周期：{row.hasData ? `${row.avgDeliveryDays.toFixed(2)} 天` : '暂无有效样本'}</div>
                                            <div className="text-[var(--color-text-text-secondary,var(--app-text-muted))]">有效样本：{row.sampleCount} · 排除：{row.excludedCount}</div>
                                            {row.hasData ? <div className="mt-1 text-[var(--app-accent)]">点击查看样本明细</div> : null}
                                        </div>
                                    );
                                }}
                            />
                            <Bar
                                dataKey="avgDeliveryDays"
                                maxBarSize={18}
                                radius={[0, 4, 4, 0]}
                                onClick={(_, index) => {
                                    const row = rows[index];
                                    if (row?.hasData) onSelect(row);
                                }}
                            >
                                {chartRows.map((row) => (
                                    <Cell
                                        key={row.businessId || row.businessName}
                                        cursor={row.hasData ? 'pointer' : 'default'}
                                        fill={getBusinessDeliveryBarTone(row, averageDays) === 'muted'
                                            ? 'var(--color-cmpt-slider-inactive-line,var(--app-border))'
                                            : getBusinessDeliveryBarTone(row, averageDays) === 'warning'
                                              ? 'var(--app-warning)'
                                              : 'var(--app-success)'}
                                    />
                                ))}
                                <LabelList
                                    dataKey="valueLabel"
                                    position="right"
                                    fill="var(--color-text-text-secondary,var(--app-text-muted))"
                                    fontSize={11}
                                />
                            </Bar>
                        </BarChart>
                    </ResponsiveContainer>
                </div>
            </div>
        </div>
    );
}

/** SVG 环形进度表：用于成功率/失败率/取消率等占比指标。 */
function RingGauge({
    value,
    color,
    size = 100,
    stroke = 5.357,
    children,
}: {
    value: number;
    color: string;
    size?: number;
    stroke?: number;
    children: ReactNode;
}) {
    const r = (size - stroke) / 2;
    const circ = 2 * Math.PI * r;
    const dash = circ * clamp01(value);
    return (
        <div className="relative" style={{ width: size, height: size }}>
            <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="-rotate-90">
                <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--color-cmpt-slider-inactive-line,var(--app-border))" strokeWidth={stroke} />
                <circle
                    cx={size / 2}
                    cy={size / 2}
                    r={r}
                    fill="none"
                    stroke={color}
                    strokeWidth={stroke}
                    strokeLinecap="round"
                    strokeDasharray={`${dash} ${circ - dash}`}
                    style={{ transition: 'stroke-dasharray 0.5s ease' }}
                />
            </svg>
            <div className="absolute inset-0 flex flex-col items-center justify-center">{children}</div>
        </div>
    );
}

interface DonutSlice {
    name: string;
    value: number;
    color: string;
}

/** SVG 环形分布图：用于 Agent 任务状态占比。 */
function StatusDonut({ slices, size = 152, stroke = 20 }: { slices: DonutSlice[]; size?: number; stroke?: number }) {
    const total = slices.reduce((sum, s) => sum + s.value, 0);
    const r = (size - stroke) / 2;
    const circ = 2 * Math.PI * r;
    let offset = 0;
    return (
        <div className="flex flex-wrap items-center justify-center gap-5">
            <div className="relative shrink-0" style={{ width: size, height: size }}>
                <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="-rotate-90">
                    <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--app-border)" strokeWidth={stroke} />
                    {total > 0 &&
                        slices.map((s) => {
                            const frac = s.value / total;
                            const dash = circ * frac;
                            const el = (
                                <circle
                                    key={s.name}
                                    cx={size / 2}
                                    cy={size / 2}
                                    r={r}
                                    fill="none"
                                    stroke={s.color}
                                    strokeWidth={stroke}
                                    strokeDasharray={`${dash} ${circ - dash}`}
                                    strokeDashoffset={-offset}
                                />
                            );
                            offset += dash;
                            return el;
                        })}
                </svg>
                <div className="absolute inset-0 flex flex-col items-center justify-center">
                    <span className="text-[26px] font-bold leading-none text-[var(--app-text)]">{total}</span>
                    <span className="mt-1 text-[11px] text-[var(--app-text-muted)]">任务总数</span>
                </div>
            </div>
            <div className="flex min-w-[132px] flex-col gap-2">
                {slices.map((s) => (
                    <div key={s.name} className="flex items-center gap-2 text-[12px]">
                        <span className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ background: s.color }} />
                        <span className="flex-1 text-[var(--app-text-secondary)]">{s.name}</span>
                        <span className="font-semibold tabular-nums text-[var(--app-text)]">{s.value}</span>
                        <span className="w-10 text-right tabular-nums text-[var(--app-text-muted)]">
                            {total > 0 ? formatPct(s.value / total, 0) : '0%'}
                        </span>
                    </div>
                ))}
            </div>
        </div>
    );
}

function dwellWidth(value: number, max: number): number {
    if (!Number.isFinite(value) || value <= 0 || max <= 0) return 0;
    return Math.max(2, (value / max) * 100);
}

function NodeDwellFlow({ rows, onDrilldown }: { rows: NodeDwellMetric[]; onDrilldown: (row: NodeDwellMetric, scope: NodeDwellDetailScope) => void }) {
    const max = rows.reduce((m, r) => Math.max(m, r.avgHours), 0);
    const bottleneck = rows.reduce<NodeDwellMetric | null>((current, row) => {
        if (!current || row.avgHours > current.avgHours) return row;
        return current;
    }, null);

    return (
        <div className="overflow-hidden rounded-md border border-solid border-[var(--app-border)]">
            <div className="flex flex-wrap items-center justify-between gap-3 border-b [border-bottom-style:solid] [border-bottom-color:var(--app-border)] bg-[var(--app-surface-alt)] px-4 py-3">
                <div className="min-w-0">
                    <div className="text-[11px] font-medium text-[var(--app-text-muted)]">主要瓶颈</div>
                    <div className="mt-1 flex min-w-0 items-baseline gap-2">
                        <span className="truncate text-[15px] font-bold text-[var(--app-text)]">{bottleneck?.title ?? '暂无节点'}</span>
                        {bottleneck && (
                            <span className="shrink-0 text-[18px] font-bold tabular-nums text-[var(--app-warning)]">
                                {formatDwellDays(bottleneck.avgSeconds)}
                            </span>
                        )}
                    </div>
                </div>
                <div className="text-right">
                    <div className="text-[11px] font-medium text-[var(--app-text-muted)]">有数据节点</div>
                    <div className="mt-1 text-[16px] font-bold tabular-nums text-[var(--app-text)]">{rows.length}/7</div>
                </div>
            </div>
            <div className="divide-y divide-[var(--app-border)]">
                {rows.map((row, index) => {
                    const isBottleneck = bottleneck?.nodeCode === row.nodeCode;
                    return (
                        <div
                            key={row.nodeCode}
                            className="px-4 py-3 transition-colors hover:bg-[var(--app-surface-alt)]"
                        >
                            <div className="flex items-start justify-between gap-4">
                                <div className="flex min-w-0 items-center gap-2.5">
                                    <span className="w-5 shrink-0 text-[11px] font-semibold tabular-nums text-[var(--app-text-muted)]">
                                        {String(index + 1).padStart(2, '0')}
                                    </span>
                                    <div className="min-w-0">
                                        <div className="flex items-center gap-1.5">
                                            <span className="truncate text-[13px] font-semibold text-[var(--app-text)]" title={row.title || row.nodeCode}>
                                                {row.title || row.nodeCode}
                                            </span>
                                            {isBottleneck && (
                                                <span className="shrink-0 rounded px-1.5 py-0.5 text-[10px] font-semibold" style={{ background: TONE.warning.soft, color: TONE.warning.fg }}>
                                                    瓶颈
                                                </span>
                                            )}
                                        </div>
                                        <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px]">
                                            <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[var(--color-text-text-brand,#0068ff)] hover:underline" onClick={() => onDrilldown(row, 'all')}>范围 {row.scopeCount}</button>
                                            <span className="text-[var(--app-border)]">·</span>
                                            <button type="button" className="cursor-pointer border-0 bg-transparent p-0 font-medium text-[var(--color-text-text-success,var(--app-success))] hover:underline" onClick={() => onDrilldown(row, 'included')}>符合 {row.count}</button>
                                            <span className="text-[var(--app-border)]">·</span>
                                            <button type="button" className="cursor-pointer border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:underline disabled:cursor-default disabled:no-underline" disabled={row.excludedCount === 0} onClick={() => onDrilldown(row, 'excluded')}>不符合 {row.excludedCount}</button>
                                        </div>
                                    </div>
                                </div>
                                <div className="shrink-0 text-right tabular-nums">
                                    <div className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1 text-[12px]">
                                        <span className="font-bold" style={{ color: isBottleneck ? TONE.warning.fg : 'var(--app-text)' }}>
                                            总耗时 {formatDwellDays(row.avgSeconds)}
                                        </span>
                                        <span style={{ color: TONE.warning.fg }}>等待 {formatDwellDays(row.avgWaitingSeconds)}</span>
                                        <span className="text-[var(--app-accent)]">执行 {formatDwellDays(row.avgExecutionSeconds)}</span>
                                    </div>
                                </div>
                            </div>
                            <div className="mt-2 ml-[30px] min-w-0 space-y-1.5">
                                <div className="h-2 overflow-hidden rounded-sm bg-[var(--app-border)]">
                                    <div
                                        className="flex h-full overflow-hidden rounded-sm transition-[width] duration-300"
                                        style={{ width: `${dwellWidth(row.avgHours, max)}%` }}
                                        title={`总耗时 ${formatDwellDays(row.avgSeconds)}；实际执行 ${formatDwellDays(row.avgExecutionSeconds)}；等待 ${formatDwellDays(row.avgWaitingSeconds)}`}
                                    >
                                        <div
                                            className="h-full"
                                            style={{
                                                width: `${row.avgHours > 0 ? (row.avgWaitingHours / row.avgHours) * 100 : 0}%`,
                                                background: TONE.warning.fg,
                                            }}
                                        />
                                        <div
                                            className="h-full bg-[var(--app-accent)]"
                                            style={{ width: `${row.avgHours > 0 ? (row.avgExecutionHours / row.avgHours) * 100 : 0}%` }}
                                        />
                                    </div>
                                </div>
                            </div>
                        </div>
                    );
                })}
            </div>
        </div>
    );
}

const PRIORITY_COLORS: Record<string, string> = {
    P0: 'var(--tag-priority-p0-fg,#cc1808)',
    P1: 'var(--tag-priority-p1-fg,#cc8710)',
    P2: 'var(--tag-priority-p2-fg,#217cd7)',
    P3: 'var(--tag-priority-p3-fg,#666)',
    P4: 'var(--app-text-muted,#84888c)',
    未设置: 'var(--app-text-muted,#84888c)',
};

const COMPLEXITY_COLORS: Record<string, string> = {
    L1: 'var(--tag-status-success-fg,#14866d)',
    L2: 'var(--tag-priority-p2-fg,#217cd7)',
    L3: 'var(--tag-priority-p1-fg,#cc8710)',
    L4: 'var(--tag-priority-p0-fg,#cc1808)',
};

const COMPLEXITY_DESCRIPTIONS: Record<string, string> = {
    L1: '配置/文案/参数级',
    L2: '功能/规则级',
    L3: '跨端/跨系统级',
    L4: '建站/专项级',
};

function DeliverySegmentChart({
    rows,
    colors,
    labelDescriptions,
    onSelect,
}: {
    rows: DeliveryCycleSegmentMetric[];
    colors: Record<string, string>;
    labelDescriptions?: Record<string, string>;
    onSelect?: (row: DeliveryCycleSegmentMetric) => void;
}) {
    const maxDays = rows.reduce((max, row) => Math.max(max, row.avgDays), 0);
    return (
        <div className="overflow-hidden rounded-[12px] border-[0.5px] border-solid border-[var(--color-line-border-strong,#dfe0e2)]">
            <div className="divide-y divide-[var(--color-line-border-subtle,#f2f3f4)]">
                {rows.map((row) => {
                    const color = colors[row.segment] ?? 'var(--app-text-muted,#84888c)';
                    const width = maxDays > 0 ? Math.max(2, Math.min(100, row.avgDays / maxDays * 100)) : 0;
                    return (
                        <div
                            key={row.segment}
                            className={`grid items-center gap-4 px-5 py-4 hover:bg-[var(--color-bg-secondary,#fafafa)] ${labelDescriptions ? 'grid-cols-[220px_minmax(0,1fr)_104px]' : 'grid-cols-[88px_minmax(0,1fr)_104px]'}`}
                        >
                            <div className="min-w-0">
                                <div className="flex min-w-0 items-baseline gap-2 leading-[1.3]">
                                    <span className="shrink-0 text-[15px] font-semibold" style={{ color }}>{row.label}</span>
                                    {labelDescriptions?.[row.segment] ? (
                                        <span className="truncate text-[12px] text-[var(--color-text-text-secondary,#84888c)]" title={labelDescriptions[row.segment]}>
                                            {labelDescriptions[row.segment]}
                                        </span>
                                    ) : null}
                                </div>
                                {onSelect ? (
                                    <Button
                                        type="text"
                                        size="xxs"
                                        disabled={row.count <= 0}
                                        className="mt-1 !h-auto !min-w-0 !px-0 !py-0 text-[11px] text-[var(--color-text-text-secondary,#84888c)]"
                                        onClick={() => onSelect(row)}
                                    >
                                        {row.count} 个样本
                                    </Button>
                                ) : (
                                    <div className="mt-1 text-[11px] text-[var(--color-text-text-secondary,#84888c)]">{row.count} 个样本</div>
                                )}
                            </div>
                            <div className="h-2 overflow-hidden rounded-[999px] bg-[var(--color-cmpt-slider-inactive-line,#dfe0e2)]">
                                <div
                                    className="h-full rounded-[999px] transition-[width] duration-300"
                                    style={{ width: `${width}%`, background: color }}
                                />
                            </div>
                            <div className="text-right text-[16px] font-semibold tabular-nums text-[var(--color-text-text-primary,#070808)]">
                                {formatDays(row.avgDays)}
                            </div>
                        </div>
                    );
                })}
            </div>
        </div>
    );
}

// ─── Executive KPI strip ───────────────────────────────────────────────────────


// ─── Rate gauge card ─────────────────────────────────────────────────────────

function RateGaugeCard({
    title,
    formula,
    value,
    tone,
    caption,
}: {
    title: string;
    formula: string;
    value: number | null;
    tone: Tone;
    caption: string;
}) {
    const t = TONE[tone];
    return (
        <div className="flex min-h-full flex-col items-center rounded-[12px] border border-solid border-[var(--color-line-border-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] pb-6">
            <div className="flex h-12 w-full items-center gap-1 rounded-t-[12px] border-b [border-bottom-style:solid] border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-4">
                <span className="text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{title}</span>
                <FormulaHint formula={formula} />
            </div>
            <div className="flex min-h-[152px] w-full flex-1 flex-col items-center justify-center pt-5">
                {value == null ? (
                    <EmptyState label="暂无可计算数据" className="px-6 py-2" />
                ) : (
                    <RingGauge value={value} color={t.fg}>
                        <span className="text-[28.57px] font-semibold leading-[1.3] tabular-nums text-[var(--color-text-text-primary,var(--app-text))]">{formatPct(value, 2)}</span>
                    </RingGauge>
                )}
                <div className="mt-4 text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">{caption}</div>
            </div>
        </div>
    );
}

function AgentTaskStatusCard({ children }: { children: ReactNode }) {
    return (
        <div className="flex min-h-full flex-col items-center rounded-[12px] border border-solid border-[var(--color-line-border-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] pb-6">
            <div className="flex h-12 w-full items-center gap-1 rounded-t-[12px] border-b [border-bottom-style:solid] border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-4">
                <span className="text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">任务状态分布</span>
                <FormulaHint formula={METRIC_FORMULAS.taskStatus} />
            </div>
            <div className="flex min-h-[152px] w-full flex-1 items-center justify-center pt-5">{children}</div>
        </div>
    );
}




function meegleSegmentName(segment: string): string {
    if (segment === 'complex') return '复杂';
    if (segment === 'simple') return '快速';
    return '总体';
}

function formatDateTime(value?: string): string {
    if (!value) return '-';
    const d = dayjs(value);
    return d.isValid() ? d.format('YYYY-MM-DD HH:mm') : value;
}

function formatOptionalDays(value?: number | null): string {
    if (value == null || !Number.isFinite(value)) return '-';
    return `${value.toFixed(2)} 天`;
}

interface BenchmarkSegment {
    segment: 'overall' | DeliveryCycleSegmentMetric['segment'];
    label: string;
    count: number;
    avgDays: number | null;
}

// ─── Page ──────────────────────────────────────────────────────────────────────

export function MetricsPage() {
    const [searchParams, setSearchParams] = useSearchParams();
    const persistedFilter = hasMetricsFilterSearchState(searchParams)
        ? readMetricsFilterSearchState(searchParams)
        : (readMetricsFilterStorage() ?? readMetricsFilterSearchState(searchParams));
    const spaceIdFromUrl = persistedFilter.spaceId;

    const [spaceId, setSpaceId] = useState<string | undefined>(() => getInitialMetricsSpaceId(spaceIdFromUrl));
    const [businessId, setBusinessId] = useState<string | undefined>(() => persistedFilter.businessId);
    const [requirementStatus, setRequirementStatus] = useState<RequirementStatusScope>(() => persistedFilter.requirementStatus);
    const [range, setRange] = useState<[Date | null, Date | null] | null>(() => {
        const cachedFrom = persistedFilter.from ? dayjs(persistedFilter.from) : null;
        const cachedTo = persistedFilter.to ? dayjs(persistedFilter.to) : null;
        if (cachedFrom?.isValid() || cachedTo?.isValid()) {
            return [cachedFrom?.isValid() ? cachedFrom.toDate() : null, cachedTo?.isValid() ? cachedTo.toDate() : null];
        }
        const now = dayjs();
        return [now.startOf('month').toDate(), now.endOf('month').toDate()];
    });
    const [nodeDwellMetricMode, setNodeDwellMetricMode] = useState<NodeDwellMetricMode>('latest');
    const [outlierRules, setOutlierRules] = useState(() => getDeliveryOutlierConfig(persistedFilter));
    const [excludeDeliveryOutliers, setExcludeDeliveryOutliers] = useState(() => persistedFilter.excludeDeliveryOutliers);
    const [drilldownTarget, setDrilldownTarget] = useState<DeliveryDrilldownTarget | null>(null);
    const [qualityReviewDrilldownTarget, setQualityReviewDrilldownTarget] = useState<QualityReviewDrilldownTarget | null>(null);
    const [aiDiagnosis, setAiDiagnosis] = useState<MetricsDiagnosisResponse | null>(null);
    const [isAiDiagnosing, setIsAiDiagnosing] = useState(false);
    const [isExportingDetails, setIsExportingDetails] = useState(false);
    const [businessDeliveryPage, setBusinessDeliveryPage] = useState(1);
    const [businessDeliveryViewMode, setBusinessDeliveryViewMode] = useState<'table' | 'chart'>('table');
    const [businessDeliverySorting, setBusinessDeliverySorting] = useState<SortingState>([{ id: 'diagnosis', desc: true }]);
    const [expandedBusinessIds, setExpandedBusinessIds] = useState<string[]>([]);
    const [aiDiagnosisError, setAiDiagnosisError] = useState<string | null>(null);

    useEffect(() => {
        if (!spaceIdFromUrl) return;
        const nextSpaceId = normalizeMetricsSpaceId(spaceIdFromUrl);
        setSpaceId(nextSpaceId);
        saveSelectedProjectSpaceId(nextSpaceId ?? '');
    }, [spaceIdFromUrl]);

    const filter = useMemo<MetricsFilter>(() => {
        const f: MetricsFilter = { ...outlierRules };
        if (spaceId) f.spaceId = spaceId;
        if (businessId) f.businessId = businessId;
        f.requirementStatus = requirementStatus;
        f.excludeDeliveryOutliers = excludeDeliveryOutliers;
        if (range?.[0]) f.from = dayjs(range[0]).format('YYYY-MM-DD');
        if (range?.[1]) f.to = dayjs(range[1]).format('YYYY-MM-DD');
        return f;
    }, [spaceId, businessId, requirementStatus, excludeDeliveryOutliers, outlierRules, range]);

    useEffect(() => {
        const nextParams = writeMetricsFilterSearchState(searchParams, {
            spaceId: filter.spaceId,
            businessId: filter.businessId,
            requirementStatus: requirementStatus,
            excludeDeliveryOutliers,
            ...outlierRules,
            from: filter.from,
            to: filter.to,
        });
        writeMetricsFilterStorage({
            spaceId: filter.spaceId,
            businessId: filter.businessId,
            requirementStatus,
            excludeDeliveryOutliers,
            ...outlierRules,
            from: filter.from,
            to: filter.to,
        });
        if (nextParams.toString() === searchParams.toString()) return;
        setSearchParams(nextParams, { replace: true });
    }, [outlierRules, excludeDeliveryOutliers, filter.businessId, filter.from, filter.spaceId, filter.to, requirementStatus, searchParams, setSearchParams]);

    const throughputDetailsFilter = {
        projectId: filter.projectId, spaceId: filter.spaceId, businessId: drilldownTarget?.businessId ?? filter.businessId,
        from: filter.from, to: filter.to,
    };
    const { page: drilldownPage, setPage: setDrilldownPage, syncTotal: syncDrilldownTotal } = useMetricsDrilldownPagination(
        JSON.stringify([drilldownTarget, drilldownTarget?.source === 'throughput' ? throughputDetailsFilter : filter]), DRILLDOWN_PAGE_SIZE,
    );
    const summaryQuery = useMetricsOverviewSummaryQuery(filter);
    const platformUsageQuery = usePlatformUsageQuery(filter);
    const overviewQuery = useMetricsOverviewQuery(filter, { enabled: Boolean(summaryQuery.data) });
    const data = overviewQuery.data ?? summaryQuery.data;
    const isLoading = !data && (overviewQuery.isLoading || summaryQuery.isLoading);
    const isOverviewLoading = Boolean(summaryQuery.data) && !overviewQuery.data && overviewQuery.isFetching;
    const isError = !data && overviewQuery.isError && summaryQuery.isError;
    const error = overviewQuery.error ?? summaryQuery.error;
    const {
        data: businessDelivery,
        isFetching: isBusinessDeliveryFetching,
    } = useBusinessDeliveryQuery(filter, { enabled: Boolean(overviewQuery.data) });
    useEffect(() => {
        setBusinessDeliveryPage(1);
        setExpandedBusinessIds([]);
    }, [businessDelivery?.items]);
    const {
        data: meegleBaseline,
        isLoading: isMeegleLoading,
        isError: isMeegleError,
    } = useMeegleBaselineQuery('month', {
        from: filter.from,
        to: filter.to,
        excludeDeliveryOutliers: filter.excludeDeliveryOutliers,
    });
    const {
        data: meegleDetails,
        isFetching: isMeegleDetailsFetching,
    } = useMeegleBaselineDetailsQuery(
        drilldownTarget?.source === 'meegle' ? drilldownTarget.segment : '总体',
        {
            from: filter.from,
            to: filter.to,
            excludeDeliveryOutliers: filter.excludeDeliveryOutliers,
        },
        { enabled: drilldownTarget?.source === 'meegle' },
    );
    const {
        data: codriveDetails,
        isFetching: isCodriveDetailsFetching,
        isError: isCodriveDetailsError,
        refetch: refetchCodriveDetails,
    } = useDeliveryCycleDetailsQuery(
        drilldownTarget?.source === 'codrive' ? drilldownTarget.segment : 'all',
        { ...outlierRules, trendPeriod: drilldownTarget?.trendPeriod, trendBucket: drilldownTarget?.trendBucket, spaceId: filter.spaceId, businessId: drilldownTarget?.source === 'codrive' ? (drilldownTarget.businessId ?? filter.businessId) : filter.businessId, requirementStatus: filter.requirementStatus, excludeDeliveryOutliers: filter.excludeDeliveryOutliers, from: filter.from, to: filter.to },
        { enabled: drilldownTarget?.source === 'codrive', retry: false },
        { limit: DRILLDOWN_PAGE_SIZE, offset: (drilldownPage - 1) * DRILLDOWN_PAGE_SIZE },
    );
    const {
        data: throughputDetails,
        isFetching: isThroughputDetailsFetching,
        isError: isThroughputDetailsError,
        refetch: refetchThroughputDetails,
    } = usePlatformUsageDetailsQuery(
        drilldownTarget?.throughputMetric ?? 'created',
        throughputDetailsFilter,
        { enabled: drilldownTarget?.source === 'throughput', retry: false },
        { limit: DRILLDOWN_PAGE_SIZE, offset: (drilldownPage - 1) * DRILLDOWN_PAGE_SIZE },
    );
    const {
        data: businessDetails,
        isFetching: isBusinessDetailsFetching,
    } = useBusinessDeliveryDetailsQuery(
        drilldownTarget?.businessScope ?? 'all',
        { spaceId: filter.spaceId, businessId: drilldownTarget?.businessId },
        { enabled: drilldownTarget?.source === 'business' && Boolean(drilldownTarget.businessId) },
        { limit: DRILLDOWN_PAGE_SIZE, offset: (drilldownPage - 1) * DRILLDOWN_PAGE_SIZE },
    );
    const {
        data: excludedDetails,
        isFetching: isExcludedDetailsFetching,
    } = useDeliveryCycleExclusionsQuery(
        { ...outlierRules, spaceId: filter.spaceId, businessId: drilldownTarget?.source === 'excluded' ? (drilldownTarget.businessId ?? filter.businessId) : filter.businessId, requirementStatus: filter.requirementStatus, excludeDeliveryOutliers: filter.excludeDeliveryOutliers, from: filter.from, to: filter.to },
        { enabled: drilldownTarget?.source === 'excluded' },
        { limit: DRILLDOWN_PAGE_SIZE, offset: (drilldownPage - 1) * DRILLDOWN_PAGE_SIZE },
    );
    const {
        data: nodeDetails,
        isFetching: isNodeDetailsFetching,
    } = useNodeDwellDetailsQuery(
        drilldownTarget?.nodeCode ?? '',
        drilldownTarget?.nodeScope ?? 'included',
        drilldownTarget?.nodeMode ?? 'latest',
        { ...outlierRules, spaceId: filter.spaceId, businessId: filter.businessId, requirementStatus: filter.requirementStatus, excludeDeliveryOutliers: filter.excludeDeliveryOutliers, from: filter.from, to: filter.to },
        { enabled: drilldownTarget?.source === 'node' && Boolean(drilldownTarget.nodeCode) },
        { limit: DRILLDOWN_PAGE_SIZE, offset: (drilldownPage - 1) * DRILLDOWN_PAGE_SIZE },
    );

    const { data: spacesData } = useSpacesQuery();
    const { data: businessesData } = useParentBusinessesQuery(
        spaceId ? { spaceId, status: 'ACTIVE' } : undefined,
        { enabled: !!spaceId },
    );

    const agentTaskRates = getAgentTaskRateBreakdown(data?.agentTaskSuccess);
    const nodeDwellRows = nodeDwellMetricMode === 'latest'
        ? (data?.nodeDwell ?? [])
        : (data?.nodeDwellLegacy ?? []);
    const qualityReviewCards = data?.qualityReview ? buildQualityReviewMetricCards(data.qualityReview) : [];

    const spaceOptions = filterMetricsSpaceOptions(spacesData?.list ?? [])
        .map((s) => ({ label: s.name, value: s.id }));
    const businessOptions = (businessesData?.list ?? []).map((b) => ({ label: b.name, value: b.id }));

    const onSpaceChange = (value: string | null) => {
        const nextSpaceId = normalizeMetricsSpaceId(value);
        setSpaceId(nextSpaceId);
        saveSelectedProjectSpaceId(nextSpaceId ?? '');
        setBusinessId(undefined);
        setAiDiagnosis(null);
    };

    const runAiDiagnosis = async () => {
        if (!data || isAiDiagnosing) return;
        setIsAiDiagnosing(true);
        setAiDiagnosisError(null);
        setAiDiagnosis(null);
        try {
            const resp = await streamMetricsDiagnosis(
                {
                    filter,
                    overview: data,
                    meegleBaseline,
                    extra: {
                        benchmarkCopy,
                    },
                },
                setAiDiagnosis,
            );
            setAiDiagnosis(resp);
        } catch (err) {
            setAiDiagnosisError(err instanceof Error ? err.message : 'AI 诊断失败');
        } finally {
            setIsAiDiagnosing(false);
        }
    };

    const statusSlices = useMemo<DonutSlice[]>(() => {
        const t = data?.agentTaskSuccess;
        return [
            { name: '成功', value: t?.success ?? 0, color: 'var(--app-success)' },
            { name: '失败', value: t?.failed ?? 0, color: 'var(--app-danger)' },
            { name: '取消', value: t?.cancelled ?? 0, color: 'var(--app-text-muted)' },
            { name: '运行中', value: t?.running ?? 0, color: 'var(--app-info)' },
            { name: '待处理', value: t?.pending ?? 0, color: 'var(--app-warning)' },
            { name: '其他', value: t?.other ?? 0, color: 'var(--app-text-subtle,var(--app-text-muted))' },
        ].filter((s) => s.value > 0);
    }, [data?.agentTaskSuccess]);

    const deliverySegments = useMemo(() => {
        const rows = data?.deliveryCycleSegments ?? [];
        return [...rows].sort((a, b) => {
            const ai = SEGMENT_ORDER.indexOf(a.segment);
            const bi = SEGMENT_ORDER.indexOf(b.segment);
            return (ai === -1 ? 99 : ai) - (bi === -1 ? 99 : bi);
        });
    }, [data?.deliveryCycleSegments]);

    const meegleBySegment = useMemo(() => {
        const map = new Map<string, MeegleTypeDist>();
        for (const item of meegleBaseline?.items ?? []) map.set(item.segment, item);
        return map;
    }, [meegleBaseline?.items]);
    const benchmarkSegments = useMemo(() => {
        const overall: BenchmarkSegment = {
            segment: 'overall',
            label: '整体需求',
            count: data?.deliveryCycle.count ?? 0,
            avgDays: data && data.deliveryCycle.count > 0 ? data.deliveryCycle.avgDays : null,
        };
        return [overall];
    }, [data]);
    const hasBenchmarkData = useMemo(
        () =>
            benchmarkSegments.some((seg) => {
                const meegle = meegleBySegment.get(meegleSegmentName(seg.segment));
                return seg.count > 0 || (Boolean(meegleBaseline?.configured) && !isMeegleError && (meegle?.count ?? 0) > 0);
            }),
        [benchmarkSegments, isMeegleError, meegleBaseline?.configured, meegleBySegment],
    );

    const benchmarkCopy = useMemo(() => buildBenchmarkCopy(deliverySegments, meegleBySegment), [deliverySegments, meegleBySegment]);
    const deliveryResults = useMemo(() => buildDeliveryResultCards(data?.deliveryCycle, outlierRules), [data?.deliveryCycle, outlierRules]);
    const roleDeliverySegments = useMemo(() => {
        const map = new Map((data?.deliveryCycleRoleSegments ?? []).map((item) => [item.segment, item]));
        const meegleMap = new Map((meegleBaseline?.role_items ?? []).map((item) => [item.segment, item]));
        return [
            {
                segment: 'single_dev_role',
                label: '单一研发角色',
                desc: '负责人覆盖不超过 1 类研发角色',
                item: map.get('single_dev_role') ?? null,
                meegleItem: meegleMap.get('单一研发角色') ?? null,
                tone: 'success' as Tone,
            },
            {
                segment: 'multi_dev_role',
                label: '多研发角色',
                desc: '节点任务负责人覆盖 2 类及以上研发角色',
                item: map.get('multi_dev_role') ?? null,
                meegleItem: meegleMap.get('多研发角色') ?? null,
                tone: 'warning' as Tone,
            },
        ];
    }, [data?.deliveryCycleRoleSegments, meegleBaseline?.role_items]);
    const priorityDeliverySegments = useMemo(() => {
        const rows = data?.deliveryCyclePrioritySegments ?? [];
        return [...rows].sort((a, b) => {
            const ai = PRIORITY_ORDER.indexOf(a.segment);
            const bi = PRIORITY_ORDER.indexOf(b.segment);
            return (ai === -1 ? 99 : ai) - (bi === -1 ? 99 : bi);
        });
    }, [data?.deliveryCyclePrioritySegments]);
    const complexityDeliverySegments = useMemo(
        () => sortDeliveryComplexitySegments(data?.deliveryCycleComplexitySegments ?? []),
        [data?.deliveryCycleComplexitySegments],
    );
    const businessDeliveryColumns = useMemo<DataTableColumnDef<BusinessDeliveryMetric>[]>(() => [
        createDataTableColumn<BusinessDeliveryMetric>({
            id: '__dt_expand',
            header: () => null,
            width: 40,
            cell: ({ row }) => {
                const record = row.original;
                const expandable = record.level !== 'child' && (record.children?.length ?? 0) > 0;
                if (!expandable) return <span className="inline-block w-5" />;
                const expanded = expandedBusinessIds.includes(record.businessId);
                return (
                    <Button
                        type="text"
                        size="xxs"
                        aria-label={expanded ? `收起 ${record.businessName}` : `展开 ${record.businessName}`}
                        className="!size-6 !min-w-0 !p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:!bg-[var(--color-bg-secondary,var(--app-surface-alt))]"
                        onClick={(event) => {
                            event.stopPropagation();
                            setExpandedBusinessIds((ids) => expanded ? ids.filter((id) => id !== record.businessId) : [...ids, record.businessId]);
                        }}
                    >
                        {expanded ? '▾' : '▸'}
                    </Button>
                );
            },
            meta: {
                stopRowClick: true,
                cellClassName: '!h-[62px] !px-[8px] !py-0 align-middle',
            },
        }),
        createDataTableColumn<BusinessDeliveryMetric>({
            id: 'businessName',
            header: '业务线',
            accessorKey: 'businessName',
            width: 340,
            cell: ({ row }) => {
                const record = row.original;
                return (
                    <div className="flex min-w-0 items-center gap-3">
                        <span
                            className="inline-flex h-5 shrink-0 items-center rounded px-1.5 text-[10px]"
                            style={record.level === 'child'
                                ? { background: 'var(--app-neutral-soft)', color: 'var(--app-text-muted)' }
                                : { background: TONE.accent.soft, color: TONE.accent.fg }}
                        >
                            {record.level === 'child' ? '二级' : '一级'}
                        </span>
                        <div className="min-w-0">
                            <div className="flex min-w-0 items-center gap-2 text-[13px] text-[var(--app-text)]" title={record.businessName}><Network size={16} stroke={1.5} className="shrink-0 text-[var(--color-text-text-secondary)]" aria-hidden /><span className="truncate">{record.businessName || '-'}</span></div>
                            {record.level !== 'child' && (record.children?.length ?? 0) > 0 && (
                                <div className="mt-0.5 text-[10px] text-[var(--app-text-muted)]">包含 {record.children?.length ?? 0} 条二级业务线</div>
                            )}
                        </div>
                    </div>
                );
            },
            meta: {
                cellClassName: '!h-[62px] !px-[14px] !py-[9px] align-middle',
            },
        }),
        createDataTableColumn<BusinessDeliveryMetric>({
            id: 'progress',
            header: '需求进度',
            accessorFn: (row) => row.total > 0 ? row.completed / row.total : 0,
            width: 250,
            enableSorting: true,
            cell: ({ row }) => {
                const record = row.original;
                const ratio = record.total > 0 ? Math.min(1, record.completed / record.total) : 0;
                return (
                    <div className="max-w-[190px]">
                        <div className="flex items-baseline justify-between gap-3">
                            <div className="flex items-baseline tabular-nums">
                                <button
                                    type="button"
                                    className="cursor-pointer border-0 bg-transparent p-0 text-[14px] font-bold text-[var(--color-cmpt-button-link-text,var(--app-accent))] hover:underline"
                                    title="查看已完成需求"
                                    onClick={(event) => {
                                        event.stopPropagation();
                                        setDrilldownTarget({ source: 'business', segment: 'completed', businessScope: 'completed', title: `${record.businessName} 已完成需求`, businessId: record.businessId });
                                    }}
                                >
                                    {formatCount(record.completed)}
                                </button>
                                <span className="mx-1 text-[11px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">/</span>
                                <button
                                    type="button"
                                    className="cursor-pointer border-0 bg-transparent p-0 text-[11px] text-[var(--color-cmpt-button-link-text,var(--app-accent))] hover:underline"
                                    title="查看全部需求"
                                    onClick={(event) => {
                                        event.stopPropagation();
                                        setDrilldownTarget({ source: 'business', segment: 'all', businessScope: 'all', title: `${record.businessName} 全部需求`, businessId: record.businessId });
                                    }}
                                >
                                    {formatCount(record.total)}
                                </button>
                            </div>
                            <span className="text-[10px]" style={{ color: ratio > 0 ? TONE.success.fg : 'var(--app-text-muted)' }}>{formatPct(ratio, 0)}</span>
                        </div>
                        <div className="mt-2 h-1 overflow-hidden rounded-sm bg-[var(--app-neutral-soft)]">
                            <div className="h-full rounded-sm bg-[var(--app-success)]" style={{ width: `${ratio * 100}%` }} />
                        </div>
                        <div className="mt-1 text-[10px] text-[var(--app-text-muted)]">已完成 / 全部需求</div>
                    </div>
                );
            },
            meta: {
                cellClassName: '!h-[62px] !px-[14px] !py-[9px] align-middle',
                stopRowClick: true,
            },
        }),
        createDataTableColumn<BusinessDeliveryMetric>({
            id: 'sampleCount',
            header: '有效样本',
            accessorKey: 'sampleCount',
            width: 260,
            enableSorting: true,
            cell: ({ row }) => {
                const record = row.original;
                return (
                    <div className="flex min-w-0 items-center justify-between gap-3">
                        <Button
                            type="text"
                            size="xxs"
                            className="group !h-auto !min-w-0 !rounded !px-1 !py-0.5 text-left hover:!bg-[var(--app-accent-soft)] disabled:cursor-not-allowed disabled:hover:!bg-transparent"
                            disabled={record.sampleCount <= 0}
                            onClick={(event) => {
                                event.stopPropagation();
                                setDrilldownTarget({ source: 'codrive', segment: 'all', title: `${record.businessName} 样本需求`, businessId: record.businessId });
                            }}
                        >
                            <div className="tabular-nums">
                                <span className="text-[14px] font-bold text-[var(--app-text)] group-hover:text-[var(--app-accent)]">{formatCount(record.sampleCount)}</span>
                                <span className="ml-1 text-[10px] text-[var(--app-text-muted)]">个</span>
                            </div>
                            <div className="mt-0.5 text-[10px]" style={{ color: TONE.info.fg }}>纳入率 {formatRatio(record.sampleCount, record.completed)}</div>
                        </Button>
                        {record.excludedCount > 0 ? (
                            <Button
                                type="text"
                                size="xxs"
                                className="!h-auto !min-w-0 !shrink-0 !rounded !px-1.5 !py-1 text-[10px] hover:brightness-95"
                                style={{ background: TONE.warning.soft, color: TONE.warning.fg }}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    setDrilldownTarget({ source: 'excluded', segment: 'excluded', title: `${record.businessName} 未纳入样本`, businessId: record.businessId });
                                }}
                            >
                                <AlertTriangle size={11} stroke={2} />
                                排除 {record.excludedCount}
                            </Button>
                        ) : <span className="shrink-0 text-[10px] text-[var(--app-text-muted)]">无排除</span>}
                    </div>
                );
            },
            meta: {
                cellClassName: '!h-[62px] !px-[14px] !py-[9px] align-middle',
                stopRowClick: true,
            },
        }),
        createDataTableColumn<BusinessDeliveryMetric>({
            id: 'avgDeliveryDays',
            header: '平均交付周期',
            accessorKey: 'avgDeliveryDays',
            width: 150,
            align: 'right',
            enableSorting: true,
            cell: ({ row }) => {
                const value = row.original.avgDeliveryDays;
                if (value == null) return <span className="text-[11px] text-[var(--app-text-muted)]">暂无数据</span>;
                const tone: Tone = value > 14 ? 'danger' : value > 7 ? 'warning' : 'success';
                return (
                    <button
                        type="button"
                        className="cursor-pointer border-0 bg-transparent p-0 text-right hover:underline"
                        title="查看交付周期样本"
                        onClick={(event) => {
                            event.stopPropagation();
                            setDrilldownTarget({ source: 'codrive', segment: 'all', title: `${row.original.businessName} 交付周期样本`, businessId: row.original.businessId });
                        }}
                    >
                        <div className="text-[15px] font-bold tabular-nums" style={{ color: TONE[tone].fg }}>{formatDays(value)}</div>
                        <div className="mt-0.5 text-[10px] text-[var(--app-text-muted)]">平均周期</div>
                    </button>
                );
            },
            meta: {
                cellClassName: '!h-[62px] !px-[14px] !py-[9px] align-middle',
                stopRowClick: true,
            },
        }),
        createDataTableColumn<BusinessDeliveryMetric>({
            id: 'diagnosis',
            header: '异常诊断',
            accessorFn: (row) => getBusinessDeliveryIssues(row).length,
            width: 220,
            enableSorting: true,
            cell: ({ row }) => {
                const issues = getBusinessDeliveryIssues(row.original);
                if (issues.length === 0) {
                    return <Tag variant="status" tone="success">正常</Tag>;
                }
                return (
                    <div className="flex min-w-0 flex-wrap gap-1.5">
                        {issues.slice(0, 2).map((issue) => (
                            <Tooltip key={issue.code} label={issue.detail} multiline>
                                <span>
                                    <Tag variant="status" tone={issue.severity >= 3 ? 'p0' : 'warning'}>{issue.label}</Tag>
                                </span>
                            </Tooltip>
                        ))}
                        {issues.length > 2 ? (
                            <Tooltip label={issues.slice(2).map((issue) => `${issue.label}：${issue.detail}`).join('\n')} multiline>
                                <span><Tag variant="status" tone="muted">+{issues.length - 2}</Tag></span>
                            </Tooltip>
                        ) : null}
                    </div>
                );
            },
            meta: {
                cellClassName: '!h-[62px] !px-[14px] !py-[9px] align-middle',
            },
        }),
    ], [expandedBusinessIds]);

    const businessDeliveryPageSize = 8;
    const businessDeliveryView = useMemo(() => buildBusinessDeliveryPage(
        businessDelivery?.items ?? [],
        businessDeliverySorting,
        expandedBusinessIds,
        businessDeliveryPage,
        businessDeliveryPageSize,
    ), [businessDelivery?.items, businessDeliverySorting, expandedBusinessIds, businessDeliveryPage]);
    const businessDeliveryChartRows = useMemo(
        () => buildBusinessDeliveryChartRows(businessDelivery?.items ?? []),
        [businessDelivery?.items],
    );
    const businessIssueSummary = useMemo(() => {
        const rows = businessDelivery?.items ?? [];
        let aggregateIssues = 0;
        let sampleIssues = 0;
        let performanceIssues = 0;
        for (const row of rows) {
            const codes = new Set(getBusinessDeliveryIssues(row).map((issue) => issue.code));
            if (codes.has('count_mismatch')) aggregateIssues += 1;
            if (codes.has('missing_samples') || codes.has('high_exclusion')) sampleIssues += 1;
            if (codes.has('slow_delivery') || codes.has('low_completion')) performanceIssues += 1;
        }
        return {
            affected: rows.filter((row) => getBusinessDeliveryIssues(row).length > 0).length,
            aggregateIssues,
            sampleIssues,
            performanceIssues,
        };
    }, [businessDelivery?.items]);

    const drilldownColumns = useMemo<DataTableColumnDef<DeliveryCycleDetailItem>[]>(() => {
        const columns: DataTableColumnDef<DeliveryCycleDetailItem>[] = [
            createDataTableColumn<DeliveryCycleDetailItem>({
                id: 'story_name',
                header: '需求',
                width: 260,
                cell: ({ row }) => {
                    const item = row.original;
                    return (
                        <div className="min-w-0">
                            {item.story_url ? (
                                <a
                                    href={item.story_url}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    className="inline-flex max-w-full items-center gap-1 text-[var(--app-accent)] hover:underline"
                                    title={item.story_name || item.story_id}
                                >
                                    <span className="truncate">{item.story_name || item.story_id || '-'}</span>
                                    <ExternalLink size={12} className="shrink-0" aria-hidden="true" />
                                </a>
                            ) : (
                                <div className="truncate text-[var(--app-text)]" title={item.story_name || item.story_id}>
                                    {item.story_name || item.story_id || '-'}
                                </div>
                            )}
                            <div className="mt-0.5 truncate text-[11px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                                {[item.story_key || item.story_id, item.project_name, item.business_name].filter(Boolean).join(' · ') || '-'}
                            </div>
                        </div>
                    );
                },
            }),
            createDataTableColumn<DeliveryCycleDetailItem>({
                id: 'diagnosis',
                header: drilldownTarget?.source === 'throughput' ? '状态' : '状态 / 异常',
                width: 210,
                cell: ({ row }) => {
                    const item = row.original;
                    const diagnosis = drilldownTarget?.source === 'throughput' ? null : getDeliveryDetailDiagnosis(item, outlierRules);
                    if (diagnosis) {
                        return (
                            <div className="min-w-0">
                                <Tag variant="status" tone={diagnosis.severity === 'danger' ? 'p0' : 'warning'}>{diagnosis.label}</Tag>
                                <div className="mt-1 line-clamp-2 text-[11px] leading-4 text-[var(--color-text-text-secondary,var(--app-text-muted))]" title={diagnosis.detail}>
                                    {diagnosis.detail}
                                </div>
                            </div>
                        );
                    }
                    if (item.status) {
                        const done = item.status === 'DONE';
                        return <Tag variant="status" tone={done ? 'success' : 'muted'}>{done ? '已完成' : item.status}</Tag>;
                    }
                    return drilldownTarget?.source === 'throughput' ? '—' : <Tag variant="status" tone="success">正常样本</Tag>;
                },
            }),
            ...(drilldownTarget?.source === 'node' ? [
                createDataTableColumn<DeliveryCycleDetailItem>({ accessorKey: 'dwell_days', header: '节点总耗时', width: 110, cell: ({ row }) => <span className="font-medium tabular-nums">{formatOptionalDays(row.original.dwell_days)}</span> }),
                createDataTableColumn<DeliveryCycleDetailItem>({ accessorKey: 'waiting_days', header: '等待', width: 95, cell: ({ row }) => <span className="tabular-nums" style={{ color: TONE.warning.fg }}>{formatOptionalDays(row.original.waiting_days)}</span> }),
                createDataTableColumn<DeliveryCycleDetailItem>({ accessorKey: 'execution_days', header: '执行', width: 95, cell: ({ row }) => <span className="tabular-nums text-[var(--app-accent)]">{formatOptionalDays(row.original.execution_days)}</span> }),
            ] : drilldownTarget?.source === 'throughput' ? [] : [
                createDataTableColumn<DeliveryCycleDetailItem>({
                    accessorKey: 'delivery_days',
                    header: '交付周期',
                    width: 110,
                    align: 'left',
                    cell: ({ row }) => <span className="tabular-nums text-[var(--app-danger)]">{formatOptionalDays(row.original.delivery_days)}</span>,
                }),
            ]),
            ...(drilldownTarget?.source === 'node' ? [
                createDataTableColumn<DeliveryCycleDetailItem>({ accessorKey: 'create_at', header: '需求创建时间', width: 145, cell: ({ row }) => formatDateTime(row.original.create_at ?? '') }),
                ...(drilldownTarget.nodeMode === 'latest' ? [
                    createDataTableColumn<DeliveryCycleDetailItem>({ accessorKey: 'previous_node_completed_at', header: '上一节点完成时间', width: 155, cell: ({ row }) => formatDateTime(row.original.previous_node_completed_at ?? '') }),
                ] : []),
                createDataTableColumn<DeliveryCycleDetailItem>({ accessorKey: 'node_started_at', header: '当前节点开始时间', width: 155, cell: ({ row }) => formatDateTime(row.original.node_started_at ?? '') }),
                createDataTableColumn<DeliveryCycleDetailItem>({ accessorKey: 'node_completed_at', header: '当前节点完成时间', width: 155, cell: ({ row }) => formatDateTime(row.original.node_completed_at ?? '') }),
            ] : [
                ...(drilldownTarget?.source === 'codrive' || drilldownTarget?.source === 'excluded' ? [
                    createDataTableColumn<DeliveryCycleDetailItem>({ accessorKey: 'delivery_started_at', header: '交付起点时间', width: 155, cell: ({ row }) => formatDateTime(row.original.delivery_started_at ?? '') }),
                ] : []),
                createDataTableColumn<DeliveryCycleDetailItem>({
                    accessorKey: 'create_at',
                    header: '创建时间',
                    width: 145,
                    cell: ({ row }) => formatDateTime(row.original.create_at ?? ''),
                }),
                createDataTableColumn<DeliveryCycleDetailItem>({
                    accessorKey: 'finish_time',
                    header: '完成时间',
                    width: 145,
                    cell: ({ row }) => formatDateTime(row.original.finish_time ?? ''),
                }),
            ]),
        ];


        return columns;
    }, [drilldownTarget?.nodeMode, drilldownTarget?.source, outlierRules]);

    const exportDrilldown = async () => {
        if (!drilldownTarget || isExportingDetails) return;
        const target = drilldownTarget;
        const scoped = { ...filter, businessId: target.businessId ?? filter.businessId };
        setIsExportingDetails(true);
        try {
            const items = target.source === 'meegle'
                ? await (async () => {
                    const result = await fetchMeegleBaselineDetails(target.segment, filter, Math.max(meegleDetails?.total ?? 0, 500));
                    if (result.items.length < result.total) throw new Error('Meegle 明细接口未返回全部数据，无法完整导出');
                    return result.items;
                })()
                : await collectDrilldownPages(page => {
                    if (target.source === 'node') return fetchNodeDwellDetails(target.nodeCode ?? '', target.nodeScope ?? 'included', target.nodeMode ?? 'latest', scoped, page);
                    if (target.source === 'business') return fetchBusinessDeliveryDetails(target.businessScope ?? 'all', { spaceId: filter.spaceId, businessId: target.businessId }, page);
                    if (target.source === 'excluded') return fetchDeliveryCycleExclusions(scoped, page);
                    if (target.source === 'throughput') return fetchPlatformUsageDetails(target.throughputMetric ?? 'created', scoped, page);
                    return fetchDeliveryCycleDetails(target.segment, { ...scoped, trendPeriod: target.trendPeriod, trendBucket: target.trendBucket }, page);
                });
            const blob = await createDrilldownWorkbook(items, target.source === 'throughput' ? 'throughput' : 'cycle');
            const url = URL.createObjectURL(blob);
            const link = document.createElement('a');
            link.href = url;
            link.download = `${target.title.replace(/[\\/:*?"<>|]/g, '_')}明细.xlsx`;
            link.click();
            setTimeout(() => URL.revokeObjectURL(url), 1000);
            showNotification({ type: 'success', message: `已导出 ${items.length} 条明细` });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '导出失败，请稍后重试' });
        } finally { setIsExportingDetails(false); }
    };

    const drilldownData = drilldownTarget?.source === 'throughput'
        ? isThroughputDetailsError ? undefined : throughputDetails?.items
        : drilldownTarget?.source === 'node'
        ? nodeDetails?.items
        : drilldownTarget?.source === 'excluded'
        ? excludedDetails?.items
        : drilldownTarget?.source === 'business'
          ? businessDetails?.items
        : drilldownTarget?.source === 'codrive'
          ? codriveDetails?.items
          : meegleDetails?.items;
    const isDrilldownFetching = drilldownTarget?.source === 'throughput'
        ? isThroughputDetailsFetching
        : drilldownTarget?.source === 'node'
        ? isNodeDetailsFetching
        : drilldownTarget?.source === 'excluded'
        ? isExcludedDetailsFetching
        : drilldownTarget?.source === 'business'
          ? isBusinessDetailsFetching
        : drilldownTarget?.source === 'codrive'
          ? isCodriveDetailsFetching
          : isMeegleDetailsFetching;

    const drilldownRows = drilldownData ?? [];
    const isServerPaginatedDrilldown = drilldownTarget?.source === 'throughput' || drilldownTarget?.source === 'codrive' || drilldownTarget?.source === 'excluded' || drilldownTarget?.source === 'business' || drilldownTarget?.source === 'node';
    const drilldownTotal = drilldownTarget?.source === 'throughput'
        ? (isThroughputDetailsError ? 0 : throughputDetails?.total ?? 0)
        : drilldownTarget?.source === 'node'
        ? (nodeDetails?.total ?? 0)
        : drilldownTarget?.source === 'codrive'
        ? (codriveDetails?.total ?? 0)
        : drilldownTarget?.source === 'excluded'
          ? (excludedDetails?.total ?? 0)
          : drilldownTarget?.source === 'business'
            ? (businessDetails?.total ?? 0)
          : drilldownRows.length;
    useEffect(() => {
        // Undefined data while a new page is loading is not a zero total.
        if (!isDrilldownFetching && drilldownData !== undefined) syncDrilldownTotal(drilldownTotal);
    }, [isDrilldownFetching, drilldownData, drilldownTotal, syncDrilldownTotal]);
    const drilldownPageCount = Math.max(1, Math.ceil(drilldownTotal / DRILLDOWN_PAGE_SIZE));
    const safeDrilldownPage = Math.min(drilldownPage, drilldownPageCount);
    const pagedDrilldownRows = isServerPaginatedDrilldown
        ? drilldownRows
        : drilldownRows.slice((safeDrilldownPage - 1) * DRILLDOWN_PAGE_SIZE, safeDrilldownPage * DRILLDOWN_PAGE_SIZE);
    const drilldownIssueCount = drilldownTarget?.source === 'throughput' ? 0 : pagedDrilldownRows.filter((item) => getDeliveryDetailDiagnosis(item, outlierRules) != null).length;
    const drilldownMaxDays = pagedDrilldownRows.reduce<number | null>((max, item) => {
        const durationDays = drilldownTarget?.source === 'node' ? item.dwell_days : item.delivery_days;
        if (durationDays == null || !Number.isFinite(durationDays)) return max;
        return max == null ? durationDays : Math.max(max, durationDays);
    }, null);

    useEffect(() => {
        setDrilldownPage(1);
    }, [drilldownTarget?.title, drilldownTarget?.businessId, drilldownTarget?.businessScope, drilldownTarget?.nodeCode, drilldownTarget?.nodeMode, drilldownTarget?.nodeScope, drilldownTarget?.segment, drilldownTarget?.source, drilldownTarget?.throughputMetric]);

    useEffect(() => {
        if (!isDrilldownFetching && drilldownData !== undefined && drilldownPage > drilldownPageCount) {
            setDrilldownPage(drilldownPageCount);
        }
    }, [drilldownData, isDrilldownFetching, drilldownPage, drilldownPageCount]);
    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} ${pageStyles.page} project-space-renewal-page metrics-page`}>
            <div className={styles.surface}>
                <PageHeader title="数据与度量" showIcon={false} variant="management" className={styles.header} />
                <div className={`${styles.body} ${styles.scrollBody} ${tableStyles.table}`}>
                <section className={`metrics-filter-panel ${pageStyles.filters}`} aria-label="分析条件" data-node-id="325:38478">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <div className="flex flex-wrap items-center gap-3">
                            <Select
                                clearable
                                data={spaceOptions}
                                placeholder="选择空间"
                                leftSection={<Layers size={14} stroke={2} aria-hidden />}
                                className="metrics-filter-select w-[240px]"
                                size="xs"
                                h={32}
                                classNames={MANAGEMENT_FILTER_SELECT_CLASS_NAMES}
                                value={spaceId ?? null}
                                onChange={onSpaceChange}
                            />
                            <Select
                                clearable
                                data={businessOptions}
                                placeholder="选择业务线"
                                leftSection={<Network size={14} stroke={2} aria-hidden />}
                                className="metrics-filter-select w-[240px]"
                                size="xs"
                                h={32}
                                classNames={MANAGEMENT_FILTER_SELECT_CLASS_NAMES}
                                value={businessId ?? null}
                                onChange={(value: string | null) => {
                                    setBusinessId(value ?? undefined);
                                    setAiDiagnosis(null);
                                }}
                                disabled={!spaceId}
                            />
                            <div dir="ltr" className="metrics-filter-date-group" aria-label="日期筛选">
                                <div className="metrics-filter-range w-[276px]">
                                    <DateRangePickerDesktop
                                        locale="zh"
                                        inputFormat="YYYY-MM-DD"
                                        placeholder="选择日期范围"
                                        value={range ?? [null, null]}
                                        type="primary"
                                        size="md"
                                        dropdownPosition="bottom-start"
                                        popoverOffset={8}
                                        allowSingleDateInRange
                                        withClear
                                        h="32px"
                                        w="100%"
                                        r="99px"
                                        px="12px"
                                        fz="14px"
                                        fw={500}
                                        onChange={([from, to]: [Date | null, Date | null]) => {
                                            // Keep the partial range controlled after the first click so the
                                            // picker can use it as the start date for the second click.
                                            setRange([from, to]);
                                            setAiDiagnosis(null);
                                        }}
                                        onClear={() => {
                                            setRange(null);
                                            setAiDiagnosis(null);
                                        }}
                                    />
                                </div>
                            </div>
                            <Tabs
                                value={requirementStatus}
                                type="tabsCard"
                                size="md"
                                onChange={(value) => {
                                    setRequirementStatus((value ?? 'completed') as RequirementStatusScope);
                                    setAiDiagnosis(null);
                                }}
                                aria-label="需求范围"
                            >
                                <Tabs.List>
                                    <Tabs.Tab value="completed">已完成需求</Tabs.Tab>
                                    <Tabs.Tab value="all">全部需求</Tabs.Tab>
                                </Tabs.List>
                            </Tabs>
                        </div>
                        <div className="flex items-center gap-6">
                            <MetricsOutlierFilter
                                checked={excludeDeliveryOutliers}
                                rules={outlierRules}
                                onCheckedChange={(checked) => {
                                    setExcludeDeliveryOutliers(checked);
                                    setAiDiagnosis(null);
                                }}
                                onRulesChange={(rules) => {
                                    setOutlierRules(rules);
                                    setAiDiagnosis(null);
                                }}
                            />
                        </div>
                    </div>
                    <p className={pageStyles.filterHint}>
                        日期范围包含起止日：“已完成需求”按需求完成时间筛选，“全部需求”按需求创建时间筛选；交付周期始终只统计已完成需求。业务线表的需求总数/已完成数为不受日期影响的全局数；未选空间时汇总除测试空间外的所有空间。
                    </p>
                </section>

                <div className={`metrics-content-area ${pageStyles.content}`}>
                    <PlatformUsageSection filter={filter} />

            {isError && (
                <GateAlert type="error" title="指标加载失败">{(error as Error)?.message}</GateAlert>
            )}

            {isLoading ? (
                <MetricsOverviewSkeleton />
            ) : !data ? (
                <div className={pageStyles.card}>
                    <DiagnosisEmptyState text="暂无指标数据" className="px-12 py-12" />
                </div>
                ) : (
                    <>
                        <MetricsCard plain aria-label="交付时长结果数据" title="交付时长 · 结果数据">
                            <MetricsKpiStrip
                                items={deliveryResults.map((item) => ({
                                    key: item.label,
                                    label: item.label,
                                    value: item.value,
                                    valueTitle: item.value,
                                    detail: item.detail,
                                    labelSuffix: <FormulaHint formula={item.formula} />,
                                    icon: <DeliveryCycleKpiIcon />,
                                    ...(item.drilldown !== false ? {
                                        actionLabel: `查看${item.label}明细`,
                                        onClick: () => setDrilldownTarget({ source: 'codrive', segment: 'all', title: item.label, description: item.formula }),
                                    } : {}),
                                }))}
                            />
                        </MetricsCard>

                        <MetricLoadingBoundary quiet loading={isOverviewLoading} label="交付周期指标加载中" skeleton={<div className={pageStyles.grid2}><MetricsCardSkeleton bodyHeight={264} /><MetricsCardSkeleton bodyHeight={264} /><MetricsCardSkeleton bodyHeight={220} /><MetricsCardSkeleton bodyHeight={140} /><MetricsCardSkeleton bodyHeight={360} className={pageStyles.span2} /></div>}>
                            <div className={pageStyles.grid2}>
                            <DeliveryResultCharts onTrendSelect={(point) => setDrilldownTarget({ source: 'codrive', segment: 'all', title: `${point.bucket} ${point.period === 'month' ? '月度' : '周度'}交付周期`, trendPeriod: point.period as 'month' | 'week', trendBucket: point.bucket, description: '按上海时区需求完成时间归入完整自然周，并保留空间、业务线及异常排除条件。' })} trend={data?.deliveryCycleTrend} deliveryCycle={data?.deliveryCycle} segments={data?.deliveryCycleComplexitySegments}
                                onSelect={(segment, title) => setDrilldownTarget({ source: 'codrive', segment, title })} />
                            <DeliveryBreakdownTables forms={data?.deliveryCycleFormSegments} businesses={businessDelivery?.items}
                                businessSelected={Boolean(filter.businessId)} businessLoading={isBusinessDeliveryFetching}
                                throughput={platformUsageQuery.isError ? undefined : platformUsageQuery.data} throughputLoading={platformUsageQuery.isLoading}
                                onSelectThroughput={(metric, title, selectedBusinessId) => setDrilldownTarget({ source: 'throughput', segment: metric, throughputMetric: metric, title, businessId: selectedBusinessId })}
                                onSelect={(segment, title, selectedBusinessId) => setDrilldownTarget({ source: 'codrive', segment, title, businessId: selectedBusinessId })} />
                            </div>
                        </MetricLoadingBoundary>

                        <MetricLoadingBoundary quiet loading={isOverviewLoading} label="阶段周期指标加载中" skeleton={<MetricsCardSkeleton bodyHeight={240} />}>
                            <StageWaitingTable stages={data?.nodeDwell}
                                formula="仅统计产品需求。阶段周期按统一交付区间切分：阶段完成边界 − 上一阶段边界；首段从产品需求起点开始，末段补齐至需求完成时间；执行时长限制在阶段区间内，等待时长 = 阶段周期 − 执行时长。"
                                onSelect={(stage) => setDrilldownTarget({ source: 'node', segment: stage.nodeCode, title: `${stage.title} · 周期与等待`, nodeCode: stage.nodeCode, nodeScope: 'included', nodeMode: 'latest' })} />
                        </MetricLoadingBoundary>

                        <MetricLoadingBoundary quiet loading={isOverviewLoading} label="覆盖指标加载中" skeleton={<div className="flex flex-col gap-4"><MetricsCardSkeleton bodyHeight={96} /><div className={pageStyles.grid2}><MetricsCardSkeleton bodyHeight={264} /><MetricsCardSkeleton bodyHeight={264} /></div></div>}>
                            <SkillCoverageSection metrics={data?.skillCoverage} filter={filter} />
                        </MetricLoadingBoundary>
                        <MetricLoadingBoundary quiet loading={isOverviewLoading} label="覆盖过程指标加载中" skeleton={<div className="flex flex-col gap-4"><div className={pageStyles.grid2}><MetricsCardSkeleton bodyHeight={220} /><MetricsCardSkeleton bodyHeight={220} /></div><MetricsCardSkeleton bodyHeight={200} /></div>}>
                            <CoverageProcessSection metrics={data?.skillCoverage} stages={data?.nodeDwell} />
                        </MetricLoadingBoundary>

                        {/* 暂时隐藏 PRD 质量审查，保留实现以便恢复。 */}
                        <section style={{ display: 'none' }} className="flex flex-col gap-6 rounded-[16px] bg-[var(--color-bg-primary,var(--app-surface))] p-6">
                            <div className="flex min-w-0 flex-col gap-1">
                                <div className="flex items-center gap-1">
                                    <span className="truncate text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">PRD 质量审查</span>
                                    <FormulaHint formula="审查节点耗时 = 质量审查完成时间 − 开始时间，排除未实际执行 AI 审查的自动通过样本；AI 建议采纳率 = 已采纳建议数 / 有效建议数（排除不适用和误报）；检查项占比 = 各审查视角命中数 / 有效命中总数。AI 指标统计所选时间范围内的全部审查轮次。" />
                                </div>
                                <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">审查效率、AI 建议有效性及 PRD 问题分布</div>
                            </div>
                            <div className="grid grid-cols-1 gap-6 md:grid-cols-3">
                                {qualityReviewCards.map((item, index) => {
                                    const canDrilldown = index === 0
                                        ? data.qualityReview?.reviewDuration.available !== false && (data.qualityReview?.reviewDuration.count ?? 0) > 0
                                        : data.qualityReview?.aiMetricsAvailable !== false && (index === 1
                                            ? (data.qualityReview?.suggestionAdoption.total ?? 0) > 0
                                            : (data.qualityReview?.checkItemDistribution.length ?? 0) > 0);
                                    return (
                                        <div key={item.label} className="flex min-w-0 flex-col gap-2">
                                            <MetricSummaryCard
                                                className={styles.summaryCard}
                                        icon={index === 0 ? <Workflow size={16} stroke={1.5} /> : index === 1 ? <Sparkles size={16} stroke={1.5} /> : <AlertTriangle size={16} stroke={1.5} />}
                                        label={item.label}
                                        value={item.value}
                                        valueTitle={item.value}
                                        detail={item.detail}
                                        labelSuffix={<FormulaHint formula={index === 0
                                                    ? '质量审查工作项完成时间 − 开始时间，排除自动通过样本，展示平均值与 P95。'
                                            : index === 1
                                              ? '已采纳的 AI 建议数 ÷ AI 提供的有效建议总数；不适用与误报不计入有效建议。'
                                              : '各审查视角命中检查项数 ÷ 有效命中检查项总数。'} />}
                                                valueClassName="text-[28px] tabular-nums"
                                            />
                                            <Button type="text" size="xxs" disabled={!canDrilldown} className="self-end !h-auto !min-w-0 !px-1 !py-0 text-[12px]" onClick={() => setQualityReviewDrilldownTarget({ metric: index === 0 ? 'duration' : index === 1 ? 'suggestion' : 'check_item', title: item.label })}>
                                                查看明细
                                            </Button>
                                        </div>
                                    );
                                })}
                            </div>
                            {(data.qualityReview?.checkItemDistribution.length ?? 0) > 0 ? (
                                <div aria-label="检查项类型分布" className="grid grid-cols-1 gap-4 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4 sm:grid-cols-2 lg:grid-cols-4">
                                    {data.qualityReview?.checkItemDistribution.map((item) => (
                                        <button key={item.type} type="button" className="min-w-0 cursor-pointer border-0 bg-transparent p-0 text-left" title={`查看${item.label}明细`} onClick={() => setQualityReviewDrilldownTarget({ metric: 'check_item', title: item.label, itemType: item.type })}>
                                            <div className="flex items-center justify-between gap-3 text-[12px]">
                                                <span className="truncate text-[var(--color-text-text-primary,var(--app-text))]">{item.label}</span>
                                                <span className="shrink-0 tabular-nums text-[var(--color-text-text-secondary,var(--app-text-muted))]">{item.count} · {formatPct(item.rate)}</span>
                                            </div>
                                            <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-[var(--color-cmpt-slider-inactive-line,var(--app-border))]">
                                                <div className="h-full rounded-full bg-[var(--app-accent)]" style={{ width: `${clamp01(item.rate) * 100}%` }} />
                                            </div>
                                        </button>
                                    ))}
                                </div>
                            ) : null}
                        </section>

                        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
                            {/* 暂时隐藏旧版业务线交付周期分布，保留新版业务线表。 */}
                            <section style={{ display: 'none' }} className="metrics-business-distribution-card flex flex-col gap-6 rounded-[16px] bg-[var(--color-bg-primary,white)] px-6 pt-6 pb-6 lg:col-span-12">
                                <div className="flex flex-wrap items-start justify-between gap-4">
                                    <div className="flex min-w-0 flex-col gap-2">
                                        <div className="flex items-center gap-1">
                                            <span className="truncate text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">业务线交付周期分布</span>
                                            <FormulaHint formula={'全部需求数、已完成需求数为当前空间/业务线全局数量；样本需求数与平均交付周期按当前时间范围统计已完成需求。产品需求从需求设计节点开始时间计算至需求完成时间，快速优化从需求开发节点开始时间计算至需求完成时间；' + deliveryOutlierFormula(outlierRules) + '\n异常诊断：已完成数大于全部需求数为数量矛盾；本期候选全部被排除，或候选不少于 3 条且排除率 ≥20%，标记样本异常；平均周期 >7 天 / >14 天标记偏高 / 严重偏高；全部需求不少于 5 条且完成率 ≤30% 标记完成率低。'} />
                                        </div>
                                        <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">一级业务线汇总，展开查看二级业务线</div>
                                        {(businessDelivery?.items.length ?? 0) > 0 ? (
                                            <div className="flex flex-wrap items-center gap-2" aria-label="业务线异常摘要">
                                                <Tag variant="status" tone={businessIssueSummary.affected > 0 ? 'warning' : 'success'}>
                                                    {businessIssueSummary.affected > 0 ? `异常业务线 ${businessIssueSummary.affected}` : '未发现异常'}
                                                </Tag>
                                                {businessIssueSummary.aggregateIssues > 0 ? <Tag variant="status" tone="p0">数量矛盾 {businessIssueSummary.aggregateIssues}</Tag> : null}
                                                {businessIssueSummary.sampleIssues > 0 ? <Tag variant="status" tone="warning">样本异常 {businessIssueSummary.sampleIssues}</Tag> : null}
                                                {businessIssueSummary.performanceIssues > 0 ? <Tag variant="status" tone="warning">效率异常 {businessIssueSummary.performanceIssues}</Tag> : null}
                                                <span className="text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">默认按异常严重度排序，悬停标签查看判定原因</span>
                                            </div>
                                        ) : null}
                                    </div>
                                    <Tabs
                                        type="primary"
                                        size="sm"
                                        value={businessDeliveryViewMode}
                                        removeTabsPx
                                        removeAnimation
                                        classNames={{ list: 'gap-4', tab: '!px-0 !font-medium' }}
                                        onChange={(value) => setBusinessDeliveryViewMode(value === 'chart' ? 'chart' : 'table')}
                                    >
                                        <Tabs.List>
                                            <Tabs.Tab value="table">明细表</Tabs.Tab>
                                            <Tabs.Tab value="chart">柱状图</Tabs.Tab>
                                        </Tabs.List>
                                    </Tabs>
                                </div>
                                {businessDeliveryViewMode === 'chart' ? (
                                    isBusinessDeliveryFetching && businessDeliveryChartRows.length === 0 ? (
                                        <SectionLoading height={360} />
                                    ) : (
                                        <BusinessDeliveryBarChart
                                            rows={businessDeliveryChartRows}
                                            averageDays={data?.deliveryCycle.count ? data.deliveryCycle.avgDays : null}
                                            onSelect={(row) => setDrilldownTarget({
                                                source: 'codrive',
                                                segment: 'all',
                                                title: `${row.businessName} 交付周期样本`,
                                                businessId: row.businessId,
                                            })}
                                        />
                                    )
                                ) : <div>
                                    <DataTable<BusinessDeliveryMetric>
                                        className="metrics-business-table overflow-visible rounded-none border-0 bg-transparent"
                                        tableClassName="text-[13px] leading-[1.3]"
                                        bodyClassName="overflow-x-auto"
                                        data={businessDeliveryView.rows}
                                        columns={businessDeliveryColumns}
                                        sorting={businessDeliverySorting}
                                        manualSorting
                                        onSortingChange={(updater) => {
                                            setBusinessDeliveryPage(1);
                                            setBusinessDeliverySorting((current) => (typeof updater === 'function' ? updater(current) : updater));
                                        }}
                                        getRowId={(row) => row.businessId || row.businessName}
                                        loading={isBusinessDeliveryFetching}
                                        loadingVariant="skeleton"
                                        empty={<DiagnosisEmptyState text="暂无业务线度量数据" className="px-12 py-6" />}
                                        minTableWidth={1120}
                                        stickyHeader
                                        bordered={false}
                                        surface={false}
                                        rowClassName={(row) => row.original.level === 'child' ? 'metrics-business-row-child' : 'metrics-business-row-parent'}
                                    />
                                    {businessDeliveryView.totalParents > 0 && (
                                        <DataTablePagination
                                            bordered={false}
                                            className="metrics-business-pagination justify-between pt-0 pb-0"
                                            start={<span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">共 {businessDeliveryView.totalParents} 条一级业务线</span>}
                                            pagination={{
                                                total: businessDeliveryView.pageCount,
                                                value: Math.min(businessDeliveryPage, businessDeliveryView.pageCount),
                                                onChange: setBusinessDeliveryPage,
                                            }}
                                        />
                                    )}
                                </div>}
                            </section>

                        {/* 暂时隐藏旧版整体交付效率与研发协作模式，保留实现。 */}
                        <div style={{ display: 'none' }} className="flex flex-col gap-6 lg:col-span-12 lg:flex-row">
                        <section className="lg:order-2 flex flex-1 flex-col gap-6 rounded-[16px] bg-[var(--color-bg-primary,#fff)] p-6">
                            <div className="flex items-center w-full">
                                <div className="flex min-w-0 flex-col gap-1">
                                    <div className="flex items-center gap-1">
                                        <span className="truncate text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">研发协作模式</span>
                                        <FormulaHint formula="Codrive 产品需求从需求设计节点开始、快速优化从需求开发节点开始，终点均为需求完成时间；Meegle 从创建时间计算至需求完成时间。按任务负责人研发角色去重：识别到 2 类及以上为多研发角色，其余归入单一研发角色。异常样本是否纳入由顶部开关控制。" />
                                    </div>
                                    <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">不同角色协作模式的交付表现</div>
                                </div>
                            </div>
                            <div className="overflow-hidden rounded-[12px] border-[0.5px] border-solid border-[var(--color-line-border-strong,#dfe0e2)]">
                                <div className="grid h-9 grid-cols-3 gap-4 rounded-t-[12px] bg-[var(--color-bg-secondary,#fafafa)]">
                                    <div className="flex items-center px-4 py-2 text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">协作模式</div>
                                    <div className="flex items-center px-4 py-2 text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">Codrive</div>
                                    <div className="flex items-center px-4 py-2 text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">Meegle</div>
                                </div>
                                <div className="flex flex-col gap-8 px-0 py-6">
                                    {roleDeliverySegments.map((seg, index) => {
                                        const t = TONE[seg.tone];
                                        const codriveCount = seg.item?.count ?? 0;
                                        const meegleCount = seg.meegleItem?.count ?? 0;
                                        const meegleReady = Boolean(meegleBaseline?.configured) && !isMeegleLoading && !isMeegleError;
                                        const codriveDays = codriveCount > 0 && seg.item ? seg.item.avgDays : null;
                                        const meegleDays = meegleReady && meegleCount > 0 && seg.meegleItem ? seg.meegleItem.avg_days : null;
                                        return (
                                            <div key={seg.segment}>
                                                <div className="grid grid-cols-3 gap-4 items-center">
                                                    <div className="flex h-full min-w-0 flex-col justify-center gap-1 px-4">
                                                        <div className="text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">{seg.label}</div>
                                                        <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">{seg.desc}</div>
                                                    </div>
                                                    <div className="flex min-w-0 flex-col gap-2 px-4">
                                                        <div className="text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">{codriveDays != null ? formatDays(codriveDays) : '暂无数据'}</div>
                                                        <div className="flex flex-wrap items-center gap-2">
                                                            <Button
                                                                type="text"
                                                                size="xxs"
                                                                disabled={codriveCount <= 0}
                                                                className="!h-auto !min-w-0 !rounded-[999px] !px-2 !py-1 text-[12px] font-medium leading-[1.3] disabled:cursor-not-allowed disabled:opacity-60"
                                                                style={{ background: t.soft, color: 'var(--color-text-text-primary,#070808)' }}
                                                                onClick={() => setDrilldownTarget({ source: 'codrive', segment: seg.segment, title: `Codrive ${seg.label}` })}
                                                            >
                                                                {codriveCount}个样本
                                                            </Button>
                                                        </div>
                                                    </div>
                                                    <div className="flex min-w-0 flex-col gap-2 px-4">
                                                        <div className="text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">{meegleDays != null ? formatDays(meegleDays) : '暂无数据'}</div>
                                                        <div className="flex flex-wrap items-center gap-2">
                                                            <Button
                                                                type="text"
                                                                size="xxs"
                                                                disabled={!meegleReady || meegleCount <= 0}
                                                                className="!h-auto !min-w-0 !rounded-[999px] !px-2 !py-1 text-[12px] font-medium leading-[1.3] disabled:cursor-not-allowed disabled:opacity-60"
                                                                style={{ background: 'var(--tag-status-muted-bg)', color: 'var(--color-text-text-primary,#070808)' }}
                                                                onClick={() => setDrilldownTarget({ source: 'meegle', segment: seg.label, title: `Meegle ${seg.label}` })}
                                                            >
                                                                {meegleReady ? `${meegleCount}个样本` : '-'}
                                                            </Button>
                                                        </div>
                                                    </div>
                                                </div>
                                                {index < roleDeliverySegments.length - 1 ? <div className="mt-8 border-t-[0.5px] border-solid border-[var(--color-line-border-strong,#dfe0e2)]" /> : null}
                                            </div>
                                        );
                                    })}
                                </div>
                            </div>
                        </section>

                        <div className="flex flex-1 flex-col gap-6 lg:order-1">
                        {/* Codrive vs Meegle 交付基线 */}
                        <section className="flex flex-col gap-6 rounded-[16px] bg-[var(--color-bg-primary,#fff)] p-6">
                            <div className="flex items-center justify-between gap-4">
                                <div className="flex min-w-0 flex-col gap-1">
                                    <div className="flex items-center gap-1">
                                        <span className="truncate text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">整体交付效率</span>
                                        <FormulaHint formula={METRIC_FORMULAS.segmentCompare} />
                                    </div>
                                    <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">与 Meegle 历史基线参考对比</div>
                                </div>
                                <Button
                                    type="secondary"
                                    size="md"
                                    className="shrink-0 !rounded-[99px]"
                                    onClick={() => setDrilldownTarget({ source: 'excluded', segment: 'excluded', title: 'Codrive 未纳入样本' })}
                                >
                                    未纳入样本
                                </Button>
                            </div>
                            {!hasBenchmarkData ? (
                                <DiagnosisEmptyState text="暂无已完成需求的交付数据" />
                            ) : (
                                <div className="overflow-hidden rounded-[12px] border-[0.5px] border-solid border-[var(--color-line-border-strong,#dfe0e2)] py-5">
                                    {benchmarkSegments.map((seg, index) => {
                                        const meegle = meegleBySegment.get(meegleSegmentName(seg.segment));
                                        const meegleReady = Boolean(meegleBaseline?.configured) && !isMeegleLoading && !isMeegleError && !!meegle;
                                        const codriveDays = seg.avgDays;
                                        const meegleDays = meegleReady ? meegle!.avg_days : null;
                                        const maxDays = Math.max(1, codriveDays ?? 0, meegleDays ?? 0);
                                        const codriveRatio = codriveDays != null ? Math.max(0, Math.min(100, codriveDays / maxDays * 100)) : 0;
                                        const meegleRatio = meegleDays != null ? Math.max(0, Math.min(100, meegleDays / maxDays * 100)) : 0;
                                        return (
                                            <div key={seg.segment} className="flex flex-col gap-8">
                                                <div className="flex flex-col gap-5 px-6">
                                                    <div className="flex items-center justify-between gap-4">
                                                        <div className="flex min-w-0 flex-col justify-center gap-2">
                                                            <div className="text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">Codrive</div>
                                                            <Button
                                                                type="text"
                                                                size="xxs"
                                                                disabled={seg.count === 0}
                                                                className="!h-auto !w-fit !min-w-0 !rounded-[999px] !px-2 !py-1 text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] disabled:cursor-not-allowed disabled:opacity-60"
                                                                style={{ background: 'var(--tag-status-info-bg,var(--app-info-soft,var(--app-accent-soft)))' }}
                                                                onClick={() => setDrilldownTarget({
                                                                    source: 'codrive',
                                                                    segment: seg.segment === 'overall' ? 'all' : seg.segment,
                                                                    title: `Codrive ${seg.label}`,
                                                                })}
                                                            >
                                                                {seg.count}个样本
                                                            </Button>
                                                        </div>
                                                        <div className="shrink-0 text-[20px] font-semibold leading-[1.3] tabular-nums text-[var(--color-text-text-primary,#070808)]">
                                                            {codriveDays != null ? formatDays(codriveDays) : '暂无数据'}
                                                        </div>
                                                    </div>
                                                    <div className="h-2 overflow-hidden rounded-[999px] bg-[var(--color-cmpt-slider-inactive-line,#dfe0e2)]">
                                                        <div
                                                            className="h-full rounded-[999px] bg-[linear-gradient(90deg,#0f766e_0%,#5eead4_100%)]"
                                                            style={{ width: `${codriveRatio}%`, opacity: codriveDays != null ? 1 : 0 }}
                                                        />
                                                    </div>
                                                </div>
                                                {index < benchmarkSegments.length ? <div className="h-[0.5px] w-full bg-[var(--color-line-border-strong,#dfe0e2)]" /> : null}
                                                <div className="flex flex-col gap-5 px-6">
                                                    <div className="flex items-center justify-between gap-4">
                                                        <div className="flex min-w-0 flex-col justify-center gap-1">
                                                            <div className="text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">Meegle</div>
                                                            <Button
                                                                type="text"
                                                                size="xxs"
                                                                disabled={!meegleReady || (meegle?.count ?? 0) === 0}
                                                                className="!h-auto !w-fit !min-w-0 !rounded-[999px] !px-2 !py-1 text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] disabled:cursor-not-allowed disabled:opacity-60"
                                                                style={{ background: 'var(--tag-status-muted-bg,var(--color-cmpt-slider-inactive-line,#dfe0e2))' }}
                                                                onClick={() => setDrilldownTarget({
                                                                    source: 'meegle',
                                                                    segment: meegleSegmentName(seg.segment),
                                                                    title: `Meegle ${meegleSegmentName(seg.segment)}需求`,
                                                                })}
                                                            >
                                                                {meegleReady ? `${meegle!.count}个样本` : '-'}
                                                            </Button>
                                                        </div>
                                                        <div className="shrink-0 text-[20px] font-semibold leading-[1.3] tabular-nums text-[var(--color-text-text-primary,#070808)]">
                                                            {meegleDays != null ? formatDays(meegleDays) : '暂无数据'}
                                                        </div>
                                                    </div>
                                                    <div className="h-2 overflow-hidden rounded-[999px] bg-[var(--color-cmpt-slider-inactive-line,#dfe0e2)]">
                                                        <div
                                                            className="h-full rounded-[999px] bg-[linear-gradient(90deg,#303236_0%,#8b909c_100%)]"
                                                            style={{ width: `${meegleRatio}%`, opacity: meegleDays != null ? 1 : 0 }}
                                                        />
                                                    </div>
                                                    {!meegleReady ? (
                                                        <div className="text-[11px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                                                            {isMeegleLoading
                                                                ? 'Meegle 基线加载中…'
                                                                : isMeegleError
                                                                  ? 'Meegle 基线读取失败'
                                                                  : !meegleBaseline?.configured
                                                                    ? '配置 MeegleMetric.BaseURL 后展示历史基线'
                                                                    : '该分层暂无 Meegle 基线数据'}
                                                        </div>
                                                    ) : null}
                                                </div>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </section>
                        </div>
                        </div>

                        <SectionCard
                            icon={<Sparkles size={16} stroke={1.5} />}
                            title="诊断结论"
                            className="order-8 lg:col-span-12"
                            extra={
                                <div className="flex items-center gap-3">
                                    <Button
                                        type="primary"
                                        leftSection={<Sparkles size={14} stroke={1.5} />}
                                        loading={isAiDiagnosing}
                                        disabled={!data}
                                        onClick={runAiDiagnosis}
                                    >
                                        AI分析
                                    </Button>
                                </div>
                            }
                        >
                            {isAiDiagnosing && !aiDiagnosis?.analysis ? (
                                <div className="relative min-h-[220px] rounded-lg border border-dashed border-[var(--app-border)] bg-[var(--app-surface-alt)]">
                                    <div className="absolute inset-0 flex flex-col items-center justify-center px-6 text-center">
                                        <Loading size={28} />
                                        <div className="mt-4 text-[14px] font-semibold text-[var(--app-text)]">正在分析平台数据</div>
                                        <div className="mt-1 text-[12px] text-[var(--app-text-muted)]">AI 正在识别瓶颈、归纳风险并生成优化建议</div>
                                        <div className="mt-5 flex w-full max-w-[320px] flex-col gap-2">
                                            <div className="h-2 animate-pulse rounded-full bg-[var(--app-border)]" />
                                            <div className="h-2 w-5/6 animate-pulse rounded-full bg-[var(--app-border)]" />
                                            <div className="h-2 w-2/3 animate-pulse rounded-full bg-[var(--app-border)]" />
                                        </div>
                                    </div>
                                </div>
                            ) : aiDiagnosisError ? (
                                <GateAlert type="error">AI 诊断失败：{aiDiagnosisError}</GateAlert>
                            ) : aiDiagnosis ? (
                                aiDiagnosis.configured ? (
                                    <div className="metrics-diagnosis-panel max-h-[420px] overflow-auto">
                                        <ChatMarkdown
                                            content={normalizeDiagnosisMarkdown(aiDiagnosis.analysis)}
                                            className="agent-markdown-doc metrics-diagnosis-markdown"
                                            style={{ fontSize: 14 }}
                                        />
                                    </div>
                                ) : (
                                    <GateAlert type="warning" title="AI 诊断未配置">{aiDiagnosis.analysis}</GateAlert>
                                )
                            ) : (
                                <DiagnosisEmptyState />
                            )}
                        </SectionCard>

                        {/* 暂时隐藏，保留实现以便恢复。 */}
                        <section style={{ display: 'none' }} className="order-6 flex flex-col gap-12 rounded-[16px] bg-[var(--color-bg-primary,var(--app-surface))] p-6 lg:col-span-12">
                            <div className="flex items-center">
                                <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">Agent 应用成效</h2>
                            </div>
                            <div className="grid grid-cols-1 gap-6 sm:grid-cols-2 lg:grid-cols-4">
                                <RateGaugeCard
                                    title="执行成功率"
                                    formula={METRIC_FORMULAS.agentExecutionSuccess}
                                    value={agentTaskRates.finished > 0 ? agentTaskRates.executionSuccessRate : null}
                                    tone="success"
                                    caption={`成功 ${agentTaskRates.success} / 已结束 ${agentTaskRates.finished}`}
                                />
                                <RateGaugeCard
                                    title="任务失败率"
                                    formula={METRIC_FORMULAS.agentFailure}
                                    value={agentTaskRates.finished > 0 ? agentTaskRates.failureRate : null}
                                    tone="danger"
                                    caption={`失败 ${agentTaskRates.failed} / 已结束 ${agentTaskRates.finished}`}
                                />
                                <RateGaugeCard
                                    title="任务取消率"
                                    formula={METRIC_FORMULAS.agentCancellation}
                                    value={agentTaskRates.total > 0 ? agentTaskRates.cancellationRate : null}
                                    tone="warning"
                                    caption={`取消 ${agentTaskRates.cancelled} / 共 ${agentTaskRates.total}`}
                                />
                                <AgentTaskStatusCard>
                                    {(data?.agentTaskSuccess.total ?? 0) === 0 ? (
                                        <EmptyState label="暂无任务" className="px-6 py-4" />
                                    ) : (
                                        <StatusDonut slices={statusSlices} size={116} stroke={15} />
                                    )}
                                </AgentTaskStatusCard>
                            </div>
                        </section>

                        {/* 流程节点停留 */}
                        <SectionCard
                            icon={<Workflow size={16} stroke={1.5} />}
                            title="各节点停留时长"
                            desc="以平均交付周期有效需求为统一母集 · 阶段区间可加总还原交付周期"
                            formula={METRIC_FORMULAS.nodeDwellBreakdown}
                            className="!hidden order-4 lg:col-span-12"
                            extra={
                                <div className="flex flex-wrap items-center justify-end gap-4">
                                    <Tabs
                                        value={nodeDwellMetricMode}
                                        type="tabsCard"
                                        size="sm"
                                        onChange={(value) => setNodeDwellMetricMode((value ?? 'latest') as NodeDwellMetricMode)}
                                        aria-label="节点停留时长口径"
                                    >
                                        <Tabs.List>
                                            <Tabs.Tab value="latest">新口径（含等待）</Tabs.Tab>
                                            <Tabs.Tab value="legacy">旧口径（执行耗时）</Tabs.Tab>
                                        </Tabs.List>
                                    </Tabs>
                                    <div className="flex flex-wrap items-center justify-end gap-3 text-[11px] text-[var(--app-text-muted)]">
                                        {nodeDwellMetricMode === 'latest' && (
                                            <span className="flex items-center gap-1"><span className="h-2 w-2 rounded-sm" style={{ background: TONE.warning.fg }} />等待</span>
                                        )}
                                        <span className="flex items-center gap-1"><span className="h-2 w-2 rounded-sm bg-[var(--app-accent)]" />实际执行</span>
                                        <span>{nodeDwellMetricMode === 'latest' ? '总耗时 = 执行 + 等待' : '旧口径不含开始前等待'}</span>
                                    </div>
                                </div>
                            }
                        >
                            {nodeDwellRows.length === 0 ? (
                                <DiagnosisEmptyState text="暂无可计算的相邻节点" />
                            ) : (
                                <NodeDwellFlow
                                    rows={nodeDwellRows}
                                    onDrilldown={(row, nodeScope) => setDrilldownTarget({
                                        source: 'node',
                                        segment: row.nodeCode,
                                        title: `${row.title} · ${nodeScope === 'all' ? '需求范围' : nodeScope === 'included' ? '符合样本' : '不符合样本'}`,
                                        nodeCode: row.nodeCode,
                                        nodeScope,
                                        nodeMode: nodeDwellMetricMode,
                                    })}
                                />
                            )}
                        </SectionCard>
                        {/* 暂时隐藏，保留实现以便恢复。 */}
                        <section style={{ display: 'none' }} className="order-5 flex flex-col gap-6 rounded-[16px] bg-[var(--color-bg-primary,#fff)] p-6 lg:col-span-12">
                            <div className="flex min-w-0 flex-col gap-1">
                                <div className="flex items-center gap-1">
                                    <span className="truncate text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">需求复杂度交付周期</span>
                                    <FormulaHint formula="按信息审查确认的需求复杂度 L1、L2、L3、L4 统计平均交付周期和有效样本数，交付周期及异常样本规则与页面顶部平均交付周期完全一致；未设置复杂度的需求不进入本分组。" />
                                </div>
                                <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">查看 L1–L4 不同需求复杂度的平均交付表现</div>
                            </div>
                            {complexityDeliverySegments.length === 0 ? (
                                <DiagnosisEmptyState text="暂无已完成且已设置复杂度的有效交付样本" />
                            ) : (
                                <DeliverySegmentChart
                                    rows={complexityDeliverySegments}
                                    colors={COMPLEXITY_COLORS}
                                    labelDescriptions={COMPLEXITY_DESCRIPTIONS}
                                    onSelect={(row) => setDrilldownTarget({ source: 'codrive', segment: row.segment, title: `复杂度 ${row.label}` })}
                                />
                            )}
                        </section>
                        {/* 暂时隐藏，保留实现以便恢复。 */}
                        <section style={{ display: 'none' }} className="order-5 flex flex-col gap-6 rounded-[16px] bg-[var(--color-bg-primary,#fff)] p-6 lg:col-span-12">
                            <div className="flex min-w-0 flex-col gap-1">
                                <div className="flex items-center gap-1">
                                    <span className="truncate text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">需求优先级交付周期</span>
                                    <FormulaHint formula="按需求优先级统计平均交付周期和有效样本数，交付周期及异常样本规则与页面顶部平均交付周期完全一致。" />
                                </div>
                                <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">查看 P0、P1、P2、P3 等不同优先级的平均交付表现</div>
                            </div>
                            {priorityDeliverySegments.length === 0 ? (
                                <DiagnosisEmptyState text="暂无优先级交付周期数据" />
                            ) : (
                                <DeliverySegmentChart
                                    rows={priorityDeliverySegments}
                                    colors={PRIORITY_COLORS}
                                    onSelect={(row) => setDrilldownTarget({ source: 'codrive', segment: row.segment, title: `优先级 ${row.label}` })}
                                />
                            )}
                        </section>
                        </div>

                    </>
                )}
                </div>
                </div>
            </div>
            <QualityReviewDrilldownDialog target={qualityReviewDrilldownTarget} filter={filter} onClose={() => setQualityReviewDrilldownTarget(null)} />
            <Dialog open={!!drilldownTarget} onOpenChange={(open) => { if (!open) setDrilldownTarget(null); }}>
                <Dialog.Content
                    title={`${drilldownTarget?.title ?? ''}明细`}
                    type="lg"
                    withCloseButton
                    styles={{
                        content: {
                            width: 'min(1240px, calc(100vw - 32px))',
                            maxWidth: 'min(1240px, calc(100vw - 32px))',
                            top: 24,
                        },
                        body: {
                            padding: 0,
                            display: 'flex',
                            maxHeight: 'calc(100vh - 140px)',
                            minHeight: 0,
                            flexDirection: 'column',
                            overflow: 'hidden',
                        },
                    }}
                >
                    <Dialog.Body className="flex min-h-0 flex-1 flex-col px-6 pb-6">
                        {drilldownTarget?.source === 'codrive' && isCodriveDetailsError && <div className="mb-3 flex items-center justify-between gap-3" role="alert"><span>明细加载失败或请求超时，请重试。</span><Button size="sm" onClick={() => void refetchCodriveDetails()}>重新加载</Button></div>}
                        {drilldownTarget?.source === 'throughput' && isThroughputDetailsError && <div className="mb-3 flex items-center justify-between gap-3" role="alert"><span>需求明细加载失败或请求超时，请重试。</span><Button size="sm" onClick={() => void refetchThroughputDetails()}>重新加载</Button></div>}
                        <div className="mb-3 flex justify-end"><Button size="sm" loading={isExportingDetails} disabled={isDrilldownFetching || !drilldownTotal} onClick={() => void exportDrilldown()}>导出 Excel（全部明细）</Button></div>
                        <div className="mb-3 shrink-0 text-[12px] text-[var(--app-text-muted)]">
                            {drilldownTarget?.source === 'throughput'
                                ? `${drilldownTarget.throughputMetric === 'completed' ? '按需求完成时间统计状态为已完成的需求' : '按需求创建时间统计全部状态的需求'}，与表中对应数量使用相同的空间、业务线及日期范围。一级业务线包含下级汇总；不受需求范围和异常排除影响。`
                                : drilldownTarget?.description ? `${drilldownTarget.description} 展示当前筛选条件下参与计算的全部有效需求样本。` : drilldownTarget?.source === 'node'
                                ? drilldownTarget.nodeScope === 'all'
                                    ? '展示该节点统计使用的候选需求母集，并标明每条需求是否符合节点样本口径。'
                                    : drilldownTarget.nodeScope === 'included'
                                      ? '展示纳入该节点平均停留时长计算的有效样本；数量与节点汇总中的“符合”一致。'
                                      : '展示候选母集中未纳入该节点计算的需求及具体排除原因。'
                                : drilldownTarget?.source === 'excluded'
                                ? '展示当前筛选范围内全部未纳入 Codrive 交付周期计算的样本及原因。'
                                : drilldownTarget?.source === 'business'
                                  ? drilldownTarget.businessScope === 'completed'
                                    ? '与汇总分子一致：展示该业务线全部状态为已完成且有完成时间的需求，不受页面日期范围影响。'
                                    : '与汇总分母一致：展示该业务线全部需求，不受页面日期范围影响；数据矛盾记录优先展示。'
                                : drilldownTarget?.source === 'meegle'
                                  ? '按交付周期倒序展示前 50 条。交付周期 = 需求完成时间 - 需求创建时间。'
                                  : '按交付周期倒序展示全部样本。产品需求从需求设计节点开始时间计算至需求完成时间，快速优化从需求开发节点开始时间计算至需求完成时间。'}
                        </div>
                        {drilldownTarget?.source === 'throughput' && throughputDetails && !isThroughputDetailsError ? (
                            <div className="mb-3 shrink-0 rounded-lg bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-3 py-2" aria-label="需求明细总数">
                                <div className="text-[11px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">当前口径总数</div>
                                <div className="mt-1 text-[18px] font-semibold tabular-nums text-[var(--color-text-text-primary,var(--app-text))]">{drilldownTotal}</div>
                            </div>
                        ) : drilldownTarget?.source !== 'throughput' && drilldownTotal > 0 ? (
                            <div className="mb-3 grid shrink-0 grid-cols-3 gap-3" aria-label="明细异常摘要">
                                <div className="rounded-lg bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-3 py-2">
                                    <div className="text-[11px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">当前口径总数</div>
                                    <div className="mt-1 text-[18px] font-semibold tabular-nums text-[var(--color-text-text-primary,var(--app-text))]">{drilldownTotal}</div>
                                </div>
                                <div className="rounded-lg bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-3 py-2">
                                    <div className="text-[11px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">本页异常</div>
                                    <div className="mt-1 text-[18px] font-semibold tabular-nums" style={{ color: drilldownIssueCount > 0 ? TONE.danger.fg : TONE.success.fg }}>{drilldownIssueCount}</div>
                                </div>
                                <div className="rounded-lg bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-3 py-2">
                                    <div className="text-[11px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">{drilldownTarget?.source === 'node' ? '本页最长节点耗时' : '本页最长周期'}</div>
                                    <div className="mt-1 text-[18px] font-semibold tabular-nums text-[var(--color-text-text-primary,var(--app-text))]">{drilldownMaxDays == null ? '-' : formatDays(drilldownMaxDays)}</div>
                                </div>
                            </div>
                        ) : null}
                        <DataTable<DeliveryCycleDetailItem>
                            className="min-h-0 flex-1 overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-bg-primary,#fff)]"
                            tableClassName="text-[13px] leading-[1.3] [&_thead_th]:!bg-[var(--color-bg-secondary,#fafafa)]"
                            bodyClassName="min-h-0 flex-1 overflow-auto"
                            data={pagedDrilldownRows}
                            columns={drilldownColumns}
                            getRowId={(row) => row.story_id || row.story_key || `${row.story_name}-${row.create_at}`}
                            loading={isDrilldownFetching}
                            loadingVariant="skeleton"
                            empty={drilldownTarget?.source === 'throughput' ? isThroughputDetailsError ? <div /> : <EmptyState /> : <DiagnosisEmptyState text={drilldownTarget?.source === 'excluded' || drilldownTarget?.source === 'node' ? '暂无数据' : '暂无样本明细'} />}
                            bordered={false}
                            minTableWidth={900}
                            maxBodyHeight="calc(100vh - 330px)"
                        />
                        {drilldownTotal > 0 ? (
                            <div className="flex items-center justify-between px-0 pb-0 pt-4">
                                <Pagination
                                    total={drilldownTotal}
                                    current={safeDrilldownPage}
                                    pageSize={DRILLDOWN_PAGE_SIZE}
                                    showTotal={(t) => `共 ${t} 条${drilldownTarget?.source === 'throughput' ? '需求' : '样本'}`}
                                    showQuickJumper
                                    hideOnSinglePage
                                    onChange={(page) => setDrilldownPage(page)}
                                />
                            </div>
                        ) : null}
                    </Dialog.Body>
                </Dialog.Content>
            </Dialog>
        </div>
    );
}

export default MetricsPage;
