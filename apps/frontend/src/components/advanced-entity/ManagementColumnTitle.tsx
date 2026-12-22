import type { ReactNode } from 'react';
import { IconArrowDown, IconArrowUp } from '@/ui/icons';
import './RequirementSortPopover.css';

/** Display the applied server sort; this does not add a second sorting action. */
export function ManagementColumnTitle({ children, label, direction }: { children: ReactNode; label: string; direction?: 'asc' | 'desc' }) {
    if (!direction) return <>{children}</>;
    const text = direction === 'asc' ? '升序' : '降序';
    return <span className="requirement-sort-column-title"><span>{children}</span>
        <span className="requirement-sort-column-icon" role="img" aria-label={`${label}：${text}`} title={text}>
            {direction === 'asc' ? <IconArrowUp size={12} stroke={1.5} aria-hidden /> : <IconArrowDown size={12} stroke={1.5} aria-hidden />}
        </span>
    </span>;
}
