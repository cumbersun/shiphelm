import type { ParentBusiness } from '@/api/parentBusinessApi';

export interface RequirementIterationOption {
    value: string;
    label: string;
    startDate?: string;
    endDate?: string;
}

export function resolveRequirementDetailSpaceId(
    requirementSpaceId?: string | null,
    urlSpaceId?: string | null,
): string | undefined {
    return requirementSpaceId?.trim() || urlSpaceId?.trim() || undefined;
}

export function resolveRequirementBusinessLineDisplayText(
    businessLines: ParentBusiness[],
    businessId?: string,
    fallbackName?: string | null,
): string {
    return findBusinessLineLabel(businessLines, businessId)
        ?? fallbackName?.trim()
        ?? '';
}

export function resolveRequirementBusinessLineDisplayTexts(
    businessLines: ParentBusiness[],
    businessIds?: string[],
): string[] {
    if (!businessIds?.length) return [];
    return businessIds.flatMap((businessId) => {
        const label = findBusinessLineLabel(businessLines, businessId);
        return label ? [label] : [];
    });
}

function findBusinessLineLabel(
    businessLines: ParentBusiness[],
    businessId?: string,
): string | undefined {
    if (!businessId) return undefined;
    for (const parent of businessLines) {
        if (parent.id === businessId) return parent.name;
        const child = parent.children?.find((item) => item.id === businessId);
        if (child) return `${parent.name} / ${child.name}`;
    }
    return undefined;
}

export function resolveRequirementIterationDisplayText(
    options: RequirementIterationOption[],
    iterationId?: string,
    fallbackName?: string | null,
): string {
    if (!iterationId) return '';
    const optionLabel = options.find((option) => option.value === iterationId)?.label?.trim();
    if (optionLabel && optionLabel !== iterationId) return optionLabel;
    return fallbackName?.trim() || '';
}
