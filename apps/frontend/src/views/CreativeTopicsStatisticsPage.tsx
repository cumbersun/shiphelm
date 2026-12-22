import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { useState, type ReactNode } from 'react';
import { Avatar } from '@gate/gate-ui';
import funnelHalo from '@/assets/creative-statistics-funnel-halo.svg';
import {
    FUNCTION_CATEGORY_TONE,
    useVibeShareStatisticsQuery,
    useVibeShareTopicsQuery,
    type VibeShareFunction,
    type VibeShareFunnelStage,
    type VibeShareStatisticsFunction,
    type VibeShareTopic,
} from '@/api/vibeShareApi';
import { EmptyState } from '@/ui/EmptyState';
import { PageHeader } from '@/ui/PageHeader';
import { Tag } from '@/ui/Tag';
import frameStyles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import styles from './CreativeTopicsStatisticsPage.module.css';
function TeamsIcon() {
    return (
        <svg width="18" height="18" viewBox="0 0 18 18" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path d="M7.50027 1.9575C9.63347 1.9575 11.3631 3.68709 11.3631 5.82029C11.3631 6.66521 11.0903 7.44568 10.6306 8.08055C12.7384 9.20181 14.1756 11.4191 14.1756 13.9751V15.4751H12.825V13.9751C12.825 11.653 11.3379 9.67766 9.26175 8.94993C9.02998 8.86868 8.86044 8.66766 8.81937 8.42552C8.77835 8.18342 8.87202 7.93775 9.064 7.78465C9.64323 7.32276 10.0125 6.61509 10.0125 5.82029C10.0125 4.43268 8.88789 3.30809 7.50027 3.30809C6.11266 3.30809 4.98807 4.43268 4.98807 5.82029C4.98807 6.61514 5.35696 7.32362 5.93582 7.78538C6.12756 7.93851 6.22144 8.18357 6.18045 8.42552C6.13938 8.66763 5.96981 8.86867 5.73807 8.94993C3.66228 9.67782 2.17557 11.6532 2.17557 13.9751V15.4751H0.824982V13.9751C0.824982 11.4193 2.26156 9.20118 4.36917 8.07981C3.90995 7.44493 3.63748 6.6647 3.63748 5.82029C3.63748 3.68709 5.36707 1.9575 7.50027 1.9575ZM15.7268 8.97703C16.5791 10.2432 17.0342 11.7354 17.0342 13.2617V15.1755H15.6844V13.2617C15.6844 12.0039 15.3093 10.7741 14.607 9.73069L15.7268 8.97703ZM12.8968 2.68772C13.7741 3.23473 14.3601 4.21072 14.3601 5.32371C14.36 6.43655 13.774 7.41201 12.8968 7.95896L12.1819 6.81346C12.6804 6.50272 13.0102 5.9514 13.0103 5.32371C13.0103 4.69588 12.6805 4.14403 12.1819 3.83323L12.8968 2.68772Z" fill="currentColor" />
        </svg>
    );
}
function TopicSubmissionIcon() {
    return <svg width="20" height="20" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true"><path d="M15.4167 2.66683C15.8309 2.66683 16.167 3.00294 16.167 3.41716V7.58382H14.6663V4.16748H3.66699V16.0002H7.08333V17.5008H2.91667C2.50266 17.5006 2.16642 17.1645 2.16634 16.7505V3.41716C2.16634 3.00305 2.50261 2.66701 2.91667 2.66683H15.4167ZM13.9941 9.05273C14.287 8.75986 14.7625 8.75986 15.0553 9.05273L17.2152 11.2126C17.5078 11.5055 17.5071 11.9801 17.2144 12.2729L12.5236 16.9637C12.4001 17.0872 12.2369 17.1639 12.063 17.1802L9.68099 17.404C9.45865 17.4248 9.23749 17.3454 9.07959 17.1875C8.92187 17.0296 8.84311 16.8091 8.86393 16.5869L9.08692 14.2041C9.10324 14.0302 9.17994 13.867 9.30339 13.7435L13.9941 9.05273ZM10.5558 14.6134L10.4419 15.8252L11.6545 15.7121L15.6234 11.7432L14.5247 10.6445L10.5558 14.6134ZM8.75 10.7088H4.58333V9.20817H8.75V10.7088ZM11.25 7.16553H4.58333V5.66488H11.25V7.16553Z" fill="currentColor" /></svg>;
}

