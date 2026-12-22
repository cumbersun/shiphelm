/**
 * 模块树用例集计数聚合（纯函数，不依赖 DOM / React）。
 * 后端模块接口无 count 字段，前端按已拉的集合列表（item.module_id）聚合直挂数，
 * 再按模块树父子关系把子孙的直挂数累加到祖先，得到「子树合计」（TC_M01_008/031）。
 */

export interface ModuleParentRef {
    id: string;
    parent_id?: string;
}

/**
 * 每个模块的子树集合数 = 自身直挂 + 所有后代模块直挂之和。
 * @param modules 扁平模块列表（含 parent_id）。
 * @param directCountByModuleId 各模块的直挂集合数（module_id → 数量）。
 */
export function aggregateSubtreeSetCounts(
    modules: ModuleParentRef[],
    directCountByModuleId: Map<string, number>,
): Map<string, number> {
    const childrenByParent = new Map<string, string[]>();
    for (const module of modules) {
        if (!module.parent_id) continue;
        const siblings = childrenByParent.get(module.parent_id) ?? [];
        siblings.push(module.id);
        childrenByParent.set(module.parent_id, siblings);
    }

    const memo = new Map<string, number>();
    const visiting = new Set<string>();
    const subtree = (id: string): number => {
        const cached = memo.get(id);
        if (cached !== undefined) return cached;
        // 防御环引用：遇到正在计算的祖先时只记直挂，避免无限递归。
        if (visiting.has(id)) return directCountByModuleId.get(id) ?? 0;
        visiting.add(id);
        let sum = directCountByModuleId.get(id) ?? 0;
        for (const childId of childrenByParent.get(id) ?? []) sum += subtree(childId);
        visiting.delete(id);
        memo.set(id, sum);
        return sum;
    };

    const result = new Map<string, number>();
    for (const module of modules) result.set(module.id, subtree(module.id));
    return result;
}
