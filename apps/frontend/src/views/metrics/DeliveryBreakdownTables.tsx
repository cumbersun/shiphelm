import { MetricLabel } from './MetricLabel';
import { useEffect, useState } from 'react';
import type { BusinessDeliveryMetric, DeliveryCycleSegmentMetric, PlatformUsageResponse, RequirementThroughputMetricType } from '@/api/metricsApi';
import { EmptyState } from '@/ui/EmptyState';
import { IconArrowDown as ArrowDown, IconArrowUp as ArrowUp, IconArrowsSort as ArrowUpDown, IconChevronDown as ChevronDown, IconChevronRight as ChevronRight } from '@/ui/icons';
import { buildVisibleBusinessTargetRows, buildFormRows, type BusinessTargetSort } from './metricsDeliveryBreakdowns';
import { FormulaHint } from './FormulaHint';
import { METRIC_EXPLANATIONS } from './metricExplanations';
import { Tag } from '@/ui/Tag';
import { MetricsCard } from './MetricsLayout';
import styles from './MetricsPage.module.css';

const businessSortKeys: Record<string, BusinessTargetSort['key']> = {
    '创建需求数': 'created',
    '完成需求数': 'completed',
    '平均周期': 'days',
};

export function DeliveryBreakdownTables({ forms, businesses, businessSelected, businessLoading, throughput, throughputLoading, onSelect, onSelectThroughput }: {
    forms?: DeliveryCycleSegmentMetric[];
    businesses?: BusinessDeliveryMetric[];
    businessSelected: boolean;
    businessLoading: boolean;
    throughput?: PlatformUsageResponse;
    throughputLoading?: boolean;
    onSelect: (segment: string, title: string, businessId?: string) => void;
    onSelectThroughput?: (metric: RequirementThroughputMetricType, title: string, businessId: string) => void;
}) {
    const [expandedIds, setExpandedIds] = useState<string[]>([]);
    const [sort, setSort] = useState<BusinessTargetSort>({ key: 'days', direction: 'desc' });
    useEffect(() => setExpandedIds([]), [businesses, businessSelected]);
    const rows = buildVisibleBusinessTargetRows(businesses, expandedIds, sort, throughputLoading ? undefined : throughput);
    const cell = 'text-right';
    const days = (value: number | null) => value == null ? '—' : value.toFixed(2);
    const delta = (value: number | null) => value == null ? '—' : `${value > 0 ? '+' : ''}${value.toFixed(2)}`;
    const tone = (status: string) => status === '暂无数据' ? 'text-[var(--color-text-text-secondary)]' : status === '达标' ? styles.positive : status === '略超' ? styles.caution : styles.negative;
    const statusTone = (status: string) => status === '暂无数据' ? 'muted' : status === '达标' ? 'success' : status === '略超' ? 'warning' : 'p0';
    const action = 'cursor-pointer border-0 bg-transparent p-0 text-left text-inherit hover:underline disabled:cursor-default';
    const headers = (labels: string[], sticky = false) => <thead><tr>{labels.map((label, index) => {
        const key = sticky ? businessSortKeys[label] : undefined;
        const active = key === sort.key;
        const SortIcon = active ? sort.direction === 'asc' ? ArrowUp : ArrowDown : ArrowUpDown;
        return <th key={label} aria-sort={key ? active ? sort.direction === 'asc' ? 'ascending' : 'descending' : 'none' : undefined} className={`${sticky ? 'sticky top-0 z-10' : ''} ${index ? 'text-right' : 'text-left'}`}>
            {key ? <span className="inline-flex items-center gap-1">
                <button type="button" aria-label={label} title={`按${label}${active && sort.direction === 'desc' ? '升序' : '降序'}排列`} className="inline-flex cursor-pointer items-center gap-1 rounded border-0 bg-transparent p-0 [font:inherit] text-inherit hover:text-[var(--color-text-text-primary,#070808)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2" onClick={() => setSort(current => ({ key, direction: current.key === key && current.direction === 'desc' ? 'asc' : 'desc' }))}>
                    {label}<SortIcon size={12} aria-hidden="true" className={active ? 'text-[var(--color-icon-icon-primary,var(--color-text-text-primary,#070808))]' : ''} />
                </button>
                <FormulaHint formula={METRIC_EXPLANATIONS[label]} label={`${label}计算逻辑`} />
            </span> : <MetricLabel label={label} />}
        </th>;
    })}</tr></thead>;
    return <>
        <MetricsCard aria-label="需求形态交付周期" title={<MetricLabel label="需求形态 · 交付周期" />} desc="产品需求 vs 快速优化 · 按模板分组 · 对照目标 15.3 天">
            <div className={styles.tableWrap}><table className={`${styles.table} whitespace-nowrap`}>
                {headers(['形态', '样本', '平均周期', 'P50', 'P80', '相对目标'])}
                <tbody>{buildFormRows(forms).map(row => <tr key={row.segment}>
                    <td><button type="button" className={action} disabled={!row.count} onClick={() => onSelect(row.segment, row.label)}>{row.label}</button></td>
                    <td className={cell}>{row.count}</td>
                    {[row.avgDays, row.p50Days, row.p80Days].map((value, index) => <td key={index} className={cell}>{days(value)}</td>)}
                    <td className={`${cell} font-semibold ${row.delta == null || row.delta === 0 ? '' : row.delta > 0 ? styles.negative : styles.positive}`}>{delta(row.delta)}</td>
                </tr>)}</tbody>
            </table></div>
            <p className={styles.cardNote}>单位：天。产品需求从设计节点开始、快速优化从开发节点开始，计算至需求完成时间；点击形态查看有效样本。</p>
        </MetricsCard>
        {!businessSelected && <MetricsCard className={styles.span2} aria-label="业务线交付周期基线对比" title={<MetricLabel label="业务线 · 交付周期" />} desc="相对基线 = 该业务线平均周期 − 15.3 天 · 展示全部一级业务线（含下级汇总），展开查看二级业务线">
            {businessLoading ? <div className="py-8 text-center text-[12px] text-[var(--color-text-text-secondary)]" role="status">加载中…</div> : rows.length ? <>
                <div className="max-h-[420px] overflow-auto" role="region" aria-label="业务线交付周期列表" tabIndex={0}><table className={`${styles.table} whitespace-nowrap`}>
                    {headers(['业务线', '创建需求数', '完成需求数', '平均周期', '相对基线', '状态'], true)}
                    <tbody>{rows.map(row => <tr key={row.businessId} className={row.depth ? styles.rowEnter : undefined}>
                        <td><div className="flex items-center gap-2" style={{ paddingInlineStart: row.depth * 24 }}>
                            {row.depth === 0 && !!row.children?.length ? <button type="button" className="flex cursor-pointer items-center border-0 bg-transparent p-1 text-inherit" aria-label={`${expandedIds.includes(row.businessId) ? '收起' : '展开'} ${row.businessName}`} aria-expanded={expandedIds.includes(row.businessId)} onClick={() => setExpandedIds(ids => ids.includes(row.businessId) ? ids.filter(id => id !== row.businessId) : [...ids, row.businessId])}>{expandedIds.includes(row.businessId) ? <ChevronDown size={14} /> : <ChevronRight size={14} />}</button> : <span className="w-[22px] shrink-0" />}
                            <button type="button" className={action} disabled={row.days == null} title={`查看 ${row.businessName} 的交付周期有效样本`} aria-label={`${row.businessName}，查看交付周期有效样本`} onClick={() => onSelect('all', `${row.businessName} · 交付周期有效样本`, row.businessId)}>{row.businessName}</button>
                            <span className="text-[11px] text-[var(--color-text-text-secondary)]">{row.depth ? '二级' : row.children?.length ? `${row.children.length} 条二级` : ''}</span>
                        </div></td>
                        {(['created', 'completed'] as const).map(metric => {
                            const count = metric === 'created' ? row.createdCount : row.completedCount;
                            const label = metric === 'created' ? '创建需求' : '完成需求';
                            return <td key={metric} className={cell}>{count == null ? '—' : <button type="button" className={action} disabled={!onSelectThroughput} title={`查看 ${row.businessName} 的${label}明细`} aria-label={`${row.businessName} ${label}数 ${count}，查看需求明细`} onClick={() => onSelectThroughput?.(metric, `${row.businessName} · ${label}`, row.businessId)}>{count}</button>}</td>;
                        })}
                        <td className={cell}>{row.days == null ? '—' : <button type="button" className={action} title={`查看 ${row.businessName} 的交付周期有效样本`} aria-label={`${row.businessName} 平均周期 ${days(row.days)} 天，查看交付周期有效样本`} onClick={() => onSelect('all', `${row.businessName} · 交付周期有效样本`, row.businessId)}>{days(row.days)}</button>}</td>
                        <td className={`${cell} font-semibold ${tone(row.status)}`}>{delta(row.delta)}</td>
                        <td className={cell}><Tag variant="status" tone={statusTone(row.status)}>{row.status}</Tag></td>
                    </tr>)}</tbody>
                </table></div>
                <p className={styles.cardNote}>共 {businesses?.length ?? 0} 条一级业务线 · 展开查看二级业务线</p>
            </> : <EmptyState />}
            <p className={styles.cardNote}>≤15.3 天达标；超出基线不超过 10% 为略超；超过 10% 为偏慢。无有效样本显示“—”，不判定达标状态；点击平均周期或有样本的业务线名称查看交付周期有效样本。</p>
            <p className={styles.cardNote}>创建需求数按创建时间统计，完成需求数按完成时间统计；点击数量查看对应需求明细。沿用空间、业务线与日期筛选，不受需求范围和异常排除影响。一级业务线含下级汇总，两层不可再次相加；吞吐数据加载中或不可用时显示“—”。</p>
        </MetricsCard>}
    </>;
}
