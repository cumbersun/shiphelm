import type { CaseGraphCase, CaseGraphGroup, CaseMarkdownOp, CaseMarkdownTempKind } from '@/api/testCase';
import { emptyCaseData, TEMP_CASE_NODE_PREFIX, TEMP_GROUP_NODE_PREFIX } from './caseDraft';
import { CASE_MIND_ROOT_ID, isFieldNodeId, isNoteNodeId, type CaseMindmapSource } from './caseGraph';
import { deriveMdCaseData } from './markdownFields';

/**
 * md 真源集合的脑图编辑（技术方案 §21.5）：画布上的操作先记成后端 ops（照 qc-infra apply-ops 词表），
 * 「保存」整批 POST 落一个新版本。本文件是纯函数层：节点分类、新节点类型判定、拖拽锚点、ops 归并。
 * 分组/用例以图谱 id（g1-2 / g1-c3）指认，本批新建节点用临时 id（tmpg-* / tmpc-* 或 mind-elixir 自生成 id）。
 */

export type MdNodeClass =
    | { kind: 'root' }
    | { kind: 'group'; groupId: string; isTemp: boolean }
    | { kind: 'case'; caseId: string; isTemp: boolean }
    /** 分组说明节点：只读，随 md 原文编辑 */
    | { kind: 'note' }
    /** 用例字段子节点（前置条件 / 步骤 / 预期）：suffix = pre / s0 / x0 / overall，回写坐标看 model.metaById */
    | { kind: 'field'; caseId: string; suffix: string };

/** 本批新建、但 id 不带前缀（mind-elixir 快捷键自生成）的节点类型登记。 */
export type MdTempKinds = ReadonlyMap<string, 'case' | 'group'>;

export function classifyMdNode(nodeId: string, tempKinds?: MdTempKinds): MdNodeClass {
    if (nodeId === CASE_MIND_ROOT_ID) return { kind: 'root' };
    if (isNoteNodeId(nodeId)) return { kind: 'note' };
    if (isFieldNodeId(nodeId)) {
        const at = nodeId.lastIndexOf('__');
        return { kind: 'field', caseId: nodeId.slice(3, at), suffix: nodeId.slice(at + 2) };
    }
    const isTempId = (id: string) => id.startsWith(TEMP_GROUP_NODE_PREFIX) || id.startsWith(TEMP_CASE_NODE_PREFIX) || tempKinds?.has(id) === true;
    // 草稿恢复后画布由 graph+ops 重建，临时节点也带 g__/c__ 前缀——按内层 id 判临时。
    if (nodeId.startsWith('g__')) return { kind: 'group', groupId: nodeId.slice(3), isTemp: isTempId(nodeId.slice(3)) };
    if (nodeId.startsWith('c__')) return { kind: 'case', caseId: nodeId.slice(3), isTemp: isTempId(nodeId.slice(3)) };
    if (nodeId.startsWith(TEMP_GROUP_NODE_PREFIX)) return { kind: 'group', groupId: nodeId, isTemp: true };
    if (nodeId.startsWith(TEMP_CASE_NODE_PREFIX)) return { kind: 'case', caseId: nodeId, isTemp: true };
    const registered = tempKinds?.get(nodeId);
    if (registered === 'group') return { kind: 'group', groupId: nodeId, isTemp: true };
    if (registered === 'case') return { kind: 'case', caseId: nodeId, isTemp: true };
    return { kind: 'root' };
}

/** temp_kinds 的两种形态互转（服务端草稿存数组）。 */
export function tempKindsToList(kinds: MdTempKinds): CaseMarkdownTempKind[] {
    return [...kinds.entries()].map(([id, kind]) => ({ id, kind }));
}

export function tempKindsFromList(list: CaseMarkdownTempKind[] | undefined): Map<string, 'case' | 'group'> {
    return new Map((list ?? []).map((item) => [item.id, item.kind]));
}

// ===== 草稿叠加到 graph（恢复草稿 / 放弃后重建画布时用） =====

/** 临时排序键：紧跟锚点之后（锚点键 + '.n'），无锚点排到最后（￿ 开头）。 */
function sortKeyAfter(anchorKey: string | undefined, n: number): string {
    return anchorKey ? `${anchorKey}.${String(n).padStart(4, '0')}` : `￿${String(n).padStart(6, '0')}`;
}

