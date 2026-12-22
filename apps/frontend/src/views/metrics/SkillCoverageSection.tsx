import { useState } from 'react';
import type { MetricsFilter } from '@/api/metricsApi';
import { SkillCoverageDrilldownDialog } from './SkillCoverageDrilldownDialog';
import { Button } from '@gate/gate-ui';
import { FormulaHint } from './FormulaHint';
import { METRIC_EXPLANATIONS } from './metricExplanations';
import { MetricLabel } from './MetricLabel';
import { Bar, BarChart, CartesianGrid, LabelList, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { IconRoute as Workflow, IconCircleCheck as CircleCheck } from '@/ui/icons';
import { EmptyState } from '@/ui/EmptyState';
import { coverageDifference, coveragePercent, type SkillCoverageMetrics } from './metricsSkillCoverage';
import { MetricsCard, MetricsChartMount, MetricsKpiStrip } from './MetricsLayout';
import { useMetricsChartAnimation } from './metricsMotion';
import { METRICS_CHART_COLORS, METRICS_CHART_TICK, METRICS_CHART_TOOLTIP_STYLE } from './metricsChartTheme';
import styles from './MetricsPage.module.css';

export function SkillCoverageSection({ metrics, filter }: { metrics?: SkillCoverageMetrics; filter: MetricsFilter }) {
    const [showDetails, setShowDetails] = useState(false);
    const chartAnimation = useMetricsChartAnimation();
    if (!metrics) return <MetricsCard title="整体 Skill / Agent 覆盖"><EmptyState /></MetricsCard>;
    const { summary, current, previous } = metrics;
    const points = metrics.trend.map(point => ({ ...point,
        coverage: point.totalTasks ? point.coveredTasks / point.totalTasks * 100 : null,
        success: point.runs ? point.successfulRuns / point.runs * 100 : null }));
    const comparisons = [
        { label: '整体覆盖', previous: coveragePercent(previous.coveredTasks, previous.totalTasks), current: coveragePercent(current.coveredTasks, current.totalTasks), delta: coverageDifference(current.coveredTasks,current.totalTasks,previous.coveredTasks,previous.totalTasks) },
        { label: '执行成功率', previous: coveragePercent(previous.successfulRuns, previous.runs), current: coveragePercent(current.successfulRuns,current.runs), delta: coverageDifference(current.successfulRuns,current.runs,previous.successfulRuns,previous.runs) },
        { label: '使用了 Skill / Agent 的交付型任务数', previous: previous.coveredTasks, current: current.coveredTasks, delta: current.coveredTasks - previous.coveredTasks },
        { label: '交付型任务总数', previous: previous.totalTasks, current: current.totalTasks, delta: current.totalTasks - previous.totalTasks },
    ];
    return <section className={styles.group} aria-label="整体SkillAgent覆盖">
        <MetricsCard
            plain
            title="结果二 · 整体 Skill / Agent 覆盖"
            desc="整体覆盖率 = 使用了 Skill 或 Agent 的交付型任务数 / 交付型任务总数；执行成功率 = 执行成功且回传材料被采纳的次数 / 执行总次数。"
            extra="目标：整体覆盖 ≥40% · 执行成功率 ≥80%"
        >
            <MetricsKpiStrip
                aria-label="Skill / Agent 覆盖结果数据"
                items={[
                    {
                        key: 'coverage',
                        label: '整体 Skill / Agent 覆盖',
                        labelSuffix: <FormulaHint formula={METRIC_EXPLANATIONS['整体 Skill / Agent 覆盖']} label="整体 Skill / Agent 覆盖计算逻辑" />,
                        value: coveragePercent(summary.coveredTasks, summary.totalTasks),
                        icon: <button type="button" aria-label="查看整体 Skill / Agent 覆盖明细" className="flex cursor-pointer border-0 bg-transparent p-0 text-inherit" onClick={() => setShowDetails(true)}><Workflow size={16} stroke={1.5} /></button>,
                        detail: `目标 ≥40% · 已使用 ${summary.coveredTasks} / 交付型任务 ${summary.totalTasks}（已完成需求）`,
                        footer: <Button type="text" size="xs" onClick={() => setShowDetails(true)}>查看明细</Button>,
                    },
                    {
                        key: 'success',
                        label: '执行成功率',
                        labelSuffix: <FormulaHint formula={METRIC_EXPLANATIONS['执行成功率']} label="执行成功率计算逻辑" />,
                        value: coveragePercent(summary.successfulRuns, summary.runs),
                        icon: <CircleCheck size={16} stroke={1.5} />,
                        detail: `目标 ≥80% · 成功且采纳 ${summary.successfulRuns} / 执行 ${summary.runs}`,
                    },
                ]}
            />
            <p className={styles.cardNote}>仅统计已完成需求中，需求方案设计、UI设计、需求开发、需求测试节点下的任务。覆盖按任务去重，需有执行及有效产物回写；未开始的排队记录不计执行次数。采纳沿用平台近似口径：执行成功且存在有效 FINAL 终稿。非需求类任务不纳入。</p>
        </MetricsCard>
        <div className={styles.grid2}>
            <MetricsCard title={<MetricLabel label="覆盖与成功率趋势（按月 · 分组柱）" />} desc="按需求完成月份分组 · 覆盖按任务统计，成功率按执行次数统计">
                {points.length ? <div className="h-[240px]" role="img" aria-label={points.map(p=>`${p.month}：覆盖 ${p.coverage?.toFixed(1) ?? '无样本'}%，成功率 ${p.success?.toFixed(1) ?? '无样本'}%`).join('；')}>
                    <MetricsChartMount><ResponsiveContainer width="100%" height="100%"><BarChart data={points} margin={{top:20,right:12,bottom:0,left:0}} barGap={4}>
                        <CartesianGrid vertical={false} stroke={METRICS_CHART_COLORS.grid} />
                        <XAxis dataKey="month" tick={METRICS_CHART_TICK} axisLine={false} tickLine={false} />
                        <YAxis domain={[0,100]} tickFormatter={value=>`${value}%`} tick={METRICS_CHART_TICK} axisLine={false} tickLine={false} width={40} />
                        <Tooltip contentStyle={METRICS_CHART_TOOLTIP_STYLE} cursor={{ fill: 'var(--color-bg-secondary)' }} formatter={(value,name)=>[`${Number(value).toFixed(1)}%`,name]} />
                        <ReferenceLine y={40} stroke={METRICS_CHART_COLORS.alert} strokeDasharray="5 5" />
                        {points.some(p=>p.coverage!=null) && <Bar dataKey="coverage" name="整体覆盖" fill={METRICS_CHART_COLORS.primary} maxBarSize={24} radius={[4,4,0,0]} {...chartAnimation}><LabelList dataKey="coverage" position="top" fontSize={11} fill="var(--color-text-text-secondary)" formatter={value=>value==null?'':Number(value).toFixed(1)} /></Bar>}
                        {points.some(p=>p.success!=null) && <Bar dataKey="success" name="执行成功率" fill={METRICS_CHART_COLORS.secondary} maxBarSize={24} radius={[4,4,0,0]} {...chartAnimation}><LabelList dataKey="success" position="top" fontSize={11} fill="var(--color-text-text-secondary)" formatter={value=>value==null?'':Number(value).toFixed(1)} /></Bar>}
                    </BarChart></ResponsiveContainer></MetricsChartMount>
                </div> : <EmptyState className={`h-[240px] ${styles.chartEmpty}`} />}
                <div className={styles.legend}><span><span className={styles.legendSwatch} style={{ background: METRICS_CHART_COLORS.primary }} />整体覆盖</span><span><span className={styles.legendSwatch} style={{ background: METRICS_CHART_COLORS.secondary }} />执行成功率</span><span><span className={styles.legendLine} style={{ background: METRICS_CHART_COLORS.alert }} />覆盖目标 40%</span></div>
            </MetricsCard>
            <MetricsCard title={<MetricLabel label="覆盖环比（本月对比上月）" />} desc="环比 = 本月 − 上月 · 自然月对比（未结束月份截至当前） · 比率差值单位为百分点（pp）">
                <div className={styles.tableWrap}><table className={`${styles.table} whitespace-nowrap`}>
                    <thead><tr>{['指标',`上月 ${previous.month}`,`本月 ${current.month}`,'环比'].map((name,i)=><th key={name} className={i?'text-right':'text-left'}><MetricLabel label={name} metric={name.startsWith('上月') || name.startsWith('本月') ? '覆盖环比（本月对比上月）' : name} /></th>)}</tr></thead>
                    <tbody>{comparisons.map((row,index)=>{ const positive=typeof row.delta==='number'?row.delta>0:row.delta.startsWith('+'); const negative=typeof row.delta==='number'?row.delta<0:row.delta.startsWith('-');return <tr key={row.label}><td><MetricLabel label={row.label} /></td><td className="text-right">{row.previous}</td><td className="text-right">{row.current}</td><td className={`text-right font-semibold ${index===3?'text-[var(--color-text-text-secondary)]':positive?styles.positive:negative?styles.negative:''}`}>{typeof row.delta==='number'&&row.delta>0?'+':''}{row.delta}</td></tr>;})}</tbody>
                </table></div>
                <p className={styles.cardNote}>“本月”取筛选截止日期所在月，未选日期时取当前月。环比沿用空间与业务线筛选，不受起始日期裁剪；无分母时不计算比率。</p>
            </MetricsCard>
        </div>
        {showDetails && <SkillCoverageDrilldownDialog key={JSON.stringify(filter)} filter={filter} onClose={() => setShowDetails(false)} />}
    </section>;
}
