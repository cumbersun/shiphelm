import { Tooltip } from '@gate/gate-ui';
import { IconPlus } from '@/ui/icons';
import { ColumnConfigPopover } from '@/components/advanced-entity/ColumnConfigPopover';
import type { EntityColumnConfig, EntityColumnDef } from '@/components/advanced-entity/advancedEntityTypes';

export function QueryViewColumnConfigHeader<Row>({ columns, value, onChange }: {
    columns: EntityColumnDef<Row>[];
    value: EntityColumnConfig;
    onChange: (value: EntityColumnConfig) => void;
}) {
    return <ColumnConfigPopover columns={columns} value={value} onChange={onChange} trigger={
        <span className="inline-flex"><Tooltip label="列配置" events={{ hover: true, focus: true, touch: true }}>
            <button type="button" aria-label="列配置" className="inline-flex size-[28px] cursor-pointer items-center justify-center rounded border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)] hover:bg-[var(--color-bg-secondary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-secondary)]">
                <IconPlus size={18} stroke={1.5} aria-hidden="true" />
            </button>
        </Tooltip></span>
    } />;
}
