import { useState, type ReactElement } from 'react';
import type { EntityFieldDef } from './advancedEntityTypes';
import { EntityDraftGroupPopover } from './EntityDraftGroupPopover';

type EntityGroupPopoverProps = {
    fields: EntityFieldDef[];
    value?: string[];
    onChange: (value: string[]) => void;
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
    disabled?: boolean;
    variant?: 'legacy' | 'renewal';
    trigger?: ReactElement<{ disabled?: boolean }>;
    position?: 'top-start' | 'bottom-start';
};

/** 兼容页面自定义触发器，字段、层级及查询仍由调用方决定。 */
export function EntityGroupPopover({ fields, value, onChange, open: controlledOpen, onOpenChange, disabled, trigger, position }: EntityGroupPopoverProps) {
    const [internalOpen, setInternalOpen] = useState(false);
    return <EntityDraftGroupPopover fields={fields} value={value ?? []} onChange={onChange}
        disabled={disabled} trigger={trigger} position={position}
        open={controlledOpen ?? internalOpen} onOpenChange={(open) => {
            if (controlledOpen === undefined) setInternalOpen(open);
            onOpenChange?.(open);
        }} />;
}