/**
 * 把待保存的 ops 叠加到图谱上，供 buildCaseMindmap 重建画布：分组改名/新增/删除（级联）、
 * 用例新增/删除/移动/改名/改正文。临时节点的 id 就是 temp_id（display_no=0、DRAFT 灰显）。
 */
export function applyMdOpsToGraph(graph: CaseMindmapSource, ops: CaseMarkdownOp[]): CaseMindmapSource {
    let groups: CaseGraphGroup[] = (graph.groups ?? []).map((group) => ({ ...group }));
    let cases: CaseGraphCase[] = (graph.cases ?? []).map((caseItem) => ({ ...caseItem, data: { ...caseItem.data } }));
    let seq = 0;
    const groupById = () => new Map(groups.map((group) => [group.id, group]));
    const caseById = () => new Map(cases.map((caseItem) => [caseItem.id, caseItem]));
    const descendants = (rootId: string): Set<string> => {
        const removed = new Set<string>([rootId]);
        let changed = true;
        while (changed) {
            changed = false;
            for (const group of groups) {
                if (!removed.has(group.id) && group.parent_id && removed.has(group.parent_id)) {
                    removed.add(group.id);
                    changed = true;
                }
            }
        }
        return removed;
    };
    for (const op of ops) {
        seq += 1;
        switch (op.op) {
            case 'rename_group': {
                const group = groupById().get(op.group_id ?? '');
                if (group) group.name = op.name ?? group.name;
                break;
            }
            case 'add_group': {
                const after = groupById().get(op.after_id ?? '');
                groups.push({ id: op.temp_id ?? '', parent_id: op.parent_id || undefined, name: op.name ?? '', sort_key: sortKeyAfter(after?.sort_key, seq) });
                break;
            }
            case 'delete_group': {
                const removed = descendants(op.group_id ?? '');
                groups = groups.filter((group) => !removed.has(group.id));
                cases = cases.filter((caseItem) => !removed.has(caseItem.group_id ?? ''));
                break;
            }
            case 'add_case': {
                const after = caseById().get(op.after_id ?? '');
                cases.push({
                    id: op.temp_id ?? '',
                    group_id: op.group_id,
                    display_no: 0,
                    data: op.raw ? deriveMdCaseData(emptyCaseData(op.title ?? ''), op.raw) : emptyCaseData(op.title ?? ''),
                    lifecycle: 'DRAFT',
                    review_state: '',
                    effective_review_state: '',
                    case_version: 0,
                    content_hash: '',
                    sort_key: sortKeyAfter(after?.sort_key, seq),
                    raw: op.raw,
                });
                break;
            }
            case 'delete_case':
                cases = cases.filter((caseItem) => caseItem.id !== op.case_id);
                break;
            case 'move_case': {
                const moved = caseById().get(op.case_id ?? '');
                if (!moved) break;
                const after = caseById().get(op.after_id ?? '');
                moved.group_id = op.group_id;
                moved.sort_key = sortKeyAfter(after?.sort_key, seq);
                break;
            }
            case 'rename_case':
            case 'edit_case': {
                const target = caseById().get(op.case_id ?? '');
                if (!target) break;
                if (op.title) target.data = { ...target.data, title: op.title };
                if (op.op === 'edit_case' && op.raw !== undefined) {
                    target.raw = op.raw;
                    // 正文变了，结构化字段（步骤/优先级/状态…）跟着重算，子节点与筛选才对得上
                    target.data = deriveMdCaseData(target.data, op.raw);
                }
                break;
            }
            default:
        }
    }
    return { set: graph.set, groups, cases };
}

/** 新节点类型：带前缀按前缀；插同级按相邻节点；否则根下建分组、分组下建用例。 */
export function decideMdNewNodeKind(
    input: { nodeId: string; parentId: string; siblingType?: 'before' | 'after'; parentChildIds?: string[] },
    tempKinds?: MdTempKinds,
): 'case' | 'group' {
    if (input.nodeId.startsWith(TEMP_GROUP_NODE_PREFIX)) return 'group';
    if (input.nodeId.startsWith(TEMP_CASE_NODE_PREFIX)) return 'case';
    let referenceId: string | undefined;
    if (input.siblingType && input.parentChildIds) {
        const index = input.parentChildIds.indexOf(input.nodeId);
        if (index >= 0) referenceId = input.siblingType === 'after' ? input.parentChildIds[index - 1] : input.parentChildIds[index + 1];
    }
    return predictMdNewNodeKind({ parentId: input.parentId, referenceId }, tempKinds);
}

