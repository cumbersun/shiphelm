import { parseDetailFields } from './jsonPresentation';

export function MaterialDetails({ metadata, display }: { metadata?: unknown; display?: unknown }) {
    if (!metadata || typeof metadata !== 'object' || Array.isArray(metadata) || !display || typeof display !== 'object' || Array.isArray(display)) return null;
    if (Object.keys(display).some(key => key !== 'detailFields')) return null;
    const fields = parseDetailFields((display as Record<string, unknown>).detailFields);
    if (!fields) return null;
    return <DetailFields data={metadata as Record<string, unknown>} fields={fields} />;
}

export function DetailFields({ data, fields }: { data: Record<string, unknown>; fields?: { field: string; label: string }[] }) {
    return <>{fields?.map(({ field, label }) => {
        const value = Object.prototype.hasOwnProperty.call(data, field) ? data[field] : undefined;
        if ((typeof value !== 'string' && typeof value !== 'number' && typeof value !== 'boolean') || (typeof value === 'string' && !value.trim()) || (typeof value === 'number' && !Number.isFinite(value))) return null;
        return <span className="wf-material-meta" key={field}>{label}：{String(value)}</span>;
    })}</>;
}
