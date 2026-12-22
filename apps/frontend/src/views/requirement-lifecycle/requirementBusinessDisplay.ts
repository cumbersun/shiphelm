import { resolveBusinessLineOptionSelection, type BusinessLineCascaderOption } from '@/api/parentBusinessApi';

/** Display dictionaries may include existing cross-space values absent from selectable options. */
export function resolveRequirementBusinessName(id: string, options: BusinessLineCascaderOption[], labels?: Record<string, string>) {
    const label = labels?.[id]?.trim();
    if (label && label !== id) return label;
    const optionName = resolveBusinessLineOptionSelection(options, id)?.name?.trim();
    return optionName && optionName !== id ? optionName : undefined;
}

export function requirementBusinessLabel(id: string, options: BusinessLineCascaderOption[], labels?: Record<string, string>, loading = false, failed = false) {
    return resolveRequirementBusinessName(id, options, labels)
        ?? (loading ? '名称加载中…' : failed ? '名称加载失败' : '业务线不可用');
}

/** Sort presentation only; keep persisted IDs and editing order unchanged. */
export function requirementBusinessDisplayItems(ids: string[], options: BusinessLineCascaderOption[], labels?: Record<string, string>, loading = false, failed = false) {
    return [...new Set(ids)].map(id => ({
        id,
        label: requirementBusinessLabel(id, options, labels, loading, failed),
        unavailable: !loading && !failed && !resolveRequirementBusinessName(id, options, labels),
    })).sort((a, b) => Number(a.unavailable) - Number(b.unavailable));
}
