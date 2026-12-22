import type {
    CaseCommitConflictItem,
    CaseData,
    CaseDraftNewGroup,
    CaseDraftOp,
    CaseDraftPatch,
    CaseFieldDefItem,
    CaseGraphCase,
    CaseGraphResponse,
} from '@/api/testCase';
import { CASE_MIND_ROOT_ID } from './caseGraph';

/**
 * 个人草稿纯函数层：本地草稿状态（reducer）、脑图节点分类、草稿叠加到 graph、
 * 冲突归约（merge 选边 / commit 以我的为准）。不依赖 DOM / React / mind-elixir 运行时。
 *
 * 键约定：ops 的 key 对既有用例 = case id；对草稿新建用例 = 临时键（mind-elixir 生成的
 * 节点 id 或工具栏生成的 tmpc- 前缀 id）。new_groups 的 temp_id 同理（tmpg- 前缀或节点 id）。
 * 画布节点 id：既有/重建后的节点带 `c__`/`g__` 前缀；运行时新建节点为裸临时键。
 */

export const TEMP_CASE_NODE_PREFIX = 'tmpc-';
export const TEMP_GROUP_NODE_PREFIX = 'tmpg-';

export interface CaseDraftLocalState {
    ops: Record<string, CaseDraftOp>;
    newGroups: CaseDraftNewGroup[];
    draftRev: number;
    structureBaseVersion: number;
    /** 单调递增编辑序号；seq > savedSeq 即有未推送到服务端的改动 */
    seq: number;
    savedSeq: number;
}

export const initialCaseDraftState: CaseDraftLocalState = {
    ops: {},
    newGroups: [],
    draftRev: 0,
    structureBaseVersion: 0,
    seq: 0,
    savedSeq: 0,
};

export type CaseDraftAction =
    | { type: 'load'; patch: CaseDraftPatch; draftRev: number; structureBaseVersion: number }
    | { type: 'syncServer'; patch: CaseDraftPatch; draftRev: number }
    | { type: 'saved'; draftRev: number; seq: number }
    | { type: 'createCase'; tempId: string; groupKey?: string; title: string }
    | { type: 'updateCase'; caseKey: string; baseVersion?: number; data: CaseData; baseData?: CaseData }
    | { type: 'deleteCase'; caseKey: string; isTemp: boolean; baseVersion?: number; data?: CaseData }
    | { type: 'createGroup'; tempId: string; name: string; parentKey?: string }
    | { type: 'renameGroup'; tempId: string; name: string }
    | { type: 'removeTempGroup'; tempId: string }
    | { type: 'moveTempCase'; tempId: string; groupKey?: string }
    | { type: 'moveTempGroup'; tempId: string; parentKey?: string }
    | { type: 'discardOps'; keys: string[] }
    | { type: 'rebase'; versions: Record<string, number> }
    | { type: 'clearAll' };

export function emptyCaseData(title = ''): CaseData {
    return {
        title,
        precondition: '',
        test_object: '',
        test_type: '',
        level: '',
        steps: [],
        custom_fields: {},
        tags: [],
    };
}

/**
 * 与服务端 lifecycleFor（§5.1）同规则：标题 + 至少一步带预期 + 必填字段齐全才是生效用例（ACTIVE）；
 * 否则保存后是草稿用例（DRAFT）——不计入列表「用例数」的生效数、发布与评审默认排除。编辑面板据此提示。
 */
export function isCaseComplete(data: CaseData, fieldDefs: Array<Pick<CaseFieldDefItem, 'field_key' | 'required' | 'disabled'>>): boolean {
    if (!data.title.trim() || data.steps.length === 0) return false;
    if (!data.steps.some((step) => step.expected.trim())) return false;
    return fieldDefs.every((def) => def.disabled || !def.required || Boolean((data.custom_fields?.[def.field_key] ?? '').trim()));
}

function touched(state: CaseDraftLocalState, next: Partial<CaseDraftLocalState>): CaseDraftLocalState {
    return { ...state, ...next, seq: state.seq + 1 };
}

/** 递归收集 tempId 及其（按 parent_id 链）挂在其下的所有临时分组。 */
function collectTempGroupTree(newGroups: CaseDraftNewGroup[], rootTempId: string): Set<string> {
    const removed = new Set<string>([rootTempId]);
    let changed = true;
    while (changed) {
        changed = false;
        for (const group of newGroups) {
            if (!removed.has(group.temp_id) && group.parent_id && removed.has(group.parent_id)) {
                removed.add(group.temp_id);
                changed = true;
            }
        }
    }
    return removed;
}

