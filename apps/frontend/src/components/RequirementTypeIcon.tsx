import { IconFileText, IconLayoutGrid, IconMap, IconRocket, IconUsers } from '@/ui/icons';

/** Display only: template options still come from the existing API. */
export function RequirementTypeIcon({ type, name }: { type?: string; name?: string }) {
    const label = name?.trim();
    const Icon = label === '分站需求' ? IconMap
        : type === 'QUICK_OPT' ? IconRocket
            : type === 'PRODUCT' ? IconLayoutGrid
                : label === '快速优化' || label === '快速优化需求' ? IconRocket
                    : label === '产品需求-DRDT' ? IconFileText
                        : label === '人力需求' ? IconUsers
                            : IconLayoutGrid;

    return <Icon size={16} stroke={1.5} aria-hidden="true" className="shrink-0 text-[var(--color-text-text-secondary,var(--app-text-secondary))]" />;
}
