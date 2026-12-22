import { useId, useState } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { Sector } from 'recharts';
import { formatReleaseRatio, getReleaseClientColor, getReleaseClientLabel, getReleaseDistributionColor, getReleaseDistributionWidth } from '../releaseDashboardViewModel';
import styles from '../ReleaseDashboardPage.module.css';

type ClientSeries = { clientType: string; count: number; ratio: number };

export function ReleaseChartTooltip({ name, count, ratio, color }: { name: string; count: number; ratio: number; color: string }) {
    return (
        <div className={styles.chartTooltipContent}>
            <span className={styles.chartTooltipName}>
                <span aria-hidden="true" className={styles.chartDot} style={{ backgroundColor: color }} />
                {name}
            </span>
            <span><strong>{count}</strong> 项<span className={styles.tooltipDivider} />占比 {formatReleaseRatio(ratio)}</span>
        </div>
    );
}

export function ReleaseClientDonut({ items, total, showLegend = false }: { items: ClientSeries[]; total: number; showLegend?: boolean }) {
    const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
    // useId 含冒号，去掉后可直接用于 SVG url() 引用。
    const revealMaskId = `release-donut-reveal-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;
    const active = hoveredIndex === null ? null : items[hoveredIndex];
    const visibleCount = items.filter((item) => item.ratio > 0).length;
    let cursor = 0;

    const description = (item: ClientSeries) => `${getReleaseClientLabel(item.clientType)}：${item.count} 项，占比 ${formatReleaseRatio(item.ratio)}`;
    const inspectEvents = (index: number) => ({
        onMouseEnter: () => setHoveredIndex(index),
        onMouseLeave: () => setHoveredIndex(null),
        onFocus: () => setHoveredIndex(index),
        onBlur: () => setHoveredIndex(null),
        onKeyDown: (event: React.KeyboardEvent) => { if (event.key === 'Escape') setHoveredIndex(null); },
    });

    return (
        <div className={showLegend ? styles.clientChart : undefined}>
            <Tooltip
                opened={Boolean(active)}
                label={active ? <ReleaseChartTooltip name={getReleaseClientLabel(active.clientType)} count={active.count} ratio={active.ratio} color={getReleaseClientColor(hoveredIndex!)} /> : ''}
                withinPortal
                withArrow={false}
                position="top"
                classNames={{ tooltip: styles.chartTooltip }}
            >
                <div aria-label={`所属端总计 ${total}`} className={styles.donut}>
                    <svg role="group" aria-label="所属端构成图" viewBox="0 0 160 160" className={styles.donutSvg}>
                        <circle aria-hidden="true" cx="80" cy="80" r="64" fill="none" className={styles.donutTrack} />
                        {/* 首次渲染时扇区从 12 点方向顺时针展开。 */}
                        <mask id={revealMaskId}>
                            <circle cx="80" cy="80" r="66" fill="none" stroke="white" strokeWidth="40" pathLength={100} transform="rotate(-90 80 80)" className={styles.donutReveal} />
                        </mask>
                        <g mask={`url(#${revealMaskId})`}>
                        {items.map((item, index) => {
                            // Use the server ratio for the arc and tooltip; spacing only changes the painted edge.
                            const angle = Math.max(0, item.ratio) * 360;
                            const start = cursor;
                            cursor += angle;
                            if (angle === 0) return null;
                            const gap = visibleCount > 1 ? Math.min(2, angle / 3) : 0;
                            return (
                                <g
                                    key={item.clientType}
                                    data-release-client-donut-segment
                                    role="img"
                                    tabIndex={0}
                                    aria-label={description(item)}
                                    className={styles.donutSegment}
                                    {...inspectEvents(index)}
                                >
                                <Sector
                                    cx={80}
                                    cy={80}
                                    innerRadius={hoveredIndex === index ? 52 : 54}
                                    outerRadius={hoveredIndex === index ? 76 : 74}
                                    startAngle={90 - start - gap / 2}
                                    endAngle={90 - start - angle + gap / 2}
                                    cornerRadius={4}
                                    fill={getReleaseClientColor(index)}
                                    stroke="none"
                                    opacity={hoveredIndex === null || hoveredIndex === index ? 1 : 0.35}
                                />
                                </g>
                            );
                        })}
                        </g>
                    </svg>
                    <div className={styles.donutCenter}>
                        <strong>{total.toLocaleString('zh-CN')}</strong>
                        <span>总计</span>
                    </div>
                </div>
            </Tooltip>
            {showLegend ? (
                <div className={`${styles.clientLegend} ${styles.stagger}`} aria-label="所属端明细">
                    {items.map((item, index) => (
                        <div
                            key={item.clientType}
                            tabIndex={0}
                            aria-label={description(item)}
                            className={`${styles.clientLegendRow} ${hoveredIndex === index ? styles.clientLegendActive : ''}`}
                            {...inspectEvents(index)}
                        >
                            <span className={styles.clientLegendName}>
                                <span className={styles.chartDot} style={{ backgroundColor: getReleaseClientColor(index) }} />
                                {getReleaseClientLabel(item.clientType)}
                            </span>
                            <strong>{item.count.toLocaleString('zh-CN')}</strong>
                            <span>{formatReleaseRatio(item.ratio)}</span>
                        </div>
                    ))}
                </div>
            ) : null}
        </div>
    );
}

