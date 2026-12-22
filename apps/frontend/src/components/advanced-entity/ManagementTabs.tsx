import { Tabs } from '@gate/gate-ui';
import { MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES, MANAGEMENT_PRIMARY_TAB_SIZE } from './managementListStyles';

export interface ManagementTabItem {
    value: string;
    label: string;
    count?: number;
}

/** 管理列表第二行的视图 Tab（全部 / 我创建的 …）：需求管理视图 Tab 与各 Hub 列表共用同一外观。 */
export function ManagementTabs({ items, value, onChange, className, ariaLabel }: {
    items: ManagementTabItem[];
    value?: string | null;
    onChange: (value: string) => void;
    className?: string;
    ariaLabel?: string;
}) {
    return (
        <Tabs
            type="primary"
            size={MANAGEMENT_PRIMARY_TAB_SIZE}
            value={value ?? null}
            removeTabsPx
            removeAnimation
            className={className}
            classNames={MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES}
            onChange={(next) => { if (next) onChange(next); }}
        >
            <Tabs.List aria-label={ariaLabel}>
                {items.map((item) => <Tabs.Tab key={item.value} value={item.value}>{item.label}{item.count ? <span className="ml-1.5 text-[12px] font-normal text-[var(--color-text-text-secondary)]">{item.count}</span> : null}</Tabs.Tab>)}
            </Tabs.List>
        </Tabs>
    );
}