function DeliveredIcon() {
    return <svg width="20" height="20" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true"><path d="M14.7957 7.99398L9.78678 13.0021C9.49391 13.295 9.01848 13.295 8.72559 13.0021L5.6665 9.94303L6.7277 8.88184L9.25619 11.4103L13.7345 6.93278L14.7957 7.99398Z" fill="currentColor" /><path d="M10 1.66667C14.6024 1.66667 18.3333 5.39763 18.3333 10C18.3333 14.6024 14.6024 18.3333 10 18.3333C5.39763 18.3333 1.66667 14.6024 1.66667 10C1.66667 5.39763 5.39763 1.66667 10 1.66667ZM10 3.1665C6.22605 3.1665 3.1665 6.22605 3.1665 10C3.1665 13.7739 6.22605 16.8335 10 16.8335C13.7739 16.8335 16.8335 13.7739 16.8335 10C16.8335 6.22605 13.7739 3.1665 10 3.1665Z" fill="currentColor" /></svg>;
}

function CoDriveIcon() {
    return <svg width="20" height="20" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true"><path d="M16.0457 18.2503H13.3423V16.7497H16.0457V18.2503ZM10.1969 2.0459C12.5672 2.0459 14.4889 3.96767 14.4889 6.33789C14.4889 7.05347 14.3123 7.72713 14.0023 8.3195C13.9342 8.44961 13.7968 8.5262 13.6499 8.5262H12.404C12.2465 8.52597 12.1687 8.31652 12.2738 8.19906C12.7167 7.70371 12.9883 7.05052 12.9883 6.33789C12.9883 4.7961 11.7387 3.54655 10.1969 3.54655C8.65515 3.54655 7.4056 4.7961 7.4056 6.33789C7.4056 7.22106 7.81548 8.00826 8.45866 8.52132C8.6717 8.69146 8.77601 8.96376 8.73047 9.23259C8.68483 9.5016 8.49642 9.72498 8.23893 9.81527C5.9325 10.624 4.2806 12.8189 4.2806 15.3988V17.0654H2.77995V15.3988C2.77995 12.559 4.37615 10.0944 6.71794 8.84847C6.20769 8.14304 5.90495 7.27613 5.90495 6.33789C5.90495 3.96767 7.82672 2.0459 10.1969 2.0459ZM14.8543 9.25374C16.5021 9.33731 17.8133 10.7005 17.8133 12.369C17.8131 13.3665 17.3422 14.2502 16.617 14.8193V15.6307C16.617 16.0448 16.2808 16.3809 15.8667 16.381H13.5213C13.1071 16.381 12.771 16.0449 12.771 15.6307V14.8193C12.0458 14.25 11.5755 13.3661 11.5755 12.369C11.5755 10.647 12.9716 9.24986 14.694 9.24968L14.8543 9.25374ZM14.694 10.7503C13.8004 10.7505 13.0762 11.4749 13.0762 12.369L13.0794 12.4805C13.1173 13.0333 13.4335 13.5107 13.8932 13.7736C14.1267 13.9072 14.2716 14.1556 14.2716 14.4246V14.8804H15.1164V14.4246C15.1164 14.1555 15.2611 13.9071 15.4948 13.7736C15.9856 13.493 16.3125 12.9685 16.3127 12.369L16.3045 12.2038C16.2217 11.3875 15.5321 10.7504 14.694 10.7503Z" fill="currentColor" /></svg>;
}

type StatisticsRow = Omit<VibeShareStatisticsFunction, 'functionKey'> & { functionKey: string };

function percentage(rate: number) {
    return `${Math.round(rate * 100)}%`;
}

