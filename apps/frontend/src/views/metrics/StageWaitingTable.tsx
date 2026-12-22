import type { CSSProperties } from 'react';
import { MetricLabel } from './MetricLabel';
import { EmptyState } from '@/ui/EmptyState';
import { buildStageWaitingRows, type StageWaitingMetric } from './metricsStageWaiting';
import { MetricsCard } from './MetricsLayout';
import { METRICS_CHART_COLORS } from './metricsChartTheme';
import styles from './MetricsPage.module.css';

const WAITING_COLOR = METRICS_CHART_COLORS.highlight;
const EXECUTION_COLOR = METRICS_CHART_COLORS.primary;

export function StageWaitingTable({ stages, formula, onSelect }: {
    stages?: StageWaitingMetric[];
    formula: string;
    onSelect: (stage: StageWaitingMetric) => void;
}) {
    const rows = buildStageWaitingRows(stages);
    return <section className={styles.group} aria-label="阶段周期与等待">
        <h2 className={styles.groupTitle}>过程抓手 · 压等待、治长尾</h2>
        <div className={styles.callout}>
            <div>仅统计产品需求。阶段周期按同一批产品需求切分端到端交付区间，阶段平均周期合计应与产品需求平均交付周期基本一致。优先压等待。</div>
            <div>{formula}</div>
        </div>
        <MetricsCard
            title={<MetricLabel label="阶段 · 周期与等待" />}
            desc="平均周期 = 平均等待时长 + 平均执行时长 · 等待占比 = 平均等待时长 / 阶段平均周期 · 单位：天"
            extra={<div className={styles.legend} aria-label="时间结构图例">
                <span><span className={styles.legendSwatch} style={{ background: WAITING_COLOR }} />等待</span>
                <span><span className={styles.legendSwatch} style={{ background: EXECUTION_COLOR }} />执行</span>
            </div>}
        >
            {rows.length ? <div className={styles.tableWrap}><table aria-label="各阶段周期与等待" className={`${styles.table} min-w-[680px] whitespace-nowrap`}>
                <thead><tr>
                    {['阶段', '平均周期', '等待时长', '执行时长', '等待占比', ''].map((label, index) => <th key={`${label}-${index}`} className={index > 0 && index < 5 ? 'text-right' : 'text-left'}>{label ? <MetricLabel label={label} metric={label === '平均周期' ? '阶段平均周期' : label === '等待时长' ? '其中等待' : label} /> : null}</th>)}
                </tr></thead>
                <tbody>{rows.map((row, rowIndex) => <tr key={row.nodeCode}>
                    <td><button type="button" disabled={!row.count} className="cursor-pointer border-0 bg-transparent p-0 text-left text-inherit hover:underline disabled:cursor-default" onClick={() => onSelect(row)}>{row.title}</button></td>
                    <td className="text-right">{row.cycleDays?.toFixed(2) ?? '—'}</td>
                    <td className="text-right">{row.waitingDays?.toFixed(2) ?? '—'}</td>
                    <td className="text-right">{row.executionDays?.toFixed(2) ?? '—'}</td>
                    <td className="text-right">{row.waitingShare == null ? '—' : `${(row.waitingShare * 100).toFixed(0)}%`}</td>
                    <td className="w-[34%] min-w-[180px]">{row.cycleDays == null || row.waitingBarPercent == null || row.executionBarPercent == null ? <span className="text-[var(--color-text-text-secondary)]">—</span> : <div className="flex h-2" role="img" aria-label={`${row.title}平均周期 ${row.cycleDays.toFixed(2)} 天，等待 ${row.waitingDays?.toFixed(2)} 天，执行 ${row.executionDays?.toFixed(2)} 天，${row.count} 个样本`} title={`平均周期 ${row.cycleDays.toFixed(2)} 天 · 等待 ${row.waitingDays?.toFixed(2)} 天 · 执行 ${row.executionDays?.toFixed(2)} 天 · 有效样本 ${row.count} 个`}>
                        <div className={`flex h-full gap-0.5 overflow-hidden rounded-full ${styles.barGrow}`} style={{ width: `${row.barPercent}%`, '--bar-delay': `${rowIndex * 40}ms` } as CSSProperties}>
                            <div className="h-full" style={{ width: `${row.waitingShare! * 100}%`, background: WAITING_COLOR }} />
                            <div className="h-full flex-1" style={{ background: EXECUTION_COLOR }} />
                        </div>
                    </div>}</td>
                </tr>)}</tbody>
            </table></div> : <EmptyState />}
            <p className={styles.cardNote}>各阶段使用同一时间比例，等待与执行相加为总时长。点击阶段查看明细。各阶段使用同一批有效交付需求；缺少阶段节点时该阶段按 0 天计入，避免不同分母导致阶段合计失真。缺少节点开始时间时执行记为 0，整个阶段区间计为等待。</p>
        </MetricsCard>
    </section>;
}
