export interface RelatedRequirementOption {
    value: string;
    label: string;
}

export function formatRelatedRequirementOptionLabel(req: {
    title?: string | null;
    requirementNo?: string | null;
}): string {
    const title = String(req.title ?? '').trim();
    const requirementNo = String(req.requirementNo ?? '').trim();
    if (requirementNo && title && requirementNo !== title) {
        return `${requirementNo} ${title}`;
    }
    return title || requirementNo;
}

export function toRelatedRequirementOption(req: {
    id: string;
    title?: string | null;
    requirementNo?: string | null;
}): RelatedRequirementOption {
    return {
        value: req.id,
        label: formatRelatedRequirementOptionLabel(req) || req.id,
    };
}

export function mergeRelatedRequirementOptions(
    selected: RelatedRequirementOption[],
    searched: RelatedRequirementOption[],
): RelatedRequirementOption[] {
    const merged: RelatedRequirementOption[] = [];
    const seen = new Set<string>();
    for (const option of [...selected, ...searched]) {
        const value = String(option.value ?? '').trim();
        if (!value || seen.has(value)) continue;
        seen.add(value);
        merged.push({
            value,
            label: String(option.label ?? '').trim() || value,
        });
    }
    return merged;
}

export function isRelatedRequirementSearchOptionVisible(
    search: string,
    option: string | { value?: string; label?: string },
): boolean {
    const keyword = search.trim().toLowerCase();
    if (!keyword) return true;
    const label = typeof option === 'string' ? option : String(option.label ?? option.value ?? '');
    return label.toLowerCase().includes(keyword);
}

export function buildRelatedRequirementDetailPath(
    requirementId: string,
    pathname: string,
    search: string,
): string {
    const params = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search);
    const suffix = params.toString() ? `?${params.toString()}` : '';
    const encodedId = encodeURIComponent(requirementId);
    if (pathname.startsWith('/board/')) {
        return `/board/${encodedId}${suffix}`;
    }
    return `/project-space/requirements/${encodedId}${suffix}`;
}