function SummaryCard({ label, value, description, icon }: {
    label: string;
    value: number;
    description: string;
    icon: ReactNode;
}) {
    return (
        <section className={`${styles.summaryCard} border border-[var(--color-line-border-subtle,var(--app-border))] border-solid`}>
            <div className={styles.summaryText}>
                <div>
                    <p className={styles.summaryLabel}>{label}</p>
                    <p className={styles.summaryValue}>{value}<span>个</span></p>
                </div>
                <p className={styles.summaryDescription}>{description}</p>
            </div>
            <div className={styles.summaryIcon}>{icon}</div>
        </section>
    );
}

function TeamRow({
    rank,
    row,
    isOverall = false,
    selected,
    onSelect,
}: {
    rank: number;
    row: StatisticsRow;
    isOverall?: boolean;
    selected: boolean;
    onSelect: () => void;
}) {
    const { metrics } = row;
    const deliveredRate = percentage(row.rates.delivered);
    const className = [isOverall ? styles.overallRow : styles.teamRow, selected ? styles.teamRowSelected : ''].filter(Boolean).join(' ');

    if (isOverall) {
        return (
            <button type="button" className={className} aria-label="全部团队" aria-pressed={selected} onClick={onSelect}>
                <div className={styles.teamIcon}>
                    <TeamsIcon />
                </div>
                <div className={styles.overallText}>
                    <p>全部团队</p>
                    <span>查看整体转化</span>
                </div>
                <strong>{metrics.submitted}</strong>
            </button>
        );
    }

    return (
        <button type="button" className={className} aria-label={row.functionKey + ' 端提报情况'} aria-pressed={selected} onClick={onSelect}>
            <span className={styles.rank}>{String(rank).padStart(2, '0')}</span>
            <div className={styles.teamDetail}>
                <p><strong>{row.functionKey}</strong><span>{metrics.delivered}已落地·{metrics.codrive}接入CoDrive</span></p>
                <div className={styles.progressTrack}>
                    <div className={styles.progressValue} style={{ width: deliveredRate }} />
                </div>
            </div>
            <strong className={styles.teamTotal}>{metrics.submitted}</strong>
        </button>
    );
}

function TopicDetailRow({ topic }: { topic: VibeShareTopic }) {
    const speakerItems = topic.speakers?.length
        ? topic.speakers
        : topic.speakerIds.map((id, index) => ({
            id,
            name: id,
            avatarUrl: undefined,
            sortOrder: index,
        }));
    const speaker = speakerItems[0];
    const speakerName = speaker?.name || topic.speakerIds[0] || '';
    const speakerAvatarWidth = speakerItems.length
        ? 20 + (speakerItems.length - 1) * 12
        : 20;

    return (
        <div className={styles.detailRow}>
            <div className={styles.detailTitle}>
                <span>{topic.title}</span>
            </div>
            <div className={styles.detailSpeaker}>
                <div className="shrink-0 flex items-center" style={{ width: speakerAvatarWidth, height: 20 }}>
                    {speakerItems.length > 0 ? (
                        <Avatar.Group spacing={12}>
                            {speakerItems.map((speakerItem) => (
                                <Avatar
                                    key={speakerItem.id || `legacy-${speakerItem.sortOrder}`}
                                    size={20}
                                    color="initials"
                                    name={speakerItem.name}
                                    src={speakerItem.avatarUrl || undefined}
                                />
                            ))}
                        </Avatar.Group>
                    ) : (
                        <Avatar size={20} color="initials" name={speakerName} />
                    )}
                </div>
                <span>{speakerName || '—'}</span>
            </div>
            <div className={styles.detailTags}>
                <Tag variant="category" tone={FUNCTION_CATEGORY_TONE[topic.function]}>{topic.function}</Tag>
                <Tag variant="category" tone="green">{topic.durationMinutes}分钟</Tag>
            </div>
        </div>
    );
}

type FunnelStageData = { key: VibeShareFunnelStage; label: string; rate: string; value: number; ratio: number };

const DEFAULT_FUNNEL: VibeShareFunnelStage[] = ['submitted', 'delivered', 'codrive'];
const FUNNEL_LABELS: Record<VibeShareFunnelStage, string> = {
    submitted: '议题提报',
    delivered: '已落地',
    codrive: '接入Codrive',
};

