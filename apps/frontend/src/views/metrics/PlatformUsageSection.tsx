import { Button, Skeleton } from '@gate/gate-ui';
import { usePlatformUsageQuery, type MetricsFilter } from '@/api/metricsApi';
import { MetricsCard, MetricsKpiStrip } from './MetricsLayout';
import styles from './MetricsPage.module.css';
import { RequirementNavIcon } from '@/components/icons/RequirementNavIcon';
import { RequirementUserPlaceholderIcon } from '@/views/requirement-lifecycle/RequirementUserPlaceholderIcon';
import { RequirementStatusIcon } from '@/views/requirement-lifecycle/RequirementStatusIcon';

export function PlatformUsageSection({ filter }: { filter: MetricsFilter }) {
    const usageQuery = usePlatformUsageQuery(filter);
    const { isLoading, isFetching, isError, refetch } = usageQuery;
    const data = isError ? undefined : usageQuery.data;
    const cards = [
        { label: '平台使用人数', value: data ? (data.activityAvailable ? data.activeUsers : '不可用') : '—', detail: '所选范围内有实际操作记录的去重人数', icon: <RequirementUserPlaceholderIcon size={16} /> },
        { label: '创建需求数', value: data?.total.created ?? '—', detail: '所选时间范围内创建的需求总数', icon: <RequirementNavIcon className="!size-4" /> },
        { label: '完成需求数', value: data?.total.completed ?? '—', detail: '所选时间范围内完成的需求总数', icon: <RequirementStatusIcon status="completed" /> },
    ];

    return (
        <MetricsCard
            aria-label="平台使用与需求吞吐"
            plain
            title="平台使用与需求吞吐"
            desc="创建需求数按需求创建时间统计，完成需求数按需求完成时间统计，日期范围包含起止日；沿用空间、业务线与日期筛选，不受“已完成需求 / 全部需求”和“排除异常”影响。"
        >
            {isError && (
                <div role="alert" className={`${styles.callout} flex flex-wrap items-center justify-between gap-3`}>
                    <span>平台使用与需求吞吐加载失败</span>
                    <Button type="secondary" size="xs" disabled={isFetching} onClick={() => void refetch()}>重试</Button>
                </div>
            )}
            <MetricsKpiStrip
                aria-label="平台使用与需求吞吐总览"
                aria-busy={isLoading}
                items={cards.map((card) => ({
                    key: card.label,
                    label: card.label,
                    value: isLoading ? <Skeleton h={24} w={64} radius={6} /> : card.value,
                    detail: card.detail,
                    icon: card.icon,
                }))}
            />
            {data?.activityNote && <p className={styles.cardNote}>{data.activityNote}</p>}
        </MetricsCard>
    );
}
