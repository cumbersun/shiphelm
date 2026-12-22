import { Select as GateSelect } from '@gate/gate-ui';
import { DataTablePagination } from '@/ui';

const PAGE_SIZE_OPTIONS = ['10', '20', '50', '100'].map((value) => ({ value, label: `${value} 条/页` }));

export interface ManagementListPaginationProps {
    /** 总条数；为 0 时不渲染。 */
    total: number;
    /** 计数单位，如「条需求」「个空间」。 */
    unit: string;
    page: number;
    pageSize: number;
    onPageChange: (page: number) => void;
    onPageSizeChange: (pageSize: number) => void;
    /** 窄屏只保留当前页码两侧的省略。 */
    compact?: boolean;
    className?: string;
}

/** 管理列表底栏：左侧总数，中间页码，右侧每页条数。需求、空间等管理列表共用，视觉与交互一致。 */
export function ManagementListPagination({ total, unit, page, pageSize, onPageChange, onPageSizeChange, compact = false, className }: ManagementListPaginationProps) {
    if (total <= 0) return null;
    const pageCount = Math.max(1, Math.ceil(total / pageSize));
    return (
        <DataTablePagination
            bordered
            className={className ?? 'shrink-0 justify-between border-[var(--color-line-divider-strong,var(--app-border))] px-2 pt-2 pb-0'}
            start={(
                <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    共 {total} {unit}
                </span>
            )}
            end={(
                <GateSelect
                    data={PAGE_SIZE_OPTIONS}
                    value={String(pageSize)}
                    allowDeselect={false}
                    size="sm"
                    className="w-[104px]"
                    classNames={{
                        wrapper: '!w-[104px]',
                        input: '!h-8 !rounded-[8px] !border-0 !bg-[var(--color-bg-secondary,var(--app-surface-alt))] !px-3 !text-[12px] !font-medium !text-[var(--color-text-text-primary,var(--app-text))]',
                    }}
                    onChange={(value: string | null) => onPageSizeChange(Number(value) || 20)}
                />
            )}
            pagination={{
                total: pageCount,
                siblings: compact ? 0 : undefined,
                value: Math.min(page, pageCount),
                size: 'sm',
                className: 'advanced-entity-list-pagination',
                classNames: {
                    root: '!flex !items-center !gap-1',
                    control: '!flex !h-8 !min-w-8 !items-center !justify-center !rounded-full !px-0 !text-[14px] !font-medium !leading-none data-[active=true]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] data-[active=true]:!text-[var(--color-text-text-primary,var(--app-text))]',
                    dots: '!flex !h-8 !min-w-8 !items-center !justify-center !px-0 !text-[14px] !leading-none',
                },
                onChange: onPageChange,
            }}
        />
    );
}
