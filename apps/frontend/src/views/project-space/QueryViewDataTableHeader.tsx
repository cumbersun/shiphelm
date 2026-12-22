import tableHeaderStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { IconArrowDown, IconArrowUp, IconPin } from '@/ui/icons';
/**
 * @file src/views/project-space/QueryViewDataTableHeader.tsx
 * @module query-views
 * @description 视图详情可调整列宽的表头。
 * @owner hankin
 */
import type { MouseEvent, ReactNode } from 'react';

import type { TableColumnResizeHandler } from '@/components/advanced-entity/ResizableTableHeaderCell';
import styles from './QueryViewDataTableHeader.module.css';
export function QueryViewDataTableHeader({
    label,
    columnKey,
    width,
    minWidth = 80,
    maxWidth = 640,
    nested = false,
    onColumnResize,
    menu,
    onMove,
    sortDirection,
    frozen,
}: {
    label: ReactNode;
    sortDirection?: 'asc' | 'desc';
    frozen?: boolean;
    columnKey: string;
    width: number;
    minWidth?: number;
    maxWidth?: number;
    nested?: boolean;
    onColumnResize: TableColumnResizeHandler;
    menu?: ReactNode;
    onMove?: (from: string, to: string) => void;
}) {
    const handleResizeStart = (event: MouseEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();

        const startX = event.clientX;
        const startWidth = width;
        const previousCursor = document.body.style.cursor;
        const previousUserSelect = document.body.style.userSelect;

        const handleMouseMove = (moveEvent: globalThis.MouseEvent) => {
            const nextWidth = Math.min(
                maxWidth,
                Math.max(minWidth, Math.round(startWidth + moveEvent.clientX - startX)),
            );
            onColumnResize(columnKey, nextWidth);
        };
        const cleanup = () => {
            window.removeEventListener('mousemove', handleMouseMove);
            window.removeEventListener('mouseup', cleanup);
            document.body.style.cursor = previousCursor;
            document.body.style.userSelect = previousUserSelect;
        };

        document.body.style.cursor = 'col-resize';
        document.body.style.userSelect = 'none';
        window.addEventListener('mousemove', handleMouseMove);
        window.addEventListener('mouseup', cleanup);
    };

    const resizeButton = (
        <button
            type="button"
            aria-label={`调整${typeof label === 'string' ? label : '列'}列宽`}
            className={`${tableHeaderStyles.resizeHandle} management-column-resize-handle border-0 absolute bottom-0 right-[-4px] top-0 z-10 w-2 cursor-col-resize bg-transparent p-0 after:absolute after:right-[3px] after:top-0 after:h-full after:w-px after:bg-transparent after:transition-colors after:content-[''] hover:after:bg-[var(--color-brand-primary,var(--app-accent))]`}
            onClick={(event) => event.stopPropagation()}
            onMouseDown={handleResizeStart}
        />
    );

    const indicators = <>{sortDirection ? <span aria-label={sortDirection === 'asc' ? '升序排序' : '降序排序'}>{sortDirection === 'asc' ? <IconArrowUp stroke={1.5} size={12} aria-hidden="true" /> : <IconArrowDown stroke={1.5} size={12} aria-hidden="true" />}</span> : null}{frozen ? <IconPin size={12} aria-label="已冻结至此列" /> : null}</>;

    if (nested) {
        return (
            <div className={`${styles.header} relative flex h-[32px] w-full min-w-0 items-center`}>
                <div className="min-w-0 flex-1">{label}</div>
                <div className="absolute inset-y-0 end-0 flex items-center gap-1">{indicators}{menu}</div>
                {resizeButton}
            </div>
        );
    }

    return (
        <span className={`${styles.header} relative flex h-[28px] w-full min-w-0 items-center gap-1 pr-2`} draggable={Boolean(onMove)}
            onDragStart={(e) => { e.dataTransfer.setData('application/x-codrive-column', columnKey); e.dataTransfer.effectAllowed = 'move'; }}
            onDragOver={(e) => { if (e.dataTransfer.types.includes('application/x-codrive-column')) e.preventDefault(); }}
            onDrop={(e) => { e.preventDefault(); const source = e.dataTransfer.getData('application/x-codrive-column'); if (source) onMove?.(source, columnKey); }}>
            <span className="min-w-0 truncate">{label}</span>
            {indicators}
            {menu}
            {resizeButton}
        </span>
    );
}
