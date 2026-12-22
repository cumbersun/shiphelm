import { forwardRef, type ButtonHTMLAttributes } from 'react';
import { Tooltip } from '@gate/gate-ui';

type Props = ButtonHTMLAttributes<HTMLButtonElement> & { tooltip: string };

export const StatisticsIconButton = forwardRef<HTMLButtonElement, Props>(function StatisticsIconButton(
    { tooltip, className = '', children, ...props }, ref,
) {
    return (
        <Tooltip label={tooltip} withinPortal zIndex={1030} events={{ hover: true, focus: true, touch: false }}>
            <button {...props} type="button" ref={ref} className={'stat-icon-action ' + className}>
                {children}
            </button>
        </Tooltip>
    );
});
