import type { Ref } from 'react';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';

/** Compact property values inside an existing trigger; no new editing or saving behavior. */
export function PropertyValueTags({ label, values, editing = false, readOnly = false, onEdit, editButtonRef }: { label: string; values: string[]; editing?: boolean; readOnly?: boolean; onEdit?: () => void; editButtonRef?: Ref<HTMLButtonElement> }) {
    return <RequirementMultiValueCell compact preview={!onEdit} bubbleValueClick={!onEdit} onEdit={onEdit} editButtonRef={editButtonRef} editDisabled={readOnly} previewReadOnly={readOnly} tone="neutral" label={label} emptyLabel={`${readOnly ? '未设置' : '选择'}${label}`}
        values={values.map((value, index) => ({ id: `${index}:${value}`, label: value }))} previewDisabled={editing} />;
}