export function caseDraftReducer(state: CaseDraftLocalState, action: CaseDraftAction): CaseDraftLocalState {
    switch (action.type) {
        case 'load':
            return {
                ops: action.patch.ops ?? {},
                newGroups: action.patch.new_groups ?? [],
                draftRev: action.draftRev,
                structureBaseVersion: action.structureBaseVersion,
                seq: 0,
                savedSeq: 0,
            };
        case 'syncServer':
            // 服务端已持久化（merge/commit 后）：本地与服务端一致，不再视为脏
            return {
                ...state,
                ops: action.patch.ops ?? {},
                newGroups: action.patch.new_groups ?? [],
                draftRev: action.draftRev,
                seq: state.seq + 1,
                savedSeq: state.seq + 1,
            };
        case 'saved':
            return { ...state, draftRev: action.draftRev, savedSeq: Math.max(state.savedSeq, action.seq) };
        case 'createCase': {
            const op: CaseDraftOp = { op: 'CREATE', data: emptyCaseData(action.title) };
            if (action.groupKey) op.group_id = action.groupKey;
            return touched(state, { ops: { ...state.ops, [action.tempId]: op } });
        }
        case 'updateCase': {
            const existing = state.ops[action.caseKey];
            if (existing?.op === 'CREATE') {
                return touched(state, { ops: { ...state.ops, [action.caseKey]: { ...existing, data: action.data } } });
            }
            if (existing?.op === 'DELETE') return state; // 已删除的条目不再更新
            if (action.baseData && caseDataEqual(action.data, action.baseData)) {
                // 改回与服务端一致的内容 = 没有改动：撤掉此前的 UPDATE（否则「改回原名」仍算 1 处未保存）
                if (!existing) return state;
                const ops = { ...state.ops };
                delete ops[action.caseKey];
                return touched(state, { ops });
            }
            const op: CaseDraftOp = {
                op: 'UPDATE',
                base_version: existing?.base_version ?? action.baseVersion,
                data: action.data,
            };
            return touched(state, { ops: { ...state.ops, [action.caseKey]: op } });
        }
        case 'deleteCase': {
            if (action.isTemp) {
                if (!state.ops[action.caseKey]) return state;
                const ops = { ...state.ops };
                delete ops[action.caseKey];
                return touched(state, { ops });
            }
            const existing = state.ops[action.caseKey];
            const op: CaseDraftOp = {
                op: 'DELETE',
                base_version: existing?.base_version ?? action.baseVersion,
                data: existing?.data ?? action.data ?? emptyCaseData(),
            };
            return touched(state, { ops: { ...state.ops, [action.caseKey]: op } });
        }
        case 'createGroup': {
            const group: CaseDraftNewGroup = { temp_id: action.tempId, name: action.name };
            if (action.parentKey) group.parent_id = action.parentKey;
            return touched(state, { newGroups: [...state.newGroups, group] });
        }
        case 'renameGroup':
            return touched(state, {
                newGroups: state.newGroups.map((group) => (group.temp_id === action.tempId ? { ...group, name: action.name } : group)),
            });
        case 'removeTempGroup': {
            const removed = collectTempGroupTree(state.newGroups, action.tempId);
            const newGroups = state.newGroups.filter((group) => !removed.has(group.temp_id));
            if (newGroups.length === state.newGroups.length) return state;
            const ops: Record<string, CaseDraftOp> = {};
            for (const [key, op] of Object.entries(state.ops)) {
                // 挂在被删临时分组下的新建用例随分组一起移除；UPDATE/DELETE 不受影响
                if (op.op === 'CREATE' && op.group_id && removed.has(op.group_id)) continue;
                ops[key] = op;
            }
            return touched(state, { ops, newGroups });
        }
        case 'moveTempCase': {
            const existing = state.ops[action.tempId];
            if (existing?.op !== 'CREATE') return state;
            const op: CaseDraftOp = { ...existing };
            if (action.groupKey) op.group_id = action.groupKey;
            else delete op.group_id;
            return touched(state, { ops: { ...state.ops, [action.tempId]: op } });
        }
        case 'moveTempGroup': {
            // 防环：不能把分组挂到自己或自己的后代下
            if (action.parentKey) {
                const subtree = collectTempGroupTree(state.newGroups, action.tempId);
                if (subtree.has(action.parentKey)) return state;
            }
            return touched(state, {
                newGroups: state.newGroups.map((group) => {
                    if (group.temp_id !== action.tempId) return group;
                    const next: CaseDraftNewGroup = { ...group };
                    if (action.parentKey) next.parent_id = action.parentKey;
                    else delete next.parent_id;
                    return next;
                }),
            });
        }
        case 'discardOps': {
            const ops = { ...state.ops };
            let changed = false;
            for (const key of action.keys) {
                if (ops[key]) {
                    delete ops[key];
                    changed = true;
                }
            }
            return changed ? touched(state, { ops }) : state;
        }
        case 'rebase': {
            const ops = { ...state.ops };
            let changed = false;
            for (const [key, version] of Object.entries(action.versions)) {
                const op = ops[key];
                if (op && op.op !== 'CREATE' && op.base_version !== version) {
                    ops[key] = { ...op, base_version: version };
                    changed = true;
                }
            }
            return changed ? touched(state, { ops }) : state;
        }
        case 'clearAll':
            return { ...initialCaseDraftState, seq: state.seq + 1, savedSeq: state.seq + 1 };
        default:
            return state;
    }
}