function FunnelStage({ label, rate, value }: Omit<FunnelStageData, 'key'>) {
    return (
        <div className={styles.funnelStage}>
            <span><em>{label}</em><b>{rate}</b></span>
            <i />
            <span><b>{value}</b><em>个</em></span>
        </div>
    );
}

function funnelClipPath(stages: FunnelStageData[]) {
    const ratios = [0, 1, 2].map((index) => Math.max(0, Math.min(1, stages[index]?.ratio ?? 0)));
    const top = ratios.map((ratio) => `${Number(((1 - ratio) * 50).toFixed(3))}%`);
    const bottom = ratios.map((ratio) => `${Number(((1 + ratio) * 50).toFixed(3))}%`);

    return `polygon(0% ${top[0]}, 20% ${top[0]}, 40% ${top[1]}, 60% ${top[1]}, 80% ${top[2]}, 100% ${top[2]}, 100% ${bottom[2]}, 80% ${bottom[2]}, 60% ${bottom[1]}, 40% ${bottom[1]}, 20% ${bottom[0]}, 0% ${bottom[0]})`;
}

function Funnel({ stages }: { stages: FunnelStageData[] }) {
    const clipPath = funnelClipPath(stages);

    return (
        <div className={styles.funnelCanvas}>
            <img className={styles.funnelHalo} src={funnelHalo} alt="" aria-hidden="true" />
            <div data-funnel-layer="outer" className={`${styles.funnelLayer} ${styles.funnelSubmitted}`} style={{ clipPath }} aria-hidden="true" />
            <div className={`${styles.funnelLayer} ${styles.funnelDelivered}`} style={{ clipPath }} aria-hidden="true" />
            <div className={`${styles.funnelLayer} ${styles.funnelCodrive}`} style={{ clipPath }} aria-hidden="true" />
            <div className={styles.funnelStages}>
                {stages.map(({ key, ...stage }) => <FunnelStage key={key} {...stage} />)}
            </div>
        </div>
    );
}

