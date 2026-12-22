import type { ComponentProps, CSSProperties } from 'react';
import './loading.css';

export interface ConcentricRingProps extends ComponentProps<'span'> {
    size?: number | string;
    label?: string;
}

/** Loading UI Concentric Ring, adapted for shared sizing and no Tailwind preflight.
 * Source: https://loading-ui.com/docs/components/concentric-ring
 * MIT © 2026 Bartosz Zagrodzki — see loading-ui.LICENSE.md.
 */
export function ConcentricRing({ size = 24, label = '加载中', className, style, ...props }: ConcentricRingProps) {
    // Two concentric rings are not legible at the legacy 6–8px icon sizes.
    const resolvedSize = typeof size === 'number' ? Math.max(12, size) : size;
    return (
        <span
            role="status"
            aria-label={label}
            {...props}
            className={`app-concentric-loading ${className ?? ''}`.trim()}
            style={{ width: resolvedSize, height: resolvedSize, '--app-loading-stroke': typeof resolvedSize === 'number' && resolvedSize >= 20 ? '2px' : '1.5px', ...style } as CSSProperties}
        >
            <span className="sr-only">{label}</span>
        </span>
    );
}
