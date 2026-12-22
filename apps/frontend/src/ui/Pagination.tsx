import {
    Pagination as GatePagination,
    Select as GateSelect,
    type PaginationProps as GatePaginationProps,
} from '@gate/gate-ui';
import {
    useState,
    useEffect,
    useMemo,
    type CSSProperties,
    type KeyboardEvent,
    type ReactNode,
} from 'react';

export interface PaginationProps extends Omit<GatePaginationProps, 'onChange' | 'total' | 'value'> {
    /** 当前页码（从 1 开始，默认 1） */
    current?: number;
    /** 兼容 Gate UI 原生 value 命名 */
    value?: number;
    /** 兼容常用 page 命名 */
    page?: number;

    /**
     * 数据总条数（Total count of items）。
     * 当提供 pageSize 时，总页数自动计算为 Math.ceil(total / pageSize)。
     * 如果未提供 pageSize（且未传 totalPages），total 将作为总页数传入。
     */
    total?: number;
    /** 显式指定总页数（若提供则优先使用） */
    totalPages?: number;

    /** 每页条数（默认 10） */
    pageSize?: number;
    /** 默认每页条数 */
    defaultPageSize?: number;

    /** 是否支持切换每页条数（默认 false） */
    showSizeChanger?: boolean;
    /** 每页条数下拉框可选项（默认 [10, 20, 50, 100]） */
    pageSizeOptions?: number[];
    /** 每页数量的展示单位（默认条） */
    pageSizeUnit?: string;

    /** 是否支持快速跳页（默认 false） */
    showQuickJumper?: boolean;

    /** 单页时是否隐藏分页器（默认 true） */
    hideOnSinglePage?: boolean;

    /** 是否展示数据总条数，也可通过函数自定义渲染 */
    showTotal?: boolean | ((total: number, range: [number, number]) => ReactNode);

    /** 页码或每页条数改变的回调 */
    onChange?: (page: number, pageSize: number) => void;
    /** 切换每页条数时的回调 */
    onPageSizeChange?: (pageSize: number) => void;
    /** 兼容 antd 的 onShowSizeChange */
    onShowSizeChange?: (current: number, size: number) => void;

    /** 外层 className */
    className?: string;
    /** 外层 style */
    style?: CSSProperties;
}

export function Pagination({
    current,
    value,
    page,
    total = 0,
    totalPages: customTotalPages,
    pageSize: propPageSize,
    defaultPageSize = 10,
    showSizeChanger = false,
    pageSizeOptions = [10, 20, 50, 100],
    pageSizeUnit = '条',
    showQuickJumper = false,
    hideOnSinglePage = true,
    showTotal = false,
    onChange,
    onPageSizeChange,
    onShowSizeChange,
    className = '',
    style,
    size = 'sm',
    disabled = false,
    ...restGateProps
}: PaginationProps) {
    const activePage = Math.max(1, current ?? value ?? page ?? 1);
    const [pageSize, setPageSize] = useState<number>(propPageSize ?? defaultPageSize);

    useEffect(() => {
        if (propPageSize !== undefined && propPageSize !== pageSize) {
            setPageSize(propPageSize);
        }
    }, [propPageSize]);

    const totalPages = useMemo(() => {
        if (customTotalPages !== undefined) {
            return Math.max(1, customTotalPages);
        }
        if (propPageSize !== undefined || pageSize > 0) {
            const size = propPageSize ?? pageSize ?? 10;
            return Math.max(1, Math.ceil(total / size));
        }
        return Math.max(1, total);
    }, [customTotalPages, total, propPageSize, pageSize]);

    // 跳页输入框的控制 state
    const [jumperInput, setJumperInput] = useState<string>('');

    // 单页且 hideOnSinglePage = true 时，隐藏整个分页器
    if (hideOnSinglePage && totalPages <= 1) {
        return null;
    }

    const handlePageChange = (newPage: number) => {
        if (newPage === activePage || disabled) return;
        onChange?.(newPage, pageSize);
    };

    const handleSizeChange = (newSizeStr: string | null) => {
        if (!newSizeStr || disabled) return;
        const newSize = Number(newSizeStr);
        if (isNaN(newSize) || newSize === pageSize) return;

        setPageSize(newSize);
        onPageSizeChange?.(newSize);
        onShowSizeChange?.(1, newSize);
        onChange?.(1, newSize);
    };

    const handleJumperSubmit = () => {
        if (disabled) return;
        const targetPage = parseInt(jumperInput, 10);
        if (!isNaN(targetPage) && targetPage >= 1 && targetPage <= totalPages) {
            if (targetPage !== activePage) {
                onChange?.(targetPage, pageSize);
            }
            setJumperInput('');
        } else {
            setJumperInput('');
        }
    };

    const handleJumperKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
        if (e.key === 'Enter') {
            handleJumperSubmit();
        }
    };


    const sizeOptionsData = pageSizeOptions.map((opt) => ({
        value: String(opt),
        label: `${opt} ${pageSizeUnit}/页`,
    }));
    return (
        <div
            className={`flex flex-wrap items-center gap-3 text-[13px] text-[var(--color-text-text-primary,#070808)] ${className}`}
            style={style}
            data-testid="ui-pagination"
        >
            {showTotal ? (
                <span className="text-[12px] text-[var(--color-text-text-secondary,#84888c)]">
                    {typeof showTotal === 'function'
                        ? showTotal(total, [
                              total > 0 ? (activePage - 1) * pageSize + 1 : 0,
                              Math.min(activePage * pageSize, total),
                          ])
                        : `共 ${total} 条`}
                </span>
            ) : null}

            <GatePagination
                total={totalPages}
                value={activePage}
                onChange={handlePageChange}
                size={size}
                disabled={disabled}
                {...restGateProps}
            />

            {showSizeChanger ? (
                <div className="inline-flex items-center">
                    <GateSelect
                        size={typeof size === 'string' && ['xs', 'sm', 'md', 'lg', 'xl'].includes(size) ? (size as 'xs' | 'sm' | 'md' | 'lg' | 'xl') : 'sm'}
                        disabled={disabled}
                        data={sizeOptionsData}
                        value={String(pageSize)}
                        onChange={handleSizeChange}
                        allowDeselect={false}
                    />
                </div>
            ) : null}

            {showQuickJumper ? (
                <div className="inline-flex items-center gap-1.5 text-[12px] text-[var(--color-text-text-secondary,#84888c)]">
                    <span>跳至</span>
                    <input
                        type="number"
                        min={1}
                        max={totalPages}
                        disabled={disabled}
                        value={jumperInput}
                        onChange={(e) => setJumperInput(e.target.value)}
                        onKeyDown={handleJumperKeyDown}
                        onBlur={handleJumperSubmit}
                        className="h-7 w-12 rounded-[6px] border border-solid border-[var(--color-border-subtle,var(--app-border,#e5e7eb))] bg-[var(--color-bg-card,var(--app-surface,#fff))] px-1.5 text-center text-[12px] font-normal text-[var(--color-text-text-primary,#070808)] outline-none transition-colors focus:border-[var(--color-link-default,#0068ff)] disabled:cursor-not-allowed disabled:opacity-60 [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
                    />
                    <span>页</span>
                </div>
            ) : null}
        </div>
    );
}
