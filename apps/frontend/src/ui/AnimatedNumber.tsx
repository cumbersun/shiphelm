import { useEffect, useRef, useState, type ReactNode } from 'react';
import { animate, useReducedMotion } from 'framer-motion';

const NUMERIC_VALUE = /^(-?\d+(?:\.(\d+))?)(.*)$/;

function parseNumeric(value: ReactNode) {
    if (typeof value === 'number' && Number.isFinite(value)) return { target: value, decimals: 0, suffix: '' };
    if (typeof value !== 'string') return null;
    const match = NUMERIC_VALUE.exec(value.trim());
    if (!match) return null;
    return { target: Number(match[1]), decimals: match[2]?.length ?? 0, suffix: match[3] };
}

/**
 * 数值滚动：数字或「数字 + 单位」从上次的值滚到新值，其他内容（骨架、暂无数据）原样渲染。
 * active 为 false 时停在 0，等容器进入视口等时机再开始；系统开启「减少动态效果」时直接显示目标值。
 */
export function AnimatedNumber({ value, active = true }: { value: ReactNode; active?: boolean }) {
    const parsed = parseNumeric(value);
    const reduceMotion = useReducedMotion();
    const fromRef = useRef(0);
    const [display, setDisplay] = useState(parsed && !reduceMotion ? 0 : parsed?.target ?? 0);
    const target = parsed?.target;

    useEffect(() => {
        if (target == null || !active) return;
        if (reduceMotion) {
            setDisplay(target);
            fromRef.current = target;
            return;
        }
        const controls = animate(fromRef.current, target, {
            duration: 0.8,
            ease: [0.16, 1, 0.3, 1],
            onUpdate: (latest) => setDisplay(latest),
        });
        fromRef.current = target;
        return () => controls.stop();
    }, [target, reduceMotion, active]);

    if (!parsed) return <>{value}</>;
    const text = parsed.decimals ? display.toFixed(parsed.decimals) : String(Math.round(display));
    return <>{text}{parsed.suffix}</>;
}
