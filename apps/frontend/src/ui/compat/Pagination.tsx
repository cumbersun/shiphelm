import {
    useCallback,
    useState,
    type CSSProperties,
    type HTMLAttributes,
} from 'react';
import {
    ChevronLeft,
    ChevronRight,
    ChevronsLeft,
    ChevronsRight,
    MoreHorizontal,
} from 'lucide-react';
import { buildPaginationRange, clampPage } from './paginationLogic';
import { cx, FOCUS_RING_CLASS } from './styleProps';

export type PaginationSize = number | 'xs' | 'sm' | 'md' | 'lg' | 'xl';

export interface PaginationSlotClassNames {
    root?: string;
    control?: string;
    dots?: string;
    [key: string]: string | undefined;
}

export interface PaginationProps extends Omit<HTMLAttributes<HTMLElement>, 'onChange'> {
    /** Total number of pages (1-indexed). */
    total: number;
    /** Controlled active page (1-indexed). */
    value?: number;
    /** Initial active page for uncontrolled usage. */
    defaultValue?: number;
    onChange?: (page: number) => void;
    size?: PaginationSize;
    siblings?: number;
    boundaries?: number;
    disabled?: boolean;
    withControls?: boolean;
    withEdges?: boolean;
    hideWithOnePage?: boolean;
    className?: string;
    classNames?: PaginationSlotClassNames;
    style?: CSSProperties;
}

const SIZE_PX: Record<Exclude<PaginationSize, number>, number> = {
    xs: 24,
    sm: 28,
    md: 32,
    lg: 36,
    xl: 40,
};

/**
 * Public Pagination primitive compatible with the legacy UI Pagination API
 * (where `total` is total page count and `value` is 1-indexed active page).
 */
export function Pagination({
    total,
    value,
    defaultValue = 1,
    onChange,
    size = 'sm',
    siblings = 1,
    boundaries = 1,
    disabled = false,
    withControls = true,
    withEdges = false,
    hideWithOnePage = false,
    className,
    classNames,
    style,
    ...rest
}: PaginationProps) {
    const [uncontrolled, setUncontrolled] = useState<number>(defaultValue);
    const isControlled = value !== undefined;
    const safeTotal = Number.isFinite(total) ? Math.max(0, Math.floor(total)) : 0;
    const activePage = clampPage(isControlled ? value : uncontrolled, Math.max(1, safeTotal));

    const goTo = useCallback(
        (next: number) => {
            if (disabled || safeTotal <= 0) return;
            const clamped = clampPage(next, safeTotal);
            if (clamped === activePage) return;
            if (!isControlled) setUncontrolled(clamped);
            onChange?.(clamped);
        },
        [activePage, disabled, isControlled, onChange, safeTotal],
    );

    if (safeTotal <= 0 || (hideWithOnePage && safeTotal <= 1)) {
        return null;
    }

    const items = buildPaginationRange({
        total: safeTotal,
        value: activePage,
        siblings,
        boundaries,
    });

    const btnSize = typeof size === 'number' ? size : SIZE_PX[size] ?? 28;
    const iconSize = Math.max(12, Math.round(btnSize * 0.5));
    const btnStyle: CSSProperties = {
        minWidth: `${btnSize}px`,
        height: `${btnSize}px`,
        fontSize: btnSize <= 24 ? '12px' : '13px',
    };

    const baseButtonClass = cx(
        'inline-flex cursor-pointer items-center justify-center rounded-[6px] border border-solid px-1.5 font-medium transition-colors',
        'border-[var(--color-line-border,var(--app-border,#e4e7ec))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#101828))]',
        'hover:border-[var(--color-line-border-strong,#d0d5dd)] hover:bg-[var(--color-bg-secondary,var(--app-surface-subtle,#f7f8fa))]',
        'disabled:cursor-not-allowed disabled:opacity-45',
        FOCUS_RING_CLASS,
        classNames?.control,
    );

    return (
        <nav
            aria-label={rest['aria-label'] ?? '分页导航'}
            {...rest}
            className={cx('inline-flex items-center gap-1', classNames?.root, className)}
            style={style}
        >
            {withEdges ? (
                <button
                    type="button"
                    aria-label="第一页"
                    disabled={disabled || activePage <= 1}
                    onClick={() => goTo(1)}
                    className={baseButtonClass}
                    style={btnStyle}
                >
                    <ChevronsLeft size={iconSize} aria-hidden />
                </button>
            ) : null}

            {withControls ? (
                <button
                    type="button"
                    aria-label="上一页"
                    disabled={disabled || activePage <= 1}
                    onClick={() => goTo(activePage - 1)}
                    className={baseButtonClass}
                    style={btnStyle}
                >
                    <ChevronLeft size={iconSize} aria-hidden />
                </button>
            ) : null}

            {items.map((item, idx) =>
                item === 'dots' ? (
                    <span
                        key={`dots-${idx}`}
                        aria-hidden="true"
                        className="inline-flex items-center justify-center text-[var(--color-text-text-tertiary,#98a2b3)]"
                        style={btnStyle}
                    >
                        <MoreHorizontal size={iconSize} />
                    </span>
                ) : (
                    <button
                        key={item}
                        type="button"
                        aria-label={`第 ${item} 页`}
                        aria-current={item === activePage ? 'page' : undefined}
                        disabled={disabled}
                        data-active={item === activePage ? 'true' : undefined}
                        onClick={() => goTo(item)}
                        className={cx(
                            baseButtonClass,
                            item === activePage &&
                                '!border-[var(--color-brand-primary,var(--app-accent,#0068ff))] !bg-[var(--color-brand-primary,var(--app-accent,#0068ff))] !text-white',
                        )}
                        style={btnStyle}
                    >
                        {item}
                    </button>
                ),
            )}

            {withControls ? (
                <button
                    type="button"
                    aria-label="下一页"
                    disabled={disabled || activePage >= safeTotal}
                    onClick={() => goTo(activePage + 1)}
                    className={baseButtonClass}
                    style={btnStyle}
                >
                    <ChevronRight size={iconSize} aria-hidden />
                </button>
            ) : null}

            {withEdges ? (
                <button
                    type="button"
                    aria-label="最后一页"
                    disabled={disabled || activePage >= safeTotal}
                    onClick={() => goTo(safeTotal)}
                    className={baseButtonClass}
                    style={btnStyle}
                >
                    <ChevronsRight size={iconSize} aria-hidden />
                </button>
            ) : null}
        </nav>
    );
}
