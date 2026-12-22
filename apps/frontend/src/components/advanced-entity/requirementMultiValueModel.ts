import { readSafeJsonPath, type QueryViewSchemaColumn } from './queryViewPageModel';

export type RequirementDisplayValue = { id: string; label: string };
export const REQUIREMENT_MULTI_VALUE_FIELDS = ['lead_business', 'collaborator_business', 'tags', 'info_review_sites', 'related_requirements'] as const;
const missingLabels: Record<string, string> = { lead_business: '业务线不可用', collaborator_business: '业务线不可用', tags: '标签不可用', info_review_sites: '站点不可用', related_requirements: '需求不可用' };

/** Keep identity and labels separate; punctuation in a name is not a delimiter. */
export function mapRequirementMultiValues(item: Record<string, unknown>, columns: QueryViewSchemaColumn[], dicts?: Record<string, Record<string, string>>) {
    return Object.fromEntries(columns.filter(column => REQUIREMENT_MULTI_VALUE_FIELDS.some(key => key === column.key)).map(column => {
        const raw = readSafeJsonPath(item, column.jsonPath);
        const values = Array.isArray(raw) ? raw : raw == null || raw === '' ? [] : [raw];
        const dictionary = dicts?.[column.dictKey ?? column.key];
        const tags = Array.isArray(item.tags) ? item.tags as Array<{ id?: string; name?: string }> : [];
        const seen = new Set<string>();
        return [column.key, values.flatMap(value => {
            if (typeof value !== 'string' && typeof value !== 'number') return [];
            const id = String(value).trim();
            if (!id || seen.has(id)) return [];
            seen.add(id);
            const label = dictionary?.[id] || (column.key === 'tags' ? tags.find(tag => tag.id === id)?.name : undefined);
            return [{ id, label: label && label !== id ? label : column.key === 'info_review_sites' && label ? label : missingLabels[column.key] }];
        })];
    })) as Record<string, RequirementDisplayValue[]>;
}

/** Reserve the actual +N width before deciding which complete tags fit. */
export function fitRequirementTags(widths: number[], available: number, moreWidth: (hidden: number) => number, gap = 4, rows = 1) {
    if (!widths.length) return 0;
    if (rows > 1) {
        const fits = (items: number[]) => {
            let row = 1, used = 0;
            for (const naturalWidth of items) {
                const width = Math.min(naturalWidth, Math.max(0, available));
                if (used > 0 && used + gap + width > available) { row += 1; used = 0; }
                used += (used > 0 ? gap : 0) + width;
            }
            return row <= rows;
        };
        if (fits(widths)) return widths.length;
        for (let count = widths.length - 1; count > 0; count -= 1) {
            if (fits([...widths.slice(0, count), moreWidth(widths.length - count)])) return count;
        }
        return 1;
    }
    const total = widths.reduce((sum, width) => sum + width, 0) + gap * (widths.length - 1);
    if (total <= available) return widths.length;
    let used = 0;
    for (let count = 1; count < widths.length; count += 1) {
        used += widths[count - 1] + (count > 1 ? gap : 0);
        if (used + gap + moreWidth(widths.length - count) > available) return Math.max(1, count - 1);
    }
    return Math.max(1, widths.length - 1);
}
