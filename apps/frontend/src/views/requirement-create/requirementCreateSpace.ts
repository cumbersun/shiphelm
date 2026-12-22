import type { BusinessSpaceTree } from '@/api/parentBusinessApi';

/** 创建/复制需求时，归属空间取主导业务线所属空间，回退到当前入口空间。 */
export function resolveRequirementCreateSpaceId(params: {
    leadBusinessSpaceId?: string | null;
    fallbackSpaceId?: string | null;
}): string | undefined {
    const fromLead = params.leadBusinessSpaceId?.trim();
    if (fromLead) return fromLead;
    const fallback = params.fallbackSpaceId?.trim();
    return fallback || undefined;
}

/** 从业务线树节点上取 spaceId（businesses-tree 节点自带）。 */
export function resolveLeadBusinessSpaceId(params: {
    optionSpaceId?: string | null;
    businessSpaceId?: string | null;
}): string | undefined {
    const fromOption = params.optionSpaceId?.trim();
    if (fromOption) return fromOption;
    const fromBusiness = params.businessSpaceId?.trim();
    return fromBusiness || undefined;
}

/**
 * 在 businesses-tree 原始数据里查找业务线所属 spaceId（含二级子业务线）。
 * flattenBusinessTree 只展平一级，二级业务线必须走这里。
 */
export function findBusinessSpaceIdInTree(
    spaces: BusinessSpaceTree[],
    businessId?: string | null,
): string | undefined {
    const id = businessId?.trim();
    if (!id) return undefined;
    for (const space of spaces) {
        const spaceId = space.id?.trim();
        for (const parent of space.businesses ?? []) {
            if (parent.id === id) {
                return parent.spaceId?.trim() || spaceId || undefined;
            }
            for (const child of parent.children ?? []) {
                if (child.id === id) {
                    return child.spaceId?.trim() || parent.spaceId?.trim() || spaceId || undefined;
                }
            }
        }
    }
    return undefined;
}
