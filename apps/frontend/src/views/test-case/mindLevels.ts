import type { CaseMindNode, CaseMindNodeMeta } from './caseGraph';

/**
 * 脑图「层级」档位（移植 qc-infra 脑图页 该展开 / 遍历可折节点 / 设置展开层级 / 层级档位 / 符合层级）：
 * 数字档 = 展开到第 N 级分组；'case' = 分组全展开、用例可见、用例内部收起；'all' = 连用例内部一起摊开。
 * 规则单源：设置与「当前落在哪一档」共用 shouldExpand。
 */

export type LevelTarget = number | 'case' | 'all';

type NodeLike = Pick<CaseMindNode, 'id' | 'children' | 'expanded'>;
type MetaLookup = Pick<Map<string, CaseMindNodeMeta>, 'get'>;

function kindOf(meta: MetaLookup, node: NodeLike): CaseMindNodeMeta['kind'] {
    return meta.get(node.id)?.kind ?? 'root';
}

/** 给定目标档，某节点该不该展开：根恒展开；分组看层数；用例/说明/字段只有「全部」档才展开。 */
export function shouldExpand(kind: CaseMindNodeMeta['kind'], depth: number, target: LevelTarget): boolean {
    if (kind === 'root') return true;
    if (kind === 'group') return target === 'all' || target === 'case' || depth < target;
    return target === 'all';
}

/** 只走「有子节点」的节点：没有子节点就没有展开态可言。分组每深一层 depth+1，用例内部不计层。 */
function walkCollapsible(meta: MetaLookup, node: NodeLike, depth: number, fn: (node: NodeLike, depth: number) => boolean | void): void {
    if (!node.children || node.children.length === 0) return;
    if (fn(node, depth) === false) return;
    for (const child of node.children) {
        walkCollapsible(meta, child, depth + (kindOf(meta, child) === 'group' ? 1 : 0), fn);
    }
}

/** 文档实际的分组最大层数（无分组为 0） */
export function maxGroupDepth(meta: MetaLookup, root: NodeLike): number {
    let max = 0;
    const walk = (node: NodeLike, depth: number) => {
        for (const child of node.children ?? []) {
            if (kindOf(meta, child) === 'group') {
                max = Math.max(max, depth + 1);
                walk(child, depth + 1);
            }
        }
    };
    walk(root, 0);
    return max;
}

/** 档位随文档实际分组层数出，再接「用例」与「全部」 */
export function levelTargets(meta: MetaLookup, root: NodeLike): LevelTarget[] {
    const out: LevelTarget[] = [];
    for (let i = 1; i <= Math.max(1, maxGroupDepth(meta, root)); i += 1) out.push(i);
    out.push('case', 'all');
    return out;
}

/** 按目标档改各节点的 expanded（就地改，调用方再 refresh 画布） */
export function applyLevel(meta: MetaLookup, root: NodeLike, target: LevelTarget): void {
    walkCollapsible(meta, root, 0, (node, depth) => {
        node.expanded = shouldExpand(kindOf(meta, node), depth, target);
    });
}

/** 树是否正落在某一档——只按看得见的部分判：收起的枝里面什么样不参与判定 */
export function matchesLevel(meta: MetaLookup, root: NodeLike, target: LevelTarget): boolean {
    let ok = true;
    walkCollapsible(meta, root, 0, (node, depth) => {
        if (!ok) return false;
        if ((node.expanded !== false) !== shouldExpand(kindOf(meta, node), depth, target)) {
            ok = false;
            return false;
        }
        return node.expanded !== false; // 收起的枝：往下看不见
    });
    return ok;
}

/** 当前树真正落在的那一档（同时符合多档取最前）；哪档都不符返回 null，一个都不亮 */
export function currentLevel(meta: MetaLookup, root: NodeLike): LevelTarget | null {
    for (const target of levelTargets(meta, root)) {
        if (matchesLevel(meta, root, target)) return target;
    }
    return null;
}