/** 节点未建出时预判类型（mind-elixir 键盘建节点的默认名按类型给）：插同级看参照节点，否则根下建分组、分组下建用例。 */
export function predictMdNewNodeKind(input: { parentId: string; referenceId?: string }, tempKinds?: MdTempKinds): 'case' | 'group' {
    if (input.referenceId) {
        const reference = classifyMdNode(input.referenceId, tempKinds);
        if (reference.kind === 'case' || reference.kind === 'group') return reference.kind;
    }
    return classifyMdNode(input.parentId, tempKinds).kind === 'root' ? 'group' : 'case';
}

/** 拖拽落点 → after_id：最近的前序用例节点（临时用例也算，服务端批内按序解析）。 */
export function computeMdAfterId(orderedSiblingNodeIds: string[], movedNodeId: string, tempKinds?: MdTempKinds): string | undefined {
    const index = orderedSiblingNodeIds.indexOf(movedNodeId);
    for (let i = index - 1; i >= 0; i -= 1) {
        const cls = classifyMdNode(orderedSiblingNodeIds[i], tempKinds);
        if (cls.kind === 'case') return cls.caseId;
    }
    return undefined;
}

/** 同级前一个分组节点 → add_group 的 after_id。 */
export function computeMdAfterGroupId(orderedSiblingNodeIds: string[], nodeId: string, tempKinds?: MdTempKinds): string | undefined {
    const index = orderedSiblingNodeIds.indexOf(nodeId);
    for (let i = index - 1; i >= 0; i -= 1) {
        const cls = classifyMdNode(orderedSiblingNodeIds[i], tempKinds);
        if (cls.kind === 'group') return cls.groupId;
    }
    return undefined;
}

// ===== ops 归并（每个函数：旧 ops → 新 ops，不改入参） =====

function without(ops: CaseMarkdownOp[], pred: (op: CaseMarkdownOp) => boolean): CaseMarkdownOp[] {
    return ops.filter((op) => !pred(op));
}

function pendingAddCase(ops: CaseMarkdownOp[], tempId: string): CaseMarkdownOp | undefined {
    return ops.find((op) => op.op === 'add_case' && op.temp_id === tempId);
}

function pendingAddGroup(ops: CaseMarkdownOp[], tempId: string): CaseMarkdownOp | undefined {
    return ops.find((op) => op.op === 'add_group' && op.temp_id === tempId);
}

/** 分组改名：临时分组写进 add_group；既有分组一条 rename_group；改回原名（baseName）= 撤掉改名项。 */
export function mdRenameGroup(ops: CaseMarkdownOp[], groupId: string, name: string, baseName?: string): CaseMarkdownOp[] {
    const trimmed = name.trim();
    if (!trimmed) return ops;
    if (pendingAddGroup(ops, groupId)) {
        return ops.map((op) => (op.op === 'add_group' && op.temp_id === groupId ? { ...op, name: trimmed } : op));
    }
    const rest = without(ops, (op) => op.op === 'rename_group' && op.group_id === groupId);
    if (trimmed === baseName) return rest.length === ops.length ? ops : rest; // 没有改名项时原样返回，不入撤销栈
    return [...rest, { op: 'rename_group', group_id: groupId, name: trimmed }];
}

