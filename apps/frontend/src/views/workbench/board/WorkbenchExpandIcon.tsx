import { IconLayoutBottombarCollapse, IconLayoutNavbarCollapse } from '@/ui/icons';

export function WorkbenchExpandIcon({ size = 14, collapsed }: { size?: number; collapsed: boolean }) {
    const Icon = collapsed ? IconLayoutBottombarCollapse : IconLayoutNavbarCollapse;
    return <Icon size={size} stroke={1.5} aria-hidden="true" className="shrink-0" />;
}
