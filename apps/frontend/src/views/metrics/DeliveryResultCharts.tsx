import { MetricLabel } from './MetricLabel';
import { useMemo } from 'react';
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import type { DeliveryCycleMetric, DeliveryCycleSegmentMetric } from '@/api/metricsApi';
import { EmptyState } from '@/ui/EmptyState';
import { buildComplexityRows, buildPercentileRows, buildTrendRows, DELIVERY_TARGET_DAYS, type DeliveryTrendPeriod, type DeliveryTrendPoint } from './metricsDeliveryCharts';
import { MetricsCard, MetricsChartMount } from './MetricsLayout';
import { useMetricsChartAnimation } from './metricsMotion';
import { METRICS_CHART_COLORS, METRICS_CHART_TICK, METRICS_CHART_TOOLTIP_STYLE } from './metricsChartTheme';
import styles from './MetricsPage.module.css';

const TREND_SERIES = [
    { key: 'baselineDays', name: '基线', legend: `基线 ${DELIVERY_TARGET_DAYS}`, color: METRICS_CHART_COLORS.alert, dashed: true },
    { key: 'avgDays', name: '平均值', legend: '平均值', color: METRICS_CHART_COLORS.primary },
    { key: 'p50Days', name: 'P50', legend: 'P50', color: METRICS_CHART_COLORS.secondary },
    { key: 'p80Days', name: 'P80', legend: 'P80', color: METRICS_CHART_COLORS.highlight },
] as const;

