import type { ButtonHTMLAttributes } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { chartTooltipStyle } from './chartTooltipStyle';

type Props = ButtonHTMLAttributes<HTMLButtonElement> & {
    group: string;
    series: string;
    value: number;
    unit: string;
    groupTotal?: number;
    description?: string;
};

// DOM-based plots use the same button for the tooltip anchor and the detail action.
export function ChartPoint({ group, series, value, unit, groupTotal, description, ...button }: Props) {
    return (
        <Tooltip
            withinPortal
            zIndex={1029}
            floatingStrategy="fixed"
            position="top"
            events={{ hover: true, focus: true, touch: false }}
            multiline
            styles={{ tooltip: { ...chartTooltipStyle, maxWidth: 'min(320px, 90vw)', pointerEvents: 'none', overflowWrap: 'anywhere' } }}
            label={<>
                <strong>{group}</strong>
                <div>{series} · {value} {unit}</div>
                {description && <div>{description}</div>}
                {groupTotal !== undefined && <div>分组合计 · {groupTotal} {unit}</div>}
            </>}
        >
            <button type="button" {...button} aria-disabled={button['aria-disabled'] ?? !button.onClick} />
        </Tooltip>
    );
}
