import { useReducedMotion } from 'framer-motion';

/** 度量页动效统一参数：交互反馈 150ms，数据进场 700ms，统一缓出。 */
export const METRICS_MOTION = {
    dataDuration: 700,
    easing: 'ease-out',
} as const;

/** Recharts 图形动画参数；系统开启「减少动态效果」时关闭。 */
export function useMetricsChartAnimation() {
    const reduceMotion = useReducedMotion();
    return {
        isAnimationActive: !reduceMotion,
        animationDuration: METRICS_MOTION.dataDuration,
        animationEasing: METRICS_MOTION.easing,
    };
}
