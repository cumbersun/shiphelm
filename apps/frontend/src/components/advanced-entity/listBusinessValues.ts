import { queryViewColumnMatches, readSafeJsonPath, type QueryViewSchemaColumn } from './queryViewPageModel';
import type { RequirementDisplayValue } from './requirementMultiValueModel';

export function isListBusinessColumn(column: QueryViewSchemaColumn) {
    return queryViewColumnMatches(column, ['lead_business', 'lead_business_id', 'leadBusiness', 'business', 'business_id', 'businessLineId', 'primary_business', 'primary_business_id', 'initiator_business', 'initiating_business', 'collaborator_business', 'collaboration_business', 'collaboration_business_ids', 'business_ids']);
}

/** Preserve identities: punctuation inside a business name is not a list separator. */
export function businessDisplayValues(raw: unknown, dictionary?: Record<string, string>): RequirementDisplayValue[] {
    const values = Array.isArray(raw) ? raw : raw == null || raw === '' ? [] : [raw];
    const seen = new Set<string>();
    return values.flatMap(value => {
        if (typeof value !== 'string' && typeof value !== 'number') return [];
        const id = String(value).trim();
        if (!id || seen.has(id)) return [];
        seen.add(id);
        return [{ id, label: dictionary?.[id] || '业务线不可用' }];
    });
}

export function mapListBusinessValues(item: Record<string, unknown>, columns: QueryViewSchemaColumn[], dicts?: Record<string, Record<string, string>>) {
    return Object.fromEntries(columns.filter(isListBusinessColumn).map(column => [column.key,
        businessDisplayValues(readSafeJsonPath(item, column.jsonPath), dicts?.[column.dictKey ?? column.key]),
    ]));
}