/** 两份用例内容是否逐字段一致（步骤按 sid/step/expected 逐条、标签按顺序、自定义字段按键值） */
export function caseDataEqual(a: CaseData, b: CaseData): boolean {
    if (a.title !== b.title || a.precondition !== b.precondition || a.test_object !== b.test_object || a.test_type !== b.test_type || a.level !== b.level) return false;
    const stepsA = a.steps ?? [];
    const stepsB = b.steps ?? [];
    if (stepsA.length !== stepsB.length || stepsA.some((step, i) => step.sid !== stepsB[i].sid || step.step !== stepsB[i].step || step.expected !== stepsB[i].expected)) return false;
    const tagsA = a.tags ?? [];
    const tagsB = b.tags ?? [];
    if (tagsA.length !== tagsB.length || tagsA.some((tag, i) => tag !== tagsB[i])) return false;
    const fieldsA = a.custom_fields ?? {};
    const fieldsB = b.custom_fields ?? {};
    const keysA = Object.keys(fieldsA);
    return keysA.length === Object.keys(fieldsB).length && keysA.every((key) => fieldsA[key] === fieldsB[key]);
}

export function buildDraftPatch(state: Pick<CaseDraftLocalState, 'ops' | 'newGroups'>): CaseDraftPatch {
    return { ops: state.ops, new_groups: state.newGroups };
}

export function countDraftChanges(state: Pick<CaseDraftLocalState, 'ops' | 'newGroups'>): number {
    return Object.keys(state.ops).length + state.newGroups.length;
}

export function isDraftDirty(state: Pick<CaseDraftLocalState, 'seq' | 'savedSeq'>): boolean {
    return state.seq > state.savedSeq;
}

// ===== 节点分类 =====

export type CaseDraftNodeClass =
    | { kind: 'root' }
    | { kind: 'group'; groupId: string; isTemp: boolean }
    | { kind: 'case'; caseId: string; isTemp: boolean }
    | { kind: 'unknown' };

export function classifyDraftNode(nodeId: string, state: Pick<CaseDraftLocalState, 'ops' | 'newGroups'>): CaseDraftNodeClass {
    if (nodeId === CASE_MIND_ROOT_ID) return { kind: 'root' };
    if (nodeId.startsWith('g__')) {
        const groupId = nodeId.slice(3);
        return { kind: 'group', groupId, isTemp: state.newGroups.some((group) => group.temp_id === groupId) };
    }
    if (nodeId.startsWith('c__')) {
        const caseId = nodeId.slice(3);
        return { kind: 'case', caseId, isTemp: state.ops[caseId]?.op === 'CREATE' };
    }
    if (state.ops[nodeId]?.op === 'CREATE') return { kind: 'case', caseId: nodeId, isTemp: true };
    if (state.newGroups.some((group) => group.temp_id === nodeId)) return { kind: 'group', groupId: nodeId, isTemp: true };
    return { kind: 'unknown' };
}

/** 新建节点定性：工具栏前缀 > 兄弟参照物 > 父节点规则（根下=分组、分组下=用例）。 */
export function decideNewNodeKind(
    input: {
        nodeId: string;
        parentId: string;
        /** insertSibling 时传：含新节点在内的父节点有序子节点 id */
        siblingType?: 'before' | 'after';
        parentChildIds?: string[];
    },
    state: Pick<CaseDraftLocalState, 'ops' | 'newGroups'>,
): 'case' | 'group' {
    if (input.nodeId.startsWith(TEMP_GROUP_NODE_PREFIX)) return 'group';
    if (input.nodeId.startsWith(TEMP_CASE_NODE_PREFIX)) return 'case';
    let referenceId: string | undefined;
    if (input.siblingType && input.parentChildIds) {
        const index = input.parentChildIds.indexOf(input.nodeId);
        if (index >= 0) referenceId = input.siblingType === 'after' ? input.parentChildIds[index - 1] : input.parentChildIds[index + 1];
    }
    return predictNewNodeKind({ parentId: input.parentId, referenceId }, state);
}

/**
 * 节点还没建出来时预判类型（mind-elixir 键盘 Tab / Enter 自己建节点，默认名要按类型给）：
 * 插同级看参照节点（Enter 所在的节点），加子节点看父节点规则（根下=分组、分组下=用例）。与 decideNewNodeKind 同一规则。
 */
