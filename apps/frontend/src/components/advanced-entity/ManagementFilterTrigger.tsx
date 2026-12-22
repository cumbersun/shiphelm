import type { MouseEvent, ReactNode } from 'react';
import { IconChevronDown, IconX } from '@/ui/icons';
import { MANAGEMENT_FILTER_HINT_TEXT_CLASS_NAME } from './managementListStyles';

/**
 * 管理列表筛选胶囊触发器：与 MANAGEMENT_FILTER_SELECT_CLASS_NAMES 的 Select 同高同形（32px、圆角、左侧图标、右侧箭头），
 * 供级联、多选等自带浮层的筛选组件作为 targetComponent 使用。
 * 传入 onClear 且已有选中值时，右侧箭头换成清空按钮，多选后可一次清掉，不必逐个展开取消。
 */
export function ManagementFilterTrigger({ icon, label, placeholder, active, opened, disabled, width = 200, ariaLabel, onClick, onClear }: {
    icon: ReactNode;
    /** 已选值的展示文案；为空时显示 placeholder。 */
    label?: string;
    placeholder: string;
    active?: boolean;
    opened?: boolean;
    disabled?: boolean;
    width?: number;
    ariaLabel: string;
    onClick: (event?: MouseEvent<HTMLElement>) => void;
    onClear?: () => void;
}) {
    const clearable = Boolean(onClear && active && !disabled);
    return (
        <span className="relative inline-flex shrink-0" style={{ width }}>
            <button
                type="button"
                aria-label={ariaLabel}
                aria-expanded={opened}
                disabled={disabled}
                onClick={onClick}
                className="relative inline-flex h-8 w-full items-center management-filter-control rounded-full border-0 pl-8 pr-8 text-left text-[14px] font-normal text-[var(--color-text-text-primary)] disabled:cursor-not-allowed disabled:opacity-50"
            >
                <span className="pointer-events-none absolute left-3 inline-flex text-[color-mix(in_srgb,var(--color-text-text-secondary)_75%,var(--color-text-text-primary))]" aria-hidden>{icon}</span>
                <span className={`min-w-0 truncate ${active ? 'text-[var(--color-text-text-primary)]' : label ? '' : MANAGEMENT_FILTER_HINT_TEXT_CLASS_NAME}`}>{label || placeholder}</span>
                {clearable ? null : <IconChevronDown size={14} stroke={1.5} aria-hidden className={`pointer-events-none absolute right-3 transition-transform duration-150 ${opened ? 'rotate-180' : ''}`} />}
            </button>
            {clearable ? (
                <button
                    type="button"
                    aria-label={`清空${ariaLabel}`}
                    title="清空"
                    onPointerDown={(event) => event.stopPropagation()}
                    onClick={(event) => { event.stopPropagation(); onClear?.(); }}
                    className="absolute right-2 top-1/2 inline-flex size-5 -translate-y-1/2 items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)] hover:bg-[var(--color-cmpt-component-hover)] hover:text-[var(--color-text-text-primary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-primary)]"
                >
                    <IconX size={14} stroke={1.5} aria-hidden />
                </button>
            ) : null}
        </span>
    );
}
