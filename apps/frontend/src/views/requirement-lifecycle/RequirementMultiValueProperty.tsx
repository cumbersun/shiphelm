import type { ReactNode, Ref } from 'react';
import { RequirementMultiValueCell, type RequirementMultiValueTone } from '@/components/advanced-entity/RequirementMultiValueCell';
import type { RequirementDisplayValue } from '@/components/advanced-entity/requirementMultiValueModel';
import { SidebarFieldRow } from './requirementDetailSidebarRowLayout';

/** Viewing all values and entering the editor are independent actions. */
export function RequirementMultiValueProperty({ label, labelContent, values, tone, onEdit, readOnly, buttonRef, onRemove, removeDisabled }: {
    label: string; labelContent?: ReactNode; values: RequirementDisplayValue[]; tone?: RequirementMultiValueTone;
    onRemove?: (id: string) => void; removeDisabled?: boolean;
    onEdit: () => void; readOnly?: boolean; buttonRef?: Ref<HTMLButtonElement>;
}) {
    return <SidebarFieldRow className="group/multi-property">
        <span className="flex h-6 w-[72px] shrink-0 items-center property-label">{labelContent ?? label}</span>
        <span className={`property-value-surface flex h-6 min-w-0 flex-1 items-center gap-1 rounded-full px-2 ${readOnly ? '' : 'property-value-interactive transition-colors hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)] focus-within:bg-[var(--color-cmpt-button-soft,#f5f6f7)]'}`}>
            <RequirementMultiValueCell compact label={label} values={values} tone={tone} onEdit={onEdit} editDisabled={readOnly} editButtonRef={buttonRef} onRemove={onRemove} removeDisabled={removeDisabled} />
        </span>
    </SidebarFieldRow>;
}
