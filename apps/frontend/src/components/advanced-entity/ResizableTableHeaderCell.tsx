import { useEffect, useRef, type MouseEvent, type ThHTMLAttributes } from 'react';

export type TableColumnResizeHandler = (columnKey: string, width: number) => void;

export type ResizableTableHeaderCellProps = ThHTMLAttributes<HTMLTableCellElement> & {
    columnKey?: string;
    width?: number;
    minWidth?: number;
    maxWidth?: number;
    resizable?: boolean;
    onColumnResize?: TableColumnResizeHandler;
};

export function ResizableTableHeaderCell({
    children,
    columnKey,
    width,
    minWidth = 80,
    maxWidth = 640,
    resizable,
    onColumnResize,
    className,
    style,
    ...rest
}: ResizableTableHeaderCellProps) {
    const cleanupRef = useRef<(() => void) | null>(null);

    useEffect(() => () => cleanupRef.current?.(), []);

    const handleResizeStart = (event: MouseEvent<HTMLSpanElement>) => {
        if (!columnKey || !width || !onColumnResize) return;
        event.preventDefault();
        event.stopPropagation();

        cleanupRef.current?.();
        const handle = event.currentTarget;
        handle.dataset.resizing = 'true';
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
            delete handle.dataset.resizing;
            cleanupRef.current = null;
        };

        cleanupRef.current = cleanup;
        document.body.style.cursor = 'col-resize';
        document.body.style.userSelect = 'none';
        window.addEventListener('mousemove', handleMouseMove);
        window.addEventListener('mouseup', cleanup);
    };

    return (
        <th
            {...rest}
            className={[className, 'relative'].filter(Boolean).join(' ')}
            style={{ ...style, width, minWidth: width }}
        >
            {children}
            {resizable && columnKey && width ? (
                <span
                    aria-hidden="true"
                    className="management-column-resize-handle absolute right-0 top-0 z-10 h-full w-2 cursor-col-resize select-none bg-transparent after:absolute after:right-0 after:top-0 after:h-full after:w-px after:bg-transparent after:transition-colors after:content-[''] hover:after:bg-[var(--app-accent)]"
                    onClick={(resizeEvent) => resizeEvent.stopPropagation()}
                    onMouseDown={handleResizeStart}
                />
            ) : null}
        </th>
    );
}