/** 用例正文里的 1~4 级标题行（`# ` 到 `#### `）：解析器会把它当成新的分组/用例标题，整篇结构被打乱；返回第一条这样的行。 */
export function findMdBodyHeadingLine(raw: string): string | undefined {
    return raw.split(/\r?\n/).find((line) => /^#{1,4} /.test(line));
}

export function mdAddGroup(ops: CaseMarkdownOp[], tempId: string, name: string, parentId?: string, afterId?: string): CaseMarkdownOp[] {
    return [...ops, { op: 'add_group', temp_id: tempId, name: name.trim() || '新分组', parent_id: parentId, after_id: afterId }];
}

/** 删分组：本批新建的直接撤销其新增与其下的待新增用例；既有分组记 delete_group，并丢掉指向它的待办（服务端级联删其下用例）。 */
export function mdDeleteGroup(ops: CaseMarkdownOp[], groupId: string): CaseMarkdownOp[] {
    const isTemp = Boolean(pendingAddGroup(ops, groupId));
    const rest = without(ops, (op) =>
        (op.op === 'add_group' && op.temp_id === groupId)
        || (op.op === 'rename_group' && op.group_id === groupId)
        || (op.op === 'add_case' && op.group_id === groupId)
        || (op.op === 'move_case' && op.group_id === groupId)
        || (op.op === 'add_group' && op.parent_id === groupId));
    return isTemp ? rest : [...rest, { op: 'delete_group', group_id: groupId }];
}

export function mdAddCase(ops: CaseMarkdownOp[], tempId: string, groupId: string, title: string, afterId?: string, raw?: string): CaseMarkdownOp[] {
    return [...ops, { op: 'add_case', temp_id: tempId, group_id: groupId, after_id: afterId, title: title.trim() || '新用例', ...(raw ? { raw } : {}) }];
}

export function mdDeleteCase(ops: CaseMarkdownOp[], caseId: string): CaseMarkdownOp[] {
    const isTemp = Boolean(pendingAddCase(ops, caseId));
    const rest = without(ops, (op) =>
        (op.op === 'add_case' && op.temp_id === caseId)
        || (['rename_case', 'edit_case', 'move_case'].includes(op.op) && op.case_id === caseId));
    return isTemp ? rest : [...rest, { op: 'delete_case', case_id: caseId }];
}

export function mdMoveCase(ops: CaseMarkdownOp[], caseId: string, groupId: string, afterId?: string): CaseMarkdownOp[] {
    if (pendingAddCase(ops, caseId)) {
        return ops.map((op) => (op.op === 'add_case' && op.temp_id === caseId ? { ...op, group_id: groupId, after_id: afterId } : op));
    }
    const rest = without(ops, (op) => op.op === 'move_case' && op.case_id === caseId);
    return [...rest, { op: 'move_case', case_id: caseId, group_id: groupId, after_id: afterId }];
}

/** 改标题：临时用例写进 add_case；有 edit_case 的改进 edit_case；否则一条 rename_case；改回原标题（baseTitle）= 撤掉改名项。 */
export function mdRenameCase(ops: CaseMarkdownOp[], caseId: string, title: string, baseTitle?: string): CaseMarkdownOp[] {
    const trimmed = title.trim();
    if (!trimmed) return ops;
    if (pendingAddCase(ops, caseId)) {
        return ops.map((op) => (op.op === 'add_case' && op.temp_id === caseId ? { ...op, title: trimmed } : op));
    }
    if (ops.some((op) => op.op === 'edit_case' && op.case_id === caseId)) {
        return ops.map((op) => (op.op === 'edit_case' && op.case_id === caseId ? { ...op, title: trimmed } : op));
    }
    const rest = without(ops, (op) => op.op === 'rename_case' && op.case_id === caseId);
    if (trimmed === baseTitle) return rest.length === ops.length ? ops : rest; // 没有改名项时原样返回，不入撤销栈
    return [...rest, { op: 'rename_case', case_id: caseId, title: trimmed }];
}

/** 改正文（含标题）：临时用例写进 add_case；既有用例一条 edit_case 覆盖此前的 rename/edit。 */
export function mdEditCase(ops: CaseMarkdownOp[], caseId: string, title: string, raw: string): CaseMarkdownOp[] {
    const trimmed = title.trim();
    if (pendingAddCase(ops, caseId)) {
        return ops.map((op) => (op.op === 'add_case' && op.temp_id === caseId ? { ...op, title: trimmed || op.title, raw } : op));
    }
    const rest = without(ops, (op) => (op.op === 'rename_case' || op.op === 'edit_case') && op.case_id === caseId);
    return [...rest, { op: 'edit_case', case_id: caseId, title: trimmed || undefined, raw }];
}

/** 某用例在本批里的待保存标题/正文（抽屉回显用）。 */
export function mdPendingCase(ops: CaseMarkdownOp[], caseId: string): { title?: string; raw?: string } | undefined {
    const add = pendingAddCase(ops, caseId);
    if (add) return { title: add.title, raw: add.raw };
    const edit = ops.find((op) => op.op === 'edit_case' && op.case_id === caseId);
    if (edit) return { title: edit.title, raw: edit.raw };
    const rename = ops.find((op) => op.op === 'rename_case' && op.case_id === caseId);
    if (rename) return { title: rename.title };
    return undefined;
}
