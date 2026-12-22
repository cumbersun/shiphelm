import { createContext, useContext, useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { Skeleton } from '@gate/gate-ui';
import { MetricSummaryCard } from '@/ui/MetricSummaryCard';
import { AnimatedNumber } from '@/ui/AnimatedNumber';
import styles from './MetricsPage.module.css';

const CardInViewContext = createContext(true);

/** 元素首次进入视口后返回 true，之后不再变化；不支持 IntersectionObserver 的环境直接视为可见。 */
function useInViewOnce<T extends Element>() {
    const ref = useRef<T>(null);
    const [inView, setInView] = useState(() => typeof IntersectionObserver === 'undefined');
    useEffect(() => {
        if (inView || !ref.current) return;
        const observer = new IntersectionObserver(([entry]) => {
            if (!entry?.isIntersecting) return;
            setInView(true);
            observer.disconnect();
        }, { threshold: 0.12 });
        observer.observe(ref.current);
        return () => observer.disconnect();
    }, [inView]);
    return [ref, inView] as const;
}

/** 所在卡片是否已进入过视口，供卡片内的进场动效判断何时开始。 */
export function useMetricsCardInView() {
    return useContext(CardInViewContext);
}

/** 图表在所在卡片进入视口后才挂载，保证绘制动画在用户看到时播放。 */
export function MetricsChartMount({ children }: { children: ReactNode }) {
    return useMetricsCardInView() ? <>{children}</> : null;
}

/** 度量页统一卡片：线框分隔，标题 + 说明 + 右侧附加内容；plain 用于只放指标条的分区，避免双层线框。 */
export function MetricsCard({ title, desc, extra, children, className = '', plain = false, ...rest }: {
    title: ReactNode;
    plain?: boolean;
    desc?: ReactNode;
    extra?: ReactNode;
    children?: ReactNode;
    className?: string;
    'aria-label'?: string;
}) {
    const [ref, inView] = useInViewOnce<HTMLElement>();
    return (
        <section ref={ref} data-inview={inView} aria-label={rest['aria-label']} className={`${plain ? styles.cardPlain : styles.card} ${className}`}>
            <div className={styles.cardHeader}>
                <div className={styles.cardHeading}>
                    <h3 className={styles.cardTitle}>{title}</h3>
                    {desc ? <p className={styles.cardDesc}>{desc}</p> : null}
                </div>
                {extra ? <div className={styles.cardExtra}>{extra}</div> : null}
            </div>
            <CardInViewContext.Provider value={inView}>{children}</CardInViewContext.Provider>
        </section>
    );
}

/** 首次加载时的卡片骨架：标题、说明与内容区占位，高度接近真实卡片以减少加载完成时的跳动。 */
export function MetricsCardSkeleton({ bodyHeight = 200, className = '' }: { bodyHeight?: number; className?: string }) {
    return (
        <div className={`${styles.card} ${className}`} aria-hidden="true">
            <div className={styles.cardHeading}>
                <Skeleton h={16} w={180} radius={4} />
                <Skeleton h={12} w="55%" radius={4} mt={6} />
            </div>
            <Skeleton h={bodyHeight} radius={8} />
        </div>
    );
}

export type MetricsKpiItem = {
    key: string;
    label: ReactNode;
    value: ReactNode;
    icon: ReactNode;
    detail?: ReactNode;
    labelSuffix?: ReactNode;
    valueTitle?: string;
    /** 整格可点击时的回调；同时需提供 actionLabel 作为无障碍名称。 */
    onClick?: () => void;
    actionLabel?: string;
    /** 指标格下方的补充操作，例如「查看明细」。 */
    footer?: ReactNode;
};

/** 同组指标合并为一条带分隔线的指标条，图标统一中性灰底。 */
export function MetricsKpiStrip({ items, className = '', ...rest }: {
    items: MetricsKpiItem[];
    className?: string;
    'aria-label'?: string;
    'aria-busy'?: boolean;
}) {
    const inView = useMetricsCardInView();
    return (
        <div
            aria-label={rest['aria-label']}
            aria-busy={rest['aria-busy']}
            className={`${styles.metrics} ${className}`}
            style={{ '--metrics-columns': items.length } as CSSProperties}
        >
            {items.map((item) => {
                const card = (
                    <MetricSummaryCard
                        variant="management"
                        label={item.label}
                        value={<AnimatedNumber value={item.value} active={inView} />}
                        valueTitle={item.valueTitle}
                        detail={item.detail}
                        labelSuffix={item.labelSuffix}
                        icon={item.icon}
                        className={styles.metric}
                        contentClassName="!gap-1"
                        labelClassName={styles.metricLabel}
                        valueClassName={styles.metricValue}
                        detailClassName={styles.metricDetail}
                        iconClassName={styles.metricIcon}
                    />
                );
                return item.onClick ? (
                    <button key={item.key} type="button" aria-label={item.actionLabel} className={`${styles.metricCell} ${styles.metricButton}`} onClick={item.onClick}>
                        {card}
                    </button>
                ) : (
                    <div key={item.key} className={styles.metricCell}>
                        {card}
                        {item.footer ? <div className={styles.metricAction}>{item.footer}</div> : null}
                    </div>
                );
            })}
        </div>
    );
}
