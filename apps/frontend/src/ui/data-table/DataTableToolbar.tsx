import type { ReactNode } from 'react';
import {
    toolbarDescriptionVariants,
    toolbarTitleVariants,
    toolbarVariants,
} from './dataTable.styles';
import { cn } from './dataTable.utils';

export type DataTableToolbarProps = {
    title?: ReactNode;
    description?: ReactNode;
    /** Left / primary area (e.g. Tabs) */
    start?: ReactNode;
    /** Right actions (search, buttons) */
    end?: ReactNode;
    className?: string;
    children?: ReactNode;
};

export function DataTableToolbar({
    title,
    description,
    start,
    end,
    className,
    children,
}: DataTableToolbarProps) {
    if (children) {
        return <div className={cn(toolbarVariants(), className)}>{children}</div>;
    }

    return (
        <div className={cn(toolbarVariants(), className)}>
            <div className="min-w-0 flex-1">
                {title ? <div className={toolbarTitleVariants()}>{title}</div> : null}
                {description ? <div className={toolbarDescriptionVariants()}>{description}</div> : null}
                {start ? <div className={cn(title || description ? 'mt-3' : undefined)}>{start}</div> : null}
            </div>
            {end ? <div className="flex shrink-0 flex-wrap items-center gap-2">{end}</div> : null}
        </div>
    );
}
