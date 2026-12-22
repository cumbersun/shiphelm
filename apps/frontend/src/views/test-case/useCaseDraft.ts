import { useCallback, useEffect, useReducer, useRef, useState } from 'react';
import {
    commitCaseDraft,
    discardCaseDraft,
    fetchCaseDraft,
    mergeCaseDraft,
    putCaseDraft,
    type CaseCommitConflictItem,
    type CaseDraftCommitResult,
    type CaseDraftMergeConflict,
    type CaseDraftOp,
    type CaseDraftPatch,
} from '@/api/testCase';
import {
    buildDraftPatch,
    caseDraftReducer,
    getCommitConflictsFromError,
    initialCaseDraftState,
    isDraftDirty,
    resolveDraftMergeChoices,
    type CaseDraftAction,
    type CaseDraftLocalState,
} from './caseDraft';
import { isDraftRevConflictError } from './enums';

/**
 * 个人草稿控制器：加载 → 本地编辑（同步 reducer）→ debounce 2s autosave（If-Match）
 * → 409 自动 merge（冲突则交给 UI 选边）→ 保存=commit（冲突结构交给 UI 弹三方对话框）。
 *
 * 状态保存在 ref + 版本计数上（而非 useReducer 状态），使画布事件回调与
 * 「rebase 后立即 PUT」这类命令式流程能同步读到最新状态。
 */

export type CaseDraftSaveStatus = 'idle' | 'saving' | 'saved' | 'error' | 'conflict';

export interface CaseDraftMergeDialogState {
    serverPatch: CaseDraftPatch;
    draftRev: number;
    conflicts: CaseDraftMergeConflict[];
    mineOps: Record<string, CaseDraftOp>;
}

export type CaseDraftCommitOutcome =
    | { status: 'done'; result: CaseDraftCommitResult }
    | { status: 'conflict'; conflicts: CaseCommitConflictItem[] }
    | { status: 'unsaved' }
    | { status: 'empty' };

export interface UseCaseDraftOptions {
    setId?: string;
    enabled: boolean;
    /** commit 成功后由页面刷新 graph / 列表 / 版本并重建画布 */
    onCommitted: (result: CaseDraftCommitResult) => void;
    /** 草稿被服务端内容整体替换（加载 / merge / 丢弃）后由页面重建画布 */
    onDraftReplaced: () => void;
}

export interface CaseDraftController {
    state: CaseDraftLocalState;
    /** 事件回调（mind-elixir 操作流）里读取当前最新状态用；dispatch 同步生效 */
    getState: () => CaseDraftLocalState;
    ready: boolean;
    saveStatus: CaseDraftSaveStatus;
    dispatch: (action: CaseDraftAction) => void;
    /** 立刻把本地草稿推到服务端；true=服务端与本地一致 */
    flushNow: () => Promise<boolean>;
    commitAll: () => Promise<CaseDraftCommitOutcome>;
    discardAll: () => Promise<void>;
    mergeDialog: CaseDraftMergeDialogState | null;
    resolveMerge: (chooseMineKeys: string[]) => Promise<void>;
    dismissMergeDialog: () => void;
}

