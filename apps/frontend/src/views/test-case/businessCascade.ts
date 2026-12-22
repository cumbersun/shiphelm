import type { BusinessLineCascaderOption } from '@/api/parentBusinessApi';

/**
 * 业务线级联树按能力位裁剪（§9.2：available_business_ids）。
 * 规则：可选节点仅保留 id ∈ available 的业务线；不在名单但仍有存活子节点的层级
 * 降级为分组节点（nonSelectable）；空分支整枝剪掉（含空间层）。
 */
export function pruneBusinessCascadeByAvailable(
    options: BusinessLineCascaderOption[],
    availableBusinessIds: readonly string[],
): BusinessLineCascaderOption[] {
    const available = new Set(availableBusinessIds);
    const prune = (nodes: BusinessLineCascaderOption[]): BusinessLineCascaderOption[] =>
        nodes.flatMap((node) => {
            const children = node.children ? prune(node.children) : [];
            const selectable = !node.nonSelectable && available.has(node.value);
            if (!selectable && children.length === 0) return [];
            return [{
                ...node,
                nonSelectable: selectable ? node.nonSelectable : true,
                children: children.length > 0 ? children : undefined,
            }];
        });
    return prune(options);
}