export function CreativeTopicsStatisticsPage({ title }: { title: string }) {
    const { data, isError, isLoading } = useVibeShareStatisticsQuery({}, { enabled: true });
    const [selectedFunction, setSelectedFunction] = useState<VibeShareFunction | 'all'>('all');
    const functionKey = selectedFunction === 'all' ? undefined : selectedFunction;
    usePublishPageSnapshot({ filters: { selectedFunction }, read: { unavailable: '当前为 VibeShare 分享统计，协作房间议题不能复现这些指标' } });
    const { data: topicData, isError: isTopicError, isLoading: isTopicLoading } = useVibeShareTopicsQuery(
        { functionKey },
        { enabled: true },
    );
    const detailTitle = selectedFunction === 'all' ? '全部议题明细' : selectedFunction + ' 端议题明细';

    const metrics = data?.metrics;
    const rates = data?.rates;
    const deliveredRate = percentage(rates?.delivered ?? 0);
    const codriveRate = percentage(rates?.codrive ?? 0);
    const functions = data?.functions ?? [];
    const overall: StatisticsRow = {
        functionKey: 'ALL',
        metrics: metrics ?? { submitted: 0, delivered: 0, codrive: 0 },
        rates: rates ?? { delivered: 0, codrive: 0, conversion: 0 },
    };
    const funnelRow: StatisticsRow = selectedFunction === 'all'
        ? overall
        : functions.find((row) => row.functionKey === selectedFunction) ?? {
            functionKey: selectedFunction,
            metrics: { submitted: 0, delivered: 0, codrive: 0 },
            rates: { delivered: 0, codrive: 0, conversion: 0 },
        };
    const funnelTitle = selectedFunction === 'all' ? '全部团队议题漏斗' : `${selectedFunction}团队议题漏斗`;
    const funnelDeliveredRate = percentage(funnelRow.rates.delivered);
    const funnelCodriveRate = percentage(funnelRow.rates.codrive);
    const funnelConversionRate = percentage(funnelRow.rates.conversion);

    const funnelRates = {
        submitted: funnelRow.metrics.submitted > 0 ? '100%' : '0%',
        delivered: funnelDeliveredRate,
        codrive: funnelCodriveRate,
    } satisfies Record<VibeShareFunnelStage, string>;
    const funnelValues = {
        submitted: funnelRow.metrics.submitted,
        delivered: funnelRow.metrics.delivered,
        codrive: funnelRow.metrics.codrive,
    } satisfies Record<VibeShareFunnelStage, number>;
    const funnelStages = (data?.funnel?.length ? data.funnel : DEFAULT_FUNNEL).map((key) => ({
        key,
        label: FUNNEL_LABELS[key],
        rate: funnelRates[key],
        value: funnelValues[key],
        ratio: funnelRow.metrics.submitted > 0 ? Math.max(0, Math.min(1, funnelValues[key] / funnelRow.metrics.submitted)) : 0,
    }));

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${frameStyles.page} project-space-renewal-page`}>
            <div className={frameStyles.surface}>
                <PageHeader title={title} showIcon={false} variant="management" className={frameStyles.header} />
                <div className={`${frameStyles.body} !p-0`}>
                    {isLoading ? (
                        <div className={styles.state}><EmptyState label="加载中..." /></div>
                    ) : isError ? (
                        <div className={styles.state}><EmptyState label="议题统计加载失败，请稍后重试" /></div>
                    ) : (
                        <main className={styles.statistics}>
                            <div className={styles.summaryGrid}>
                                <SummaryCard label="议题提报" value={overall.metrics.submitted} description="进入议题池的全部提报" icon={<TopicSubmissionIcon />} />
                                <SummaryCard label="已落地" value={overall.metrics.delivered} description={`提报转落地率 ${deliveredRate}`} icon={<DeliveredIcon />} />
                                <SummaryCard label="接入 CoDrive" value={overall.metrics.codrive} description={`提报转接入率 ${codriveRate}`} icon={<CoDriveIcon />} />
                            </div>
                            <div className={styles.analysisGrid}>
                                <section className={`${styles.analysisCard} border border-[var(--color-line-border-subtle,var(--app-border))] border-solid`}>
                                    <h2>各端提报情况</h2>
                                    <div className={styles.rankList}>
                                        <TeamRow rank={0} row={overall} isOverall selected={selectedFunction === 'all'} onSelect={() => setSelectedFunction('all')} />
                                        {functions.map((row, index) => (
                                            <TeamRow
                                                key={row.functionKey}
                                                rank={index + 1}
                                                row={row}
                                                selected={selectedFunction === row.functionKey}
                                                onSelect={() => setSelectedFunction(row.functionKey as VibeShareFunction)}
                                            />
                                        ))}
                                    </div>
                                </section>
                                <section className={`${styles.analysisCard} border border-[var(--color-line-border-subtle,var(--app-border))] border-solid`}>
                                    <div className={styles.funnelHeading}>
                                        <h2>{funnelTitle}</h2>
                                        <span>{funnelDeliveredRate}落地率</span>
                                    </div>
                                    <div className={styles.funnelMetrics}>
                                        <p>落地转化<strong>{funnelDeliveredRate}</strong></p>
                                        <p>沉淀转化<strong>{funnelConversionRate}</strong></p>
                                    </div>
                                    <Funnel stages={funnelStages} />
                                </section>
                            </div>
                            <section className={`${styles.detailCard} border border-[var(--color-line-border-subtle,var(--app-border))] border-solid rounded-[12px]`}>
                                <h2>{detailTitle}</h2>
                                {isTopicLoading ? (
                                    <EmptyState label="加载中..." />
                                ) : isTopicError ? (
                                    <EmptyState label="议题明细加载失败，请稍后重试" />
                                ) : topicData?.items.length ? (
                                    <div className={styles.detailList}>
                                        {topicData.items.map((topic) => <TopicDetailRow key={topic.id} topic={topic} />)}
                                    </div>
                                ) : (
                                    <EmptyState />
                                )}
                            </section>
                        </main>
                    )}
                </div>
            </div>
        </div>
    );
}
