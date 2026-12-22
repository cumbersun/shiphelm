import type { ViewManagementCatalog } from '@/api/queryViewManagementApi';

export type ViewReadScopeBusinessOption = {
    id: string;
    label: string;
    pathLabel: string;
    parentId?: string;
    depth: number;
    memberCount?: number;
    unavailable?: boolean;
};

export function buildViewReadScopeOptions(businesses: ViewManagementCatalog['businesses'], selectedBusinessIds: string[]): ViewReadScopeBusinessOption[] {
    const rows: ViewReadScopeBusinessOption[] = [];
    const append = (business: ViewManagementCatalog['businesses'][number], depth: number, parentName?: string) => {
        rows.push({ id: business.id, label: business.name, pathLabel: parentName ? `${parentName} / ${business.name}` : business.name,
            parentId: depth ? business.parentId : undefined, depth, memberCount: business.memberIds?.length });
        businesses.filter(child => child.parentId === business.id).forEach(child => append(child, depth + 1, business.name));
    };
    businesses.filter(business => !business.parentId || !businesses.some(parent => parent.id === business.parentId)).forEach(business => append(business, 0));
    selectedBusinessIds.filter(id => !businesses.some(business => business.id === id)).forEach(id => rows.push({ id, label: '已失效的业务线', pathLabel: '已失效的业务线', depth: 0, unavailable: true }));
    return rows;
}

export function visibleViewReadScopeBusinesses(options: ViewReadScopeBusinessOption[], expanded: Set<string>, keyword: string): ViewReadScopeBusinessOption[] {
    const query = keyword.trim().toLocaleLowerCase();
    if (!query) return options.filter(option => !option.parentId || expanded.has(option.parentId));
    const matches = options.filter(option => option.pathLabel.toLocaleLowerCase().includes(query));
    const retained = new Set(matches.flatMap(option => [option.id, ...(option.parentId ? [option.parentId] : [])]));
    return options.filter(option => retained.has(option.id));
}

/** Preserve parent grants so future child businesses inherit access on every read. */
export function normalizeViewReadScopeBusinessIds(options: ViewReadScopeBusinessOption[], ids: string[]): string[] {
    const selected = new Set(ids);
    return [...selected].filter(id => {
        const parentId = options.find(option => option.id === id)?.parentId;
        return !parentId || !selected.has(parentId);
    });
}

export function viewReadScopeBusinessSelection(options: ViewReadScopeBusinessOption[], ids: string[], id: string) {
    const option = options.find(item => item.id === id);
    if (ids.includes(id) || (option?.parentId && ids.includes(option.parentId))) return { checked: true, indeterminate: false };
    const children = options.filter(item => item.parentId === id);
    const count = children.filter(child => ids.includes(child.id)).length;
    return { checked: children.length > 0 && count === children.length, indeterminate: count > 0 && count < children.length };
}

export function toggleViewReadScopeBusiness(options: ViewReadScopeBusinessOption[], ids: string[], id: string): string[] {
    const selected = normalizeViewReadScopeBusinessIds(options, ids);
    const option = options.find(item => item.id === id);
    const children = options.filter(item => item.parentId === id).map(item => item.id);
    if (children.length) {
        return viewReadScopeBusinessSelection(options, selected, id).checked
            ? selected.filter(value => value !== id && !children.includes(value))
            : [...selected.filter(value => !children.includes(value)), id];
    }
    if (option?.parentId && selected.includes(option.parentId)) {
        const siblings = options.filter(item => item.parentId === option.parentId && item.id !== id).map(item => item.id);
        return [...selected.filter(value => value !== option.parentId), ...siblings];
    }
    return selected.includes(id) ? selected.filter(value => value !== id) : [...selected, id];
}