export function predictNewNodeKind(
    input: { parentId: string; referenceId?: string },
    state: Pick<CaseDraftLocalState, 'ops' | 'newGroups'>,
): 'case' | 'group' {
    if (input.referenceId) {
        const reference = classifyDraftNode(input.referenceId, state);
        if (reference.kind === 'case' || reference.kind === 'group') return reference.kind;
    }
    return classifyDraftNode(input.parentId, state).kind === 'root' ? 'group' : 'case';
}

/** 父节点分类 → 用例/子分组的归属键（root=undefined）。 */
export function groupKeyOfParent(parent: CaseDraftNodeClass): string | undefined {
    return parent.kind === 'group' ? parent.groupId : undefined;
}

/** 既有用例拖拽落点 → move API 入参（after_id 取最近的前序既有用例；忽略临时节点）。 */
export function computeCaseMoveAfterId(
    orderedSiblingNodeIds: string[],
    movedNodeId: string,
    state: Pick<CaseDraftLocalState, 'ops' | 'newGroups'>,
): string | undefined {
    const index = orderedSiblingNodeIds.indexOf(movedNodeId);
    for (let i = index - 1; i >= 0; i -= 1) {
        const cls = classifyDraftNode(orderedSiblingNodeIds[i], state);
        if (cls.kind === 'case' && !cls.isTemp) return cls.caseId;
    }
    return undefined;
}

// ===== 草稿叠加到 graph（供脑图重建展示） =====

/** 临时排序键：￿ 开头保证排在所有 lexorank 之后，序号保持声明顺序稳定。 */
function tempSortKey(index: number): string {
    return `￿${String(index).padStart(6, '0')}`;
}

export function applyDraftToGraph(
    graph: CaseGraphResponse,
    state: Pick<CaseDraftLocalState, 'ops' | 'newGroups'>,
): CaseGraphResponse {
    const cases: CaseGraphCase[] = [];
    for (const caseItem of graph.cases ?? []) {
        const op = state.ops[caseItem.id];
        if (!op || op.op === 'CREATE') {
            cases.push(caseItem);
            continue;
        }
        if (op.op === 'DELETE') continue;
        cases.push({ ...caseItem, data: op.data });
    }
    let tempIndex = 0;
    for (const [key, op] of Object.entries(state.ops)) {
        if (op.op !== 'CREATE') continue;
        tempIndex += 1;
        cases.push({
            id: key,
            group_id: op.group_id || undefined,
            display_no: 0,
            data: op.data,
            lifecycle: 'DRAFT',
            review_state: 'NONE',
            effective_review_state: 'NONE',
            case_version: 0,
            content_hash: '',
            sort_key: tempSortKey(tempIndex),
        });
    }
    const groups = [...(graph.groups ?? [])];
    state.newGroups.forEach((group, index) => {
        groups.push({
            id: group.temp_id,
            parent_id: group.parent_id || undefined,
            name: group.name,
            sort_key: tempSortKey(index + 1),
        });
    });
    return { ...graph, groups, cases };
}

/** 画布话题 → 用例标题（剥掉 `#<display_no> ` 前缀）。 */
export function parseCaseTitleFromTopic(topic: string): string {
    return topic.replace(/^#\d+\s+/, '').trim();
}

// ===== 冲突归约 =====

/**
 * 从 commit 失败里提取三方冲突结构（TC_M06_011）。
 * 后端把冲突放在信封 data.conflicts；HTTP 可能是 409（走 request 的 reject，冲突挂在
 * error.apiData.data.conflicts）也可能 200（冲突在成功返回体，另行处理）。此函数只负责
 * 从「抛出的错误」里取 409 冲突；非冲突错误（或无冲突）返回 null，交由调用方继续抛出。
 */
export function getCommitConflictsFromError(error: unknown): CaseCommitConflictItem[] | null {
    if (!(error instanceof Error)) return null;
    const apiData = (error as { apiData?: unknown }).apiData;
    if (!apiData || typeof apiData !== 'object') return null;
    const data = (apiData as { data?: unknown }).data;
    if (!data || typeof data !== 'object') return null;
    const conflicts = (data as { conflicts?: unknown }).conflicts;
    if (Array.isArray(conflicts) && conflicts.length > 0) return conflicts as CaseCommitConflictItem[];
    return null;
}

/** 本人多会话 merge 冲突选边：选「我的」的键用本地 op 覆盖服务端合并结果。 */
export function resolveDraftMergeChoices(
    serverPatch: CaseDraftPatch,
    mineOps: Record<string, CaseDraftOp>,
    chooseMineKeys: string[],
): CaseDraftPatch {
    const ops = { ...serverPatch.ops };
    for (const key of chooseMineKeys) {
        const mine = mineOps[key];
        if (mine) ops[key] = mine;
    }
    return { ops, new_groups: serverPatch.new_groups ?? [] };
}
