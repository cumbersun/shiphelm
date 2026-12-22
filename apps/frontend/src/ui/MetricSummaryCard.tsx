import type { ReactNode } from 'react';

export interface MetricSummaryCardProps {
    label: ReactNode;
    value: ReactNode;
    icon: ReactNode;
    variant?: 'default' | 'management';
    detail?: ReactNode;
    labelSuffix?: ReactNode;
    valueTitle?: string;
    className?: string;
    contentClassName?: string;
    labelRowClassName?: string;
    labelClassName?: string;
    valueClassName?: string;
    detailClassName?: string;
    iconClassName?: string;
}

export function MetricSummaryCard({
    label,
    value,
    icon,
    variant = 'default',
    detail,
    labelSuffix,
    valueTitle,
    className,
    contentClassName,
    labelRowClassName,
    labelClassName,
    valueClassName,
    detailClassName,
    iconClassName,
}: MetricSummaryCardProps) {
    const isManagement = variant === 'management';

    return (
        <div className={`flex min-w-0 border-[0.5px] border-solid border-[var(--color-line-border-strong,#dfe0e2)] bg-[linear-gradient(53.1943deg,rgba(255,255,255,0.16)_45.842%,rgba(153,153,153,0.16)_159.43%)] ${isManagement ? 'min-h-[clamp(76px,6.5vw,100px)] items-center gap-[clamp(4px,1.1vw,16px)] rounded-[12px] p-[clamp(8px,1.4vw,20px)]' : 'min-h-[126px] items-end gap-[clamp(4px,1.25vw,16px)] rounded-[16px] p-[clamp(8px,2vw,24px)]'}${className ? ` ${className}` : ''}`}>
            <div className={`flex min-w-0 flex-1 flex-col gap-3${contentClassName ? ` ${contentClassName}` : ''}`}>
                <div className="min-w-0">
                    <div className={`flex items-center gap-1 text-[clamp(11px,1.2vw,14px)] font-normal text-[var(--color-text-text-primary,#070808)] ${isManagement ? 'leading-[1.4]' : 'leading-none'}${labelRowClassName ? ` ${labelRowClassName}` : ''}`}>
                        <span className={`truncate${labelClassName ? ` ${labelClassName}` : ''}`}>{label}</span>
                        {labelSuffix}
                    </div>
                    <div
                        className={`${isManagement ? 'mt-0.5' : 'mt-1'} w-full truncate text-[clamp(20px,2.2vw,28px)] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]${valueClassName ? ` ${valueClassName}` : ''}`}
                        title={valueTitle}
                    >
                        {value}
                    </div>
                </div>
                {detail ? (
                    <div className={`min-w-0 truncate text-[clamp(9px,1vw,12px)] font-normal leading-[1.5] text-[var(--color-text-text-secondary,#84888c)]${detailClassName ? ` ${detailClassName}` : ''}`}>
                        {detail}
                    </div>
                ) : null}
            </div>
            <span className={`flex shrink-0 items-center justify-center border-[0.5px] border-solid border-[var(--color-line-border-strong,#dfe0e2)] bg-[var(--color-bg-primary,white)] text-[var(--color-text-text-primary,#070808)] ${isManagement ? 'size-[clamp(28px,3.2vw,48px)] rounded-[8px] p-[clamp(4px,0.65vw,8px)]' : 'size-[clamp(28px,3.5vw,44px)] rounded-[12px] p-[clamp(4px,0.65vw,8px)]'}${iconClassName ? ` ${iconClassName}` : ''}`}>
                {icon}
            </span>
        </div>
    );
}