/** 交付周期趋势、分位数与复杂度分组，作为父级网格的三个单元渲染。 */
export function DeliveryResultCharts({ trend, deliveryCycle, segments, onSelect, onTrendSelect }: {
    onTrendSelect: (point: DeliveryTrendPoint) => void;
    trend?: DeliveryTrendPoint[];
    deliveryCycle?: DeliveryCycleMetric;
    segments?: DeliveryCycleSegmentMetric[];
    onSelect: (segment: string, title: string) => void;
}) {
    const period: DeliveryTrendPeriod = 'week';
    const points = useMemo(() => buildTrendRows(trend, period), [trend, period]);
    const percentileRows = useMemo(() => buildPercentileRows(deliveryCycle), [deliveryCycle]);
    const rows = useMemo(() => buildComplexityRows(segments), [segments]);
    const chartAnimation = useMetricsChartAnimation();
    const days = (value: number | null) => value == null ? '—' : value.toFixed(2);
    const yDomain: [number, (maximum: number) => number] = [0, (maximum: number) => Math.ceil(Math.max(maximum, DELIVERY_TARGET_DAYS) * 1.15)];
    return <>
        <MetricsCard
            aria-label="交付周期趋势"
            title={<MetricLabel label="交付周期趋势（按周 · 折线）" metric="交付周期趋势" />}
            desc="按完成时间分组 · 单位：天 · 每个节点统计周一至周日完整自然周 · 点击节点查看明细"
        >
            {points.length ? <div className="h-[240px]" role="img" aria-label={points.map(point => `${point.label}：平均 ${point.avgDays} 天，P50 ${point.p50Days} 天，P80 ${point.p80Days} 天，${point.count} 个样本`).join('；')}>
                <MetricsChartMount><ResponsiveContainer width="100%" height="100%">
                    <LineChart data={points} margin={{ top: 12, right: 12, bottom: 0, left: 0 }} onClick={(state) => {
                        const chartState = state as { activePayload?: Array<{ payload?: unknown }> } | undefined;
                        const payload = chartState?.activePayload?.[0]?.payload as DeliveryTrendPoint | undefined;
                        if (payload) onTrendSelect(payload);
                    }}>
                        <CartesianGrid vertical={false} stroke={METRICS_CHART_COLORS.grid} />
                        <XAxis dataKey="label" tick={METRICS_CHART_TICK} axisLine={false} tickLine={false} minTickGap={20} />
                        <YAxis domain={yDomain} tick={METRICS_CHART_TICK} axisLine={false} tickLine={false} width={34} />
                        <Tooltip contentStyle={METRICS_CHART_TOOLTIP_STYLE} formatter={(value, name) => [`${Number(value).toFixed(2)} 天`, name]} labelFormatter={(label, payload) => `${label} · ${payload?.[0]?.payload?.count ?? 0} 个样本`} />
                        {TREND_SERIES.map((series) => (
                            <Line
                                key={series.key}
                                type="monotone"
                                dataKey={series.key}
                                name={series.name}
                                stroke={series.color}
                                strokeWidth={2}
                                strokeDasharray={'dashed' in series ? '5 5' : undefined}
                                dot={{ r: series.key === 'avgDays' ? 3 : 2 }}
                                activeDot={{ r: 5 }}
                                {...chartAnimation}
                            />
                        ))}
                    </LineChart>
                </ResponsiveContainer></MetricsChartMount>
            </div> : <EmptyState className={`h-[240px] ${styles.chartEmpty}`} />}
            <div className={styles.legend}>
                {TREND_SERIES.map((series) => <span key={series.key}><span className={styles.legendLine} style={{ background: series.color }} />{series.legend}</span>)}
            </div>
        </MetricsCard>
        <MetricsCard
            aria-label="交付周期分位数"
            title={<MetricLabel label="交付周期分位数（折线）" metric="交付周期趋势" />}
            desc="横坐标为分位数 · 纵坐标为交付周期 · 单位：天"
        >
            {percentileRows.length ? <div className="h-[268px]" role="img" aria-label="交付周期 P10 至 P90 分位数图">
                <MetricsChartMount><ResponsiveContainer width="100%" height="100%">
                    <LineChart data={percentileRows} margin={{ top: 12, right: 12, bottom: 0, left: 0 }}>
                        <CartesianGrid vertical={false} stroke={METRICS_CHART_COLORS.grid} />
                        <XAxis dataKey="label" tick={METRICS_CHART_TICK} axisLine={false} tickLine={false} />
                        <YAxis domain={yDomain} tick={METRICS_CHART_TICK} axisLine={false} tickLine={false} width={34} />
                        <Tooltip contentStyle={METRICS_CHART_TOOLTIP_STYLE} formatter={(value) => [`${Number(value).toFixed(2)} 天`, '交付周期']} />
                        <Line type="monotone" dataKey="days" name="交付周期" stroke={METRICS_CHART_COLORS.primary} strokeWidth={2} dot={{ r: 3 }} activeDot={{ r: 5 }} {...chartAnimation} />
                    </LineChart>
                </ResponsiveContainer></MetricsChartMount>
            </div> : <EmptyState className={`h-[268px] ${styles.chartEmpty}`} />}
        </MetricsCard>
        <MetricsCard
            aria-label="不同类型需求交付周期"
            title={<MetricLabel label="不同类型需求 · 交付周期" />}
            desc={`按复杂度 L1–L4 / 其他分组 · 对照目标 ${DELIVERY_TARGET_DAYS} 天 · 相对目标 = 平均周期 − ${DELIVERY_TARGET_DAYS}`}
        >
            <div className={styles.tableWrap}>
                <table className={`${styles.table} whitespace-nowrap text-left`}>
                    <thead><tr>{['需求类型', '样本', '平均周期', 'P50', 'P80', '相对目标'].map(label => <th key={label}><MetricLabel label={label} /></th>)}</tr></thead>
                    <tbody>{rows.map(row => <tr key={row.segment}>
                        <td><button type="button" disabled={!row.count} className="cursor-pointer border-0 bg-transparent p-0 text-left text-inherit disabled:cursor-default hover:underline" onClick={() => onSelect(row.segment, row.label)}>{row.label}</button>{row.smallSample && <span className={`ml-2 text-[11px] ${styles.caution}`} title="样本少于 30 个，结果仅供参考">N&lt;30</span>}</td>
                        <td>{row.count}</td>
                        {[row.avgDays, row.p50Days, row.p80Days].map((value, index) => <td key={index}>{days(value)}</td>)}
                        <td className={`font-semibold ${row.delta == null || row.delta === 0 ? '' : row.delta > 0 ? styles.negative : styles.positive}`}>{row.delta == null ? '—' : `${row.delta > 0 ? '+' : ''}${days(row.delta)}`}</td>
                    </tr>)}</tbody>
                </table>
            </div>
            <p className={styles.cardNote}>单位：天。点击需求类型查看有效样本；未设置或无法识别复杂度的有效样本归入其他，样本合计与总体一致；总体平均周期按各组样本数加权。</p>
        </MetricsCard>
    </>;
}
