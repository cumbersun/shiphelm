import { MetricLabel } from './MetricLabel';
import { Tag } from '@/ui/Tag';
import { EmptyState } from '@/ui/EmptyState';
import type { SkillCoverageMetrics } from './metricsSkillCoverage';
import type { StageWaitingMetric } from './metricsStageWaiting';
import { buildCoverageActions, buildCoverageRoles, buildCoverageStructure } from './metricsCoverageProcess';
import { MetricsCard } from './MetricsLayout';
import styles from './MetricsPage.module.css';

export function CoverageProcessSection({ metrics, stages = [] }: { metrics?: SkillCoverageMetrics; stages?: StageWaitingMetric[] }) {
    if (!metrics?.roles) return <MetricsCard title="Skill / Agent 覆盖 · 过程分析"><EmptyState /></MetricsCard>;
    const roles = buildCoverageRoles(metrics.roles, stages);
    const structure = buildCoverageStructure(metrics.summary);
    const actions = buildCoverageActions(metrics.summary, roles);
    const numeric = 'text-right';
    const status = (label: string) => <Tag variant="status" tone={['达标', '渗透达标', '已全覆盖'].includes(label) ? 'success' : label.startsWith('暂无') ? 'muted' : label === '未达标' ? 'p0' : 'warning'}>{label}</Tag>;
    const headers = (labels: string[], right: number[]) => <thead><tr>{labels.map((label, index) => <th key={label} className={right.includes(index) ? 'text-right' : 'text-left'}><MetricLabel label={label} metric={label === '状态' ? '角色状态' : label} /></th>)}</tr></thead>;
    return <section className={styles.group} aria-label="Skill Agent 覆盖过程分析">
        <h2 className={styles.groupTitle}>过程抓手 · 谁没覆盖、覆盖打在哪</h2>
        <div className={styles.callout}>角色渗透率 = 该角色已使用 Skill / Agent 的交付型任务数 / 该角色交付型任务总数。沿用已完成需求与四类节点范围；有执行及有效产物回写才计覆盖。</div>
        <div className={styles.grid2}>
            <MetricsCard title={<MetricLabel label="角色 · Skill / Agent 渗透" />} desc="优先关注等待排名靠前、渗透未达 40% 的角色 · 等待单位：天">
                <div className={styles.tableWrap}><table className={`${styles.table} whitespace-nowrap`}>
                    {headers(['角色', '渗透', '阶段等待', '状态'], [1, 2, 3])}
                    <tbody>{roles.map(row => <tr key={row.nodeCode}>
                        <td>{row.role}</td>
                        <td className={numeric}>{row.coverage == null ? '—' : `${(row.coverage * 100).toFixed(1)}%`}<div className={styles.cellSub}>{row.coveredTasks} / {row.totalTasks} 个任务</div></td>
                        <td className={numeric}>{row.waitingDays?.toFixed(2) ?? '—'}{row.waitingRank != null && <div className={styles.cellSub}>等待排名 {row.waitingRank}</div>}</td>
                        <td className={numeric}>{status(row.status)}</td>
                    </tr>)}</tbody>
                </table></div>
                <p className={styles.cardNote}>角色按节点映射：需求方案设计→PD、UI设计→UI、需求开发→研发、需求测试→QC。等待引用上方阶段表的有效样本及异常排除规则，不是人员等待，样本量可能与渗透任务数不同。</p>
            </MetricsCard>
            <MetricsCard title={<MetricLabel label="交付型任务结构" />} desc="本窗为当前筛选范围 · 任务数与执行次数分别统计">
                <div className={styles.tableWrap}><table className={styles.table}>
                    {headers(['指标', '本窗', '读法'], [1, 2])}
                    <tbody>{structure.map(row => <tr key={row.label}><td><MetricLabel label={row.label} /></td><td className={numeric}>{row.value}</td><td className="text-right text-[var(--color-text-text-secondary)]">{row.reading}</td></tr>)}</tbody>
                </table></div>
            </MetricsCard>
        </div>
        <MetricsCard title={<MetricLabel label="Skill / Agent 覆盖 · 过程 → 行动 → 回看" />} desc="根据本窗数据生成建议；回看列为后续观察目标，当前状态不代表行动已执行或改善已验证。">
            <div className={styles.tableWrap}><table className={`${styles.table} min-w-[850px]`}>
                {headers(['过程发现', '建议行动', '回看结果', '本窗状态'], [3])}
                <tbody>{actions.map(row => <tr key={row.finding}><td className="w-[30%]">{row.finding}</td><td className="w-[34%]">{row.action}</td><td>{row.review}</td><td className="text-right">{status(row.status)}</td></tr>)}</tbody>
            </table></div>
        </MetricsCard>
    </section>;
}
