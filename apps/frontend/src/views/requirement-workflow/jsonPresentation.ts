/** A constrained description carried in result data, never executable markup. */
export interface JSONPresentation {
    mode: 'LIST';
    listField: string;
    titleField: string;
    linkField?: string;
    detailFields?: { field: string; label: string }[];
    notesField?: string;
    onlyLinked?: boolean;
    showRaw?: boolean;
    emptyText?: string;
    filteredEmptyText?: string;
}
function object(value: unknown): value is Record<string, unknown> {
    return !!value && typeof value === 'object' && !Array.isArray(value);
}
function text(value: unknown): value is string {
    return typeof value === 'string' && !!value.trim() && [...value].length <= 200;
}
export function parseJSONPresentation(value: unknown): JSONPresentation | undefined {
    const keys = ['mode', 'listField', 'titleField', 'linkField', 'detailFields', 'notesField', 'onlyLinked', 'showRaw', 'emptyText', 'filteredEmptyText'];
    if (!object(value) || Object.keys(value).some(key => !keys.includes(key)) || value.mode !== 'LIST' || !text(value.listField) || !text(value.titleField)) return undefined;
    for (const key of ['linkField', 'notesField', 'emptyText', 'filteredEmptyText']) if (value[key] !== undefined && !text(value[key])) return undefined;
    for (const key of ['onlyLinked', 'showRaw']) if (value[key] !== undefined && typeof value[key] !== 'boolean') return undefined;
    if (value.onlyLinked && !value.linkField) return undefined;
    if (value.detailFields !== undefined && !parseDetailFields(value.detailFields)) return undefined;
    return value as unknown as JSONPresentation;
}

export function parseDetailFields(value: unknown): { field: string; label: string }[] | undefined {
    if (!Array.isArray(value) || value.length > 20 || value.some(item => !object(item) || Object.keys(item).some(key => !['field', 'label'].includes(key)) || !text(item.field) || !text(item.label))) return undefined;
    if (new Set(value.map(item => item.field)).size !== value.length) return undefined;
    return value;
}
