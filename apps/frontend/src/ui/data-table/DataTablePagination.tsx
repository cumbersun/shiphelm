import type { ReactNode } from 'react';
import { Pagination, type PaginationProps } from '@gate/gate-ui';
import { paginationShellVariants } from './dataTable.styles';
import { cn } from './dataTable.utils';

export type DataTablePaginationProps = {
    /** Gate UI Pagination props — passed through as-is */
    pagination: PaginationProps;
    start?: ReactNode;
    end?: ReactNode;
    className?: string;
    bordered?: boolean;
};

/**
 * Bottom shell + gate-ui Pagination passthrough.
 * Does not reinterpret total/pageSize semantics.
 */
export function DataTablePagination({ pagination, start, end, className, bordered = true }: DataTablePaginationProps) {
    return (
        <div className={cn(paginationShellVariants({ bordered }), className)}>
            {start ? <div className="mr-auto flex items-center gap-2">{start}</div> : null}
            <Pagination {...pagination} />
            {end ? <div className="flex items-center gap-2">{end}</div> : null}
        </div>
    );
}
