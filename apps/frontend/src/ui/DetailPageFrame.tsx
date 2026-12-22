import type { ReactNode } from 'react';
import './DetailPageFrame.css';

/** Standalone detail pages retain drawer-like breathing room in narrow content areas. */
export function DetailPageFrame({ children, embedded = false }: { children: ReactNode; embedded?: boolean }) {
    if (embedded) return <>{children}</>;
    return <div className="detail-page-frame"><div className="detail-page-frame-content">{children}</div></div>;
}