export function useCaseDraft({ setId, enabled, onCommitted, onDraftReplaced }: UseCaseDraftOptions): CaseDraftController {
    const stateRef = useRef<CaseDraftLocalState>(initialCaseDraftState);
    const [, bump] = useReducer((tick: number) => tick + 1, 0);
    const [ready, setReady] = useState(false);
    const [saveStatus, setSaveStatus] = useState<CaseDraftSaveStatus>('idle');
    const [mergeDialog, setMergeDialog] = useState<CaseDraftMergeDialogState | null>(null);

    const savingRef = useRef(false);
    const queuedRef = useRef(false);
    const onCommittedRef = useRef(onCommitted);
    onCommittedRef.current = onCommitted;
    const onDraftReplacedRef = useRef(onDraftReplaced);
    onDraftReplacedRef.current = onDraftReplaced;

    const dispatch = useCallback((action: CaseDraftAction) => {
        stateRef.current = caseDraftReducer(stateRef.current, action);
        bump();
    }, []);

    // 初始加载：进入编辑态拉取服务端草稿
    useEffect(() => {
        if (!setId || !enabled) return;
        let cancelled = false;
        setReady(false);
        stateRef.current = initialCaseDraftState;
        bump();
        void fetchCaseDraft(setId)
            .then((res) => {
                if (cancelled) return;
                dispatch({ type: 'load', patch: res.patch, draftRev: res.draft_rev, structureBaseVersion: res.structure_base_version });
                setReady(true);
                setSaveStatus('idle');
                onDraftReplacedRef.current();
            })
            .catch(() => {
                if (cancelled) return;
                // 读草稿失败按"无草稿"进入，首次 autosave 失败时再显式报错
                dispatch({ type: 'load', patch: { ops: {}, new_groups: [] }, draftRev: 0, structureBaseVersion: 0 });
                setReady(true);
                onDraftReplacedRef.current();
            });
        return () => {
            cancelled = true;
        };
    }, [dispatch, enabled, setId]);

    const runMerge = useCallback(async (snapshot: CaseDraftLocalState): Promise<boolean> => {
        if (!setId) return false;
        const res = await mergeCaseDraft(setId, buildDraftPatch(snapshot));
        if (res.conflicts?.length) {
            setMergeDialog({
                serverPatch: res.patch,
                draftRev: res.draft_rev,
                conflicts: res.conflicts,
                mineOps: snapshot.ops,
            });
            setSaveStatus('conflict');
            return false;
        }
        dispatch({ type: 'syncServer', patch: res.patch, draftRev: res.draft_rev });
        setSaveStatus('saved');
        onDraftReplacedRef.current();
        return true;
    }, [dispatch, setId]);

    const flushNow = useCallback(async (): Promise<boolean> => {
        if (!setId) return false;
        const snapshot = stateRef.current;
        if (!isDraftDirty(snapshot)) return true;
        if (savingRef.current) {
            queuedRef.current = true;
            return false;
        }
        savingRef.current = true;
        setSaveStatus('saving');
        try {
            const res = await putCaseDraft(setId, snapshot.draftRev, buildDraftPatch(snapshot), snapshot.structureBaseVersion || undefined);
            dispatch({ type: 'saved', draftRev: res.draft_rev, seq: snapshot.seq });
            setSaveStatus('saved');
            return true;
        } catch (error) {
            if (isDraftRevConflictError(error)) {
                try {
                    return await runMerge(stateRef.current);
                } catch {
                    setSaveStatus('error');
                    return false;
                }
            }
            setSaveStatus('error');
            return false;
        } finally {
            savingRef.current = false;
            if (queuedRef.current) {
                queuedRef.current = false;
                void flushNow();
            }
        }
    }, [dispatch, runMerge, setId]);

    const flushRef = useRef(flushNow);
    flushRef.current = flushNow;

    // autosave：草稿变脏后 debounce 2s 推送
    const dirty = isDraftDirty(stateRef.current);
    const seq = stateRef.current.seq;
    useEffect(() => {
        if (!enabled || !ready || !dirty || mergeDialog) return;
        const timer = window.setTimeout(() => {
            void flushRef.current();
        }, 2000);
        return () => window.clearTimeout(timer);
    }, [dirty, enabled, mergeDialog, ready, seq]);

    const resolveMerge = useCallback(async (chooseMineKeys: string[]) => {
        if (!setId || !mergeDialog) return;
        const finalPatch = resolveDraftMergeChoices(mergeDialog.serverPatch, mergeDialog.mineOps, chooseMineKeys);
        const res = await putCaseDraft(setId, mergeDialog.draftRev, finalPatch);
        dispatch({ type: 'syncServer', patch: finalPatch, draftRev: res.draft_rev });
        setMergeDialog(null);
        setSaveStatus('saved');
        onDraftReplacedRef.current();
    }, [dispatch, mergeDialog, setId]);

    const commitAll = useCallback(async (): Promise<CaseDraftCommitOutcome> => {
        if (!setId) return { status: 'unsaved' };
        const snapshot = stateRef.current;
        if (Object.keys(snapshot.ops).length === 0 && snapshot.newGroups.length === 0) {
            return { status: 'empty' };
        }
        const flushed = await flushNow();
        if (!flushed) return { status: 'unsaved' };
        let result: CaseDraftCommitResult;
        try {
            result = await commitCaseDraft(setId, {});
        } catch (error) {
            // HTTP 409：冲突挂在 error.apiData.data.conflicts，交给三方冲突对话框而非报错 toast（TC_M06_011）。
            // 草稿已随 flushNow 同步到服务端且整体未落库，本地状态无需变更。
            const conflicts = getCommitConflictsFromError(error);
            if (conflicts) return { status: 'conflict', conflicts };
            throw error;
        }
        if (result.conflicts?.length) {
            dispatch({ type: 'saved', draftRev: result.draft_rev, seq: stateRef.current.savedSeq });
            return { status: 'conflict', conflicts: result.conflicts };
        }
        dispatch({ type: 'syncServer', patch: { ops: {}, new_groups: [] }, draftRev: result.draft_rev });
        setSaveStatus('idle');
        onCommittedRef.current(result);
        return { status: 'done', result };
    }, [dispatch, flushNow, setId]);

    const discardAll = useCallback(async () => {
        if (!setId) return;
        await discardCaseDraft(setId);
        dispatch({ type: 'syncServer', patch: { ops: {}, new_groups: [] }, draftRev: 0 });
        setSaveStatus('idle');
        setMergeDialog(null);
        onDraftReplacedRef.current();
    }, [dispatch, setId]);

    return {
        state: stateRef.current,
        getState: () => stateRef.current,
        ready,
        saveStatus,
        dispatch,
        flushNow,
        commitAll,
        discardAll,
        mergeDialog,
        resolveMerge,
        dismissMergeDialog: () => setMergeDialog(null),
    };
}
