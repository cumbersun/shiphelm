import type { ReactNode } from 'react';

/** Capture input and portalled calendar keys before the enclosing detail drawer. */
export function TaskScheduleEscapeBoundary({ open, onEscape, children }: {
    open: boolean;
    onEscape: () => void;
    children: ReactNode;
}) {
    return (
        <div className="contents" onKeyDownCapture={(event) => {
            if (!open || event.key !== 'Escape') return;
            event.stopPropagation();
            if (event.nativeEvent.isComposing) return;
            event.preventDefault();
            onEscape();
        }}>
            {children}
        </div>
    );
}
