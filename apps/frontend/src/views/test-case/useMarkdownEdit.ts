import { useCallback, useRef, useState } from 'react';
import type { CaseMarkdownOp } from '@/api/testCase';
import {
    mdAddCase,
    mdAddGroup,
    mdDeleteCase,
    mdDeleteGroup,
    mdEditCase,
    mdMoveCase,
    mdPendingCase,
    mdRenameCase,
    mdRenameGroup,
    type MdTempKinds,
} from './markdownEdit';

/** 撤销栈深度（与 qc-infra 脑图页 _MAX_UNDO 同值） */
const MAX_UNDO = 120;

interface MdEditSnapshot {
    ops: CaseMarkdownOp[];
    tempKinds: Map<string, 'case' | 'group'>;
}

/**
 * md 集合脑图编辑的本地待保存队列（§21.5）：ops 与临时节点类型登记都放 ref，count 驱动渲染。
 * 撤销/重做照 qc-infra 的 commitMindEdit：每次改动前压整份快照，undo/redo 整份换回（historyTick 变化即需重建画布）。
 */
export function useMarkdownEdit() {
    const opsRef = useRef<CaseMarkdownOp[]>([]);
    const tempKindsRef = useRef<Map<string, 'case' | 'group'>>(new Map());
    const undoRef = useRef<MdEditSnapshot[]>([]);
    const redoRef = useRef<MdEditSnapshot[]>([]);
    const [count, setCount] = useState(0);
    const [history, setHistory] = useState({ canUndo: false, canRedo: false, tick: 0 });

    const snapshot = (): MdEditSnapshot => ({ ops: [...opsRef.current], tempKinds: new Map(tempKindsRef.current) });
    const restore = (snap: MdEditSnapshot) => {
        opsRef.current = [...snap.ops];
        tempKindsRef.current = new Map(snap.tempKinds);
        setCount(opsRef.current.length);
    };
    const syncHistory = (tickDelta: number) => {
        setHistory((prev) => ({ canUndo: undoRef.current.length > 0, canRedo: redoRef.current.length > 0, tick: prev.tick + tickDelta }));
    };

    /** 一次改动：先压快照再归并 ops；归并结果没变化不入栈（点到当前值 = 无改动，不脏化）。 */
    const update = useCallback((next: (ops: CaseMarkdownOp[]) => CaseMarkdownOp[]) => {
        const before = snapshot();
        const result = next(opsRef.current);
        if (result === opsRef.current) return;
        undoRef.current.push(before);
        if (undoRef.current.length > MAX_UNDO) undoRef.current.shift();
        redoRef.current = [];
        opsRef.current = result;
        setCount(opsRef.current.length);
        syncHistory(0);
    }, []);

    const reset = useCallback(() => {
        opsRef.current = [];
        tempKindsRef.current = new Map();
        undoRef.current = [];
        redoRef.current = [];
        setCount(0);
        syncHistory(0);
    }, []);

    /** 从服务端草稿恢复（整批替换本地队列，历史清零）。 */
    const load = useCallback((ops: CaseMarkdownOp[], tempKinds: Map<string, 'case' | 'group'>) => {
        opsRef.current = [...ops];
        tempKindsRef.current = new Map(tempKinds);
        undoRef.current = [];
        redoRef.current = [];
        setCount(opsRef.current.length);
        syncHistory(0);
    }, []);

    /** 撤销：换回上一份快照；返回 false 表示没有可撤销的改动。 */
    const undo = useCallback((): boolean => {
        const prev = undoRef.current.pop();
        if (!prev) return false;
        redoRef.current.push(snapshot());
        restore(prev);
        syncHistory(1);
        return true;
    }, []);

    const redo = useCallback((): boolean => {
        const next = redoRef.current.pop();
        if (!next) return false;
        undoRef.current.push(snapshot());
        restore(next);
        syncHistory(1);
        return true;
    }, []);

    return {
        count,
        canUndo: history.canUndo,
        canRedo: history.canRedo,
        /** 撤销/重做发生的次数：页面据此重建画布 */
        historyTick: history.tick,
        getOps: () => opsRef.current,
        tempKinds: tempKindsRef.current as MdTempKinds,
        registerTemp: (nodeId: string, kind: 'case' | 'group') => {
            tempKindsRef.current.set(nodeId, kind);
        },
        pendingCase: (caseId: string) => mdPendingCase(opsRef.current, caseId),
        reset,
        load,
        undo,
        redo,
        renameGroup: (groupId: string, name: string, baseName?: string) => update((ops) => mdRenameGroup(ops, groupId, name, baseName)),
        addGroup: (tempId: string, name: string, parentId?: string, afterId?: string) => update((ops) => mdAddGroup(ops, tempId, name, parentId, afterId)),
        deleteGroup: (groupId: string) => update((ops) => mdDeleteGroup(ops, groupId)),
        addCase: (tempId: string, groupId: string, title: string, afterId?: string, raw?: string) => update((ops) => mdAddCase(ops, tempId, groupId, title, afterId, raw)),
        deleteCase: (caseId: string) => update((ops) => mdDeleteCase(ops, caseId)),
        moveCase: (caseId: string, groupId: string, afterId?: string) => update((ops) => mdMoveCase(ops, caseId, groupId, afterId)),
        renameCase: (caseId: string, title: string, baseTitle?: string) => update((ops) => mdRenameCase(ops, caseId, title, baseTitle)),
        editCase: (caseId: string, title: string, raw: string) => update((ops) => mdEditCase(ops, caseId, title, raw)),
    };
}

export type MarkdownEditController = ReturnType<typeof useMarkdownEdit>;