type BusinessSeries = { businessId: string; businessName: string; count: number };

/** 业务发布分布：分段条与图例联动，悬停或聚焦任一处时高亮对应分段并在分段上方显示详情。 */
export function ReleaseBusinessDistribution({ items, total }: { items: BusinessSeries[]; total: number }) {
    const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
    const ratioOf = (item: BusinessSeries) => (total ? item.count / total : 0);
    const description = (item: BusinessSeries) => `${item.businessName}：${item.count} 项，占比 ${formatReleaseRatio(ratioOf(item))}`;
    const inspectEvents = (index: number) => ({
        onMouseEnter: () => setHoveredIndex(index),
        onMouseLeave: () => setHoveredIndex(null),
        onFocus: () => setHoveredIndex(index),
        onBlur: () => setHoveredIndex(null),
        onKeyDown: (event: React.KeyboardEvent) => { if (event.key === 'Escape') setHoveredIndex(null); },
    });

    return (
        <>
            <div role="group" aria-label="业务发布分布图" className={styles.stackedBar}>
                {items.map((item, index) => (
                    <Tooltip
                        key={item.businessId}
                        opened={hoveredIndex === index}
                        label={<ReleaseChartTooltip name={item.businessName} count={item.count} ratio={ratioOf(item)} color={getReleaseDistributionColor(index)} />}
                        withinPortal
                        withArrow={false}
                        position="top"
                        classNames={{ tooltip: styles.chartTooltip }}
                    >
                        <span
                            data-release-business-segment
                            role="img"
                            tabIndex={0}
                            aria-label={description(item)}
                            data-active={hoveredIndex === index || undefined}
                            data-dimmed={(hoveredIndex !== null && hoveredIndex !== index) || undefined}
                            className={styles.stackedSegment}
                            style={{
                                width: `${getReleaseDistributionWidth(item.count, total)}%`,
                                background: getReleaseDistributionColor(index),
                            }}
                            {...inspectEvents(index)}
                        />
                    </Tooltip>
                ))}
            </div>
            <div
                aria-label="未来两周业务发布分布列表"
                className={`${styles.businessList} ${styles.stagger}`}
                data-release-business-distribution-scroll
                tabIndex={0}
            >
                {items.map((item, index) => (
                    <div
                        key={item.businessId}
                        tabIndex={0}
                        aria-label={description(item)}
                        className={`${styles.legendRow} ${hoveredIndex === index ? styles.clientLegendActive : ''}`}
                        {...inspectEvents(index)}
                    >
                        <span className={styles.legendName}>
                            <span aria-hidden="true" className={styles.chartDot} style={{ backgroundColor: getReleaseDistributionColor(index) }} />
                            <span className="truncate" title={item.businessName}>{item.businessName}</span>
                        </span>
                        <strong>{item.count}</strong>
                        <span>{formatReleaseRatio(ratioOf(item))}</span>
                    </div>
                ))}
            </div>
        </>
    );
}
