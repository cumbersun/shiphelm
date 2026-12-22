import { Tooltip as GateTooltip } from '@gate/gate-ui';
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';

type OverflowTooltipTextProps = {
    children: ReactNode;
    /** 文本节点样式；需保留单行截断（truncate）才能触发溢出判断。 */
    className?: string;
    tooltipClassName?: string;
    tooltipContent?: ReactNode;
    position?: 'top' | 'right' | 'bottom' | 'left';
    zIndex?: number;
    enterDelay?: number;
};

/**
 * 单行省略文本：仅在内容实际被截断时，悬停显示完整内容的 Tooltip。
 * 用于下拉选项、侧栏字段值等宽度受限的位置。
 */
export function OverflowTooltipText({
    children,
    className = 'block min-w-0 flex-1 truncate',
    tooltipClassName,
    tooltipContent,
    position = 'right',
    zIndex = 1600,
    enterDelay,
}: OverflowTooltipTextProps) {
    const textRef = useRef<HTMLSpanElement>(null);
    const [overflowing, setOverflowing] = useState(false);

    useLayoutEffect(() => {
        const textElement = textRef.current;
        if (!textElement) {
            return;
        }

        const updateOverflowing = () => {
            const nextOverflowing = textElement.scrollWidth - textElement.clientWidth > 1;
            setOverflowing((currentOverflowing) => (
                currentOverflowing === nextOverflowing
                    ? currentOverflowing
                    : nextOverflowing
            ));
        };

        updateOverflowing();

        const resizeObserver = typeof ResizeObserver === 'undefined'
            ? null
            : new ResizeObserver(updateOverflowing);
        resizeObserver?.observe(textElement);
        window.addEventListener('resize', updateOverflowing);

        return () => {
            resizeObserver?.disconnect();
            window.removeEventListener('resize', updateOverflowing);
        };
    }, [children]);

    return (
        <GateTooltip
            classNames={tooltipClassName ? { tooltip: tooltipClassName } : undefined}
            label={tooltipContent ?? children}
            position={position}
            multiline
            disabled={!overflowing}
            zIndex={zIndex}
            enterDelay={enterDelay}
            // Gate UI 2.3 also registers an immediate Floating UI hover listener.
            // For an explicit delay, use its timed mouse handlers alone.
            events={enterDelay === undefined ? undefined : { hover: false, focus: false, touch: false }}
        >
            <span ref={textRef} className={className}>
                {children}
            </span>
        </GateTooltip>
    );
}
