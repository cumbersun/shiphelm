import type { ReactNode } from 'react';
import { Empty as GateEmpty } from '@gate/gate-ui';

// 空状态只展示文字；Gate Empty 不传 img 时会补默认插画，这里统一隐藏图片位。
const TEXT_ONLY_EMPTY_STYLES = { img: { display: 'none' } } as const;

export function EmptyState({
    className,
    label = '暂无数据',
    action,
    variant = 'illustrated',
}: {
    className?: string;
    label?: ReactNode;
    /** 空状态下方的操作区，例如「新建」按钮。 */
    action?: ReactNode;
    variant?: 'illustrated' | 'compact';
}) {
    if (variant === 'compact') {
        return (
            <div className={`flex min-h-[28px] items-center text-[12px] text-[var(--color-text-text-secondary,#84888c)] ${className ?? ''}`}>
                {label}
            </div>
        );
    }
    return (
        <GateEmpty
            size="sm"
            label={label}
            bottomSection={action}
            className={className ?? 'py-6'}
            styles={TEXT_ONLY_EMPTY_STYLES}
        />
    );
}
