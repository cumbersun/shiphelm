import { RequirementMultiValueCell } from './RequirementMultiValueCell';
import type { RequirementDisplayValue } from './requirementMultiValueModel';

/** Business lists share the requirements list's neutral tags and overflow interaction. */
export function ListBusinessLineCell({ values = [], label }: { values?: RequirementDisplayValue[]; label: string }) {
    // Some directory APIs repeat a business through multiple group relations.
    // Keep distinct IDs even when their names match; render each identity once.
    const uniqueValues = values.filter((value, index) => values.findIndex(other => other.id === value.id) === index);
    return <RequirementMultiValueCell values={uniqueValues} label={label} tone="neutral" />;
}
