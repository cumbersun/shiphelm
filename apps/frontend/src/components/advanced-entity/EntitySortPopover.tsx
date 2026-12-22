import { useState } from 'react';
import type { ButtonProps } from 'antd';
import type { EntityFieldDef, EntitySortRule } from './advancedEntityTypes';
import { EntityDraftSortPopover } from './EntityDraftSortPopover';

type EntitySortPopoverProps = {
    fields: EntityFieldDef[];
    value?: EntitySortRule[];
    onChange: (rules: EntitySortRule[]) => void;
    size?: ButtonProps['size'];
    variant?: 'legacy' | 'renewal';
    position?: 'top-start' | 'bottom-start';
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
};

/** 兼容旧入口，复用需求同款草稿面板；旧入口的重置仍清空排序。 */
export function EntitySortPopover({ fields, value, onChange, position, open: controlledOpen, onOpenChange }: EntitySortPopoverProps) {
    const [internalOpen, setInternalOpen] = useState(false);
    return <EntityDraftSortPopover fields={fields} value={value} onChange={onChange} defaultValue={[]}
        position={position} open={controlledOpen ?? internalOpen} onOpenChange={(open) => {
            if (controlledOpen === undefined) setInternalOpen(open);
            onOpenChange?.(open);
        }} />;
}
