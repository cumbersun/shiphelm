import './propertyDisplay.css';

/** Text hints for empty detail/create properties; never replace loading or unavailable reasons. */
export function PropertyEmptyValue({ kind = 'text', label, field, readOnly = false, action = '选择' }: {
    kind?: 'text' | 'person'; label?: string; field?: string; readOnly?: boolean; action?: '选择' | '填写' | '设置';
}) {
    const hint = label ?? (field ? `${readOnly ? '未设置' : action}${field}` : kind === 'person' ? '选择人员' : '未设置');
    return <span className="property-empty-value" title={hint}>{hint}</span>;
}
