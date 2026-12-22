import type { CaseGraphCase, CaseGraphGroup } from '@/api/testCase';
import { CASE_PRIO, CASE_STATUS, CASE_STATUS_FIELD, caseStatusName, normalizePriority } from './markdownFields';

/**
 * 脑图筛选条（移植 qc-infra 脑图页的 applyCaseFilters / collectSubtreeModuleIds / fill*FilterOptions）：
 * 重要性（P0~P3 四档常驻 + 未标）/ 模块（选中模块含其子孙）/ 日期（最近更新日）/ 类型 / 状态（未标用 __none__ 档）。
 * 纯函数：输入当前用例与分组，输出放行的用例 id 集合与各档计数。
 */

export const NONE_FILTER_VALUE = '__none__';

export interface CaseFilterState {
    status: Set<string>;
    prio: Set<string>;
    type: Set<string>;
    module: Set<string>;
    date: string;
}

export function emptyCaseFilters(): CaseFilterState {
    return { status: new Set(), prio: new Set(), type: new Set(), module: new Set(), date: '' };
}

export function countCaseFilterSelections(filters: CaseFilterState): number {
    return filters.status.size + filters.prio.size + filters.type.size + filters.module.size + (filters.date ? 1 : 0);
}

export function hasActiveCaseFilters(filters: CaseFilterState): boolean {
    return countCaseFilterSelections(filters) > 0;
}

export function casePrioOf(caseItem: CaseGraphCase): string {
    return normalizePriority(caseItem.data.level);
}

export function caseTypeOf(caseItem: CaseGraphCase): string {
    return (caseItem.data.test_type ?? '').trim();
}

export function caseStatusKey(caseItem: CaseGraphCase): string {
    return caseStatusName(caseItem.data.custom_fields?.[CASE_STATUS_FIELD]);
}

/** 最近更新日（服务端按版本链算出的 updated_at，yyyy-mm-dd）；没有记录返回 ''。 */
export function caseUpdatedDay(caseItem: CaseGraphCase): string {
    return (caseItem.updated_at ?? '').slice(0, 10);
}

/** 某分组及其全部子孙的 id 集合 */
export function collectSubtreeGroupIds(groups: CaseGraphGroup[], rootId: string): Set<string> {
    const children = new Map<string, string[]>();
    for (const group of groups) {
        const key = group.parent_id ?? '';
        children.set(key, [...(children.get(key) ?? []), group.id]);
    }
    const ids = new Set<string>();
    const walk = (id: string) => {
        if (ids.has(id)) return;
        ids.add(id);
        for (const child of children.get(id) ?? []) walk(child);
    };
    walk(rootId);
    return ids;
}

/** 放行的用例 id；没有任何筛选条件返回 null（= 全放行）。临时用例（本批新建）始终放行。 */
export function filterCaseIds(cases: CaseGraphCase[], groups: CaseGraphGroup[], filters: CaseFilterState): Set<string> | null {
    if (!hasActiveCaseFilters(filters)) return null;
    let allowedGroups: Set<string> | null = null;
    if (filters.module.size) {
        allowedGroups = new Set();
        for (const id of filters.module) {
            for (const gid of collectSubtreeGroupIds(groups, id)) allowedGroups.add(gid);
        }
    }
    const out = new Set<string>();
    for (const caseItem of cases) {
        if (caseItem.display_no <= 0 && caseItem.lifecycle === 'DRAFT') {
            out.add(caseItem.id);
            continue;
        }
        if (filters.status.size && !filters.status.has(caseStatusKey(caseItem) || NONE_FILTER_VALUE)) continue;
        if (filters.prio.size && !filters.prio.has(casePrioOf(caseItem) || NONE_FILTER_VALUE)) continue;
        if (filters.type.size && !filters.type.has(caseTypeOf(caseItem) || NONE_FILTER_VALUE)) continue;
        if (filters.date && caseUpdatedDay(caseItem) !== filters.date) continue;
        if (allowedGroups && !allowedGroups.has(caseItem.group_id ?? '')) continue;
        out.add(caseItem.id);
    }
    return out;
}

export interface FilterOption {
    value: string;
    label: string;
    count: number;
    /** 状态档的颜色（pill 描边） */
    color?: string;
}

export interface CaseFilterOptions {
    prio: FilterOption[];
    status: FilterOption[];
    type: FilterOption[];
    date: FilterOption[];
}

/** 各档计数：重要性四档常驻、「未标」只在真有漏标时才出现；状态/类型只列出现过的；日期按最近更新日倒序。 */
export function collectCaseFilterOptions(cases: CaseGraphCase[]): CaseFilterOptions {
    const count = (keyOf: (caseItem: CaseGraphCase) => string) => {
        const map = new Map<string, number>();
        for (const caseItem of cases) {
            const key = keyOf(caseItem);
            map.set(key, (map.get(key) ?? 0) + 1);
        }
        return map;
    };
    const prioCount = count(casePrioOf);
    const prio: FilterOption[] = CASE_PRIO.map((def) => ({ value: def.name, label: `${def.name} ${def.label}`, count: prioCount.get(def.name) ?? 0 }));
    if (prioCount.get('')) prio.push({ value: NONE_FILTER_VALUE, label: '未标', count: prioCount.get('') ?? 0 });

    const statusCount = count(caseStatusKey);
    const status: FilterOption[] = CASE_STATUS
        .filter((def) => statusCount.get(def.name))
        .map((def) => ({ value: def.name, label: `${def.icon} ${def.name}`, count: statusCount.get(def.name) ?? 0, color: def.color }));
    if (statusCount.get('')) status.push({ value: NONE_FILTER_VALUE, label: '⚪ 未标', count: statusCount.get('') ?? 0 });

    const typeCount = count(caseTypeOf);
    const type: FilterOption[] = [...typeCount.entries()]
        .filter(([key]) => key)
        .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-Hans-CN'))
        .map(([key, n]) => ({ value: key, label: key, count: n }));
    if (typeCount.get('')) type.push({ value: NONE_FILTER_VALUE, label: '未标', count: typeCount.get('') ?? 0 });

    const dateCount = count(caseUpdatedDay);
    const date: FilterOption[] = [...dateCount.entries()]
        .filter(([key]) => key)
        .sort((a, b) => (a[0] < b[0] ? 1 : -1))
        .map(([key, n]) => ({ value: key, label: key, count: n }));
    return { prio, status, type, date };
}
