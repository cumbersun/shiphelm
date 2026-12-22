import { useState, type ReactElement } from 'react';
import type { ButtonProps } from 'antd';
import type { EntityColumnConfig, EntityColumnDef, EntityFieldDef } from './advancedEntityTypes';
import { EntityDraftColumnConfigPopover } from './EntityDraftColumnConfigPopover';

type ColumnConfigPopoverProps<Row> = {
    columns: EntityColumnDef<Row>[];
    fields?: EntityFieldDef[];
    value: EntityColumnConfig;
    defaultValue?: EntityColumnConfig;
    onChange: (value: EntityColumnConfig) => void;
    size?: ButtonProps['size'];
    variant?: 'legacy' | 'renewal';
    iconOnly?: boolean;
    trigger?: ReactElement;
    requiredKeys?: string[];
};

/** Compatibility adapter: share the requirement draft UI without offering unsupported pinning. */
export function ColumnConfigPopover<Row>({ columns, fields = [], value, defaultValue, onChange,
    iconOnly = false, trigger, requiredKeys }: ColumnConfigPopoverProps<Row>) {
    const [open, setOpen] = useState(false);
    return <EntityDraftColumnConfigPopover columns={columns} fields={fields} value={value}
        defaultValue={defaultValue} onChange={onChange} open={open} onOpenChange={setOpen}
        iconOnly={iconOnly} trigger={trigger} enablePinning={false} requiredKeys={requiredKeys} />;
}
