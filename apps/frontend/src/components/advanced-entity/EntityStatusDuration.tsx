import type { ReactNode } from 'react';
import { formatStatusDuration, type EntityActiveTime } from './entityActiveDays';

/** List-only secondary copy; keeps status icons, labels and interactions unchanged. */
export function EntityStatusDuration({ children, entity, kind, status }: {
    children: ReactNode;
    entity: EntityActiveTime;
    kind: 'requirement' | 'bug';
    status?: string | null;
}) {
    const duration = formatStatusDuration(kind, status, entity);
    return <span className="inline-flex max-w-full min-w-0 items-center gap-2 align-middle">
        {children}
        {duration && <span className="min-w-0 truncate text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]" title={duration}>{duration}</span>}
    </span>;
}
