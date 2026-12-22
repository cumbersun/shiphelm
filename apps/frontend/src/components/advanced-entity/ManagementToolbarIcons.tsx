import { IconArrowsSort, IconColumns3, IconFilter, IconLayoutGrid, IconListTree } from '@/ui/icons';

type ManagementToolbarIconProps = { className?: string };

export function ManagementFilterIcon({ className }: ManagementToolbarIconProps) {
    return <IconFilter size={14} stroke={1.5} className={className} aria-hidden="true" />;
}
export function ManagementSortIcon({ className }: ManagementToolbarIconProps) {
    return <IconArrowsSort size={14} stroke={1.5} className={className} aria-hidden="true" />;
}
export function ManagementGroupIcon({ className }: ManagementToolbarIconProps) {
    return <IconListTree size={14} stroke={1.5} className={className} aria-hidden="true" />;
}
export function ManagementSaveViewIcon({ className }: ManagementToolbarIconProps) {
    return <IconLayoutGrid size={14} stroke={1.5} className={className} aria-hidden="true" />;
}
export function ManagementColumnConfigIcon({ className, size = 14 }: ManagementToolbarIconProps & { size?: number }) {
    return <IconColumns3 size={size} stroke={1.5} className={className} aria-hidden="true" />;
}
