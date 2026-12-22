/**
 * @file src/components/advanced-entity/useEntityCursorGrouping.ts
 * @module query-views
 * @description 视图管理共享类型与交互支持。
 * @owner hankin
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type {
    EntityFieldDef,
    EntityGroupPathSegment,
    EntityGroupsResponse,
} from './advancedEntityTypes';
import {
    ENTITY_GROUP_LEAF_PAGE_SIZE,
    createEntityGroupPathId,
    getDefaultExpandedEntityGroupIds,
    getVisibleExpandedEntityLeafGroups,
    resolveEntityGroupTree,
    type ResolvedEntityGroupNode,
} from './entityGroupModel';

export type EntityCursorPage<Row> = {
    rows: Row[];
    total: number;
    pageSize: number;
    hasMore: boolean;
    nextCursor?: string;
    dicts?: Record<string, Record<string, string>>;
};

export type EntityLeafState<Row> = {
    rows: Row[];
    total: number;
    pageSize: number;
    hasMore: boolean;
    nextCursor?: string;
    dicts?: Record<string, Record<string, string>>;
    loaded: boolean;
    loading: boolean;
    /**
     * 静默重载中：已有数据的分组在后台重新拉取。
     * 与 loading 分开，是为了不触发「继续加载」状态行 —— 否则刷新时会凭空多出一行，
     * 加载完又消失，造成列表跳动。
     */
    refreshing: boolean;
    error?: string;
};

export type EntityGroupedDisplayRow<Row> =
    | { kind: 'group'; id: string; node: ResolvedEntityGroupNode; expanded: boolean }
    | { kind: 'entity'; id: string; row: Row; leafId: string }
    | { kind: 'status'; id: string; leafId: string; depth: number; path: EntityGroupPathSegment[]; state: EntityLeafState<Row> };

type UseEntityCursorGroupingInput<Row> = {
    enabled: boolean;
    groupBy: string[];
    fields: EntityFieldDef[];
    /** 结构性标识（视图 / 分组字段 / 筛选）。变化时清空并重新加载，显示 loading。 */
    resetKey: string;
    /**
     * 静默刷新信号。变化时保留现有分组树、展开状态和行数据，在后台重新拉取，
     * 拿到结果再替换 —— 不清空、不显示 loading。用于关闭详情抽屉后的列表刷新。
     */
    silentRefreshKey?: string | number;
    getRowId: (row: Row, index: number) => string;
    loadGroups: () => Promise<EntityGroupsResponse>;
    loadRows: (path: EntityGroupPathSegment[], cursor?: string, signal?: AbortSignal) => Promise<EntityCursorPage<Row>>;
};

const MAX_CONCURRENT_LEAF_LOADS = 3;
type PendingLeafLoad = {
    generation: number;
    controller: AbortController;
    run: () => Promise<void>;
    complete: () => void;
};

const EMPTY_LEAF_STATE: EntityLeafState<never> = {
    rows: [],
    total: 0,
    pageSize: ENTITY_GROUP_LEAF_PAGE_SIZE,
    hasMore: false,
    loaded: false,
    loading: false,
    refreshing: false,
};

export function shouldRenderEntityGroupLoadStatus<Row>(state: EntityLeafState<Row>): boolean {
    const isLoadingMore = state.loading && state.rows.length > 0;
    if (state.loading && !isLoadingMore) return true;
    if (state.error) return true;
    if (!state.loaded) return true;
    if (state.rows.length === 0) return true;
    if (state.hasMore || isLoadingMore) return true;
    return false;
}

export function useEntityCursorGrouping<Row>({
    enabled,
    groupBy,
    fields,
    resetKey,
    silentRefreshKey,
    getRowId,
    loadGroups,
    loadRows,
}: UseEntityCursorGroupingInput<Row>) {
    const loadGroupsRef = useRef(loadGroups);
    const loadRowsRef = useRef(loadRows);
    const getRowIdRef = useRef(getRowId);
    const fieldsRef = useRef(fields);
    const generationRef = useRef(0);
    const leafQueueRef = useRef<PendingLeafLoad[]>([]);
    const activeLeafLoadsRef = useRef(0);
    const leafControllersRef = useRef(new Map<string, AbortController>());
    const leafStatesRef = useRef<Record<string, EntityLeafState<Row>>>({});
    const expandedIdsRef = useRef<Set<string>>(new Set());
    const [groupTree, setGroupTree] = useState<ResolvedEntityGroupNode[]>([]);
    const [groupDicts, setGroupDicts] = useState<Record<string, Record<string, string>>>({});
    const [groupsLoading, setGroupsLoading] = useState(false);
    const [groupsError, setGroupsError] = useState<string>();
    const [warnings, setWarnings] = useState<string[]>([]);
    const [expandedIds, setExpandedIds] = useState<Set<string>>(() => new Set());
    const [leafStates, setLeafStates] = useState<Record<string, EntityLeafState<Row>>>({});
    const grouped = groupBy.length > 0;
    /**
     * 分组树加载与否要在「渲染期」就能判断。
     *
     * `grouped` 由 groupBy 同步派生，切到分组的那一帧就是 true，但 `groupsLoading`
     * 要等 loadGroupTree 所在的 effect 跑完才置 true。中间这一拍 rows 已空、loading 仍是
     * false，调用方会渲染出空状态，表现为「先闪一下空状态再出骨架」。
     * 用 groupKey 与「已加载完成的 key」比对，切换的当帧即可判定为加载中。
     */
    const groupKey = `${resetKey}::${JSON.stringify(groupBy)}`;
    const [loadedGroupKey, setLoadedGroupKey] = useState<string | null>(null);
    const groupsPending = grouped && loadedGroupKey !== groupKey && !groupsError;

    const settledGroupKey = useRef<string>();
    const groupKeyRef = useRef(groupKey);
    groupKeyRef.current = groupKey;
    loadGroupsRef.current = loadGroups;
    loadRowsRef.current = loadRows;
    getRowIdRef.current = getRowId;
    fieldsRef.current = fields;
    leafStatesRef.current = leafStates;

    const stableGetRowId = useCallback(
        (row: Row, index: number) => getRowIdRef.current(row, index),
        [],
    );

    const setLeafState = useCallback((leafId: string, updater: (state: EntityLeafState<Row>) => EntityLeafState<Row>) => {
        setLeafStates((current) => {
            const previous = current[leafId] ?? (EMPTY_LEAF_STATE as EntityLeafState<Row>);
            const next = { ...current, [leafId]: updater(previous) };
            leafStatesRef.current = next;
            return next;
        });
    }, []);

    const drainLeafQueue = useCallback((): void => {
        while (activeLeafLoadsRef.current < MAX_CONCURRENT_LEAF_LOADS && leafQueueRef.current.length) {
            const next = leafQueueRef.current.shift()!;
            if (next.generation !== generationRef.current || next.controller.signal.aborted) {
                next.complete();
                continue;
            }
            activeLeafLoadsRef.current += 1;
            void next.run().finally(() => {
                activeLeafLoadsRef.current -= 1;
                next.complete();
                drainLeafQueue();
            });
        }
    }, []);

    const cancelPendingLeafLoads = useCallback(() => {
        leafControllersRef.current.forEach(controller => controller.abort());
        leafQueueRef.current.splice(0).forEach(request => request.complete());
    }, []);

    const loadLeafPage = useCallback(async (
        leafId: string,
        path: EntityGroupPathSegment[],
        append: boolean,
        silent = false,
    ) => {
        const generation = generationRef.current;
        const requestKey = `${generation}:${leafId}`;
        const current = leafStatesRef.current[leafId];
        if (leafControllersRef.current.has(requestKey) || current?.loading || current?.refreshing) return;
        const cursor = append ? current?.nextCursor : undefined;
        if (append && (!current?.hasMore || !cursor)) return;
        const controller = new AbortController();
        leafControllersRef.current.set(requestKey, controller);
        const isSilentReload = silent && !append && (current?.rows.length ?? 0) > 0;
        setLeafState(leafId, state => isSilentReload
            ? { ...state, refreshing: true }
            : { ...state, loading: true, error: undefined });
        return new Promise<void>(resolve => {
            leafQueueRef.current.push({
                generation,
                controller,
                complete: () => {
                    leafControllersRef.current.delete(requestKey);
                    resolve();
                },
                run: async () => {
                    const visible = path.every((_, index) => expandedIdsRef.current.has(createEntityGroupPathId(path.slice(0, index + 1))));
                    if (!visible) {
                        setLeafState(leafId, state => ({ ...state, loading: false, refreshing: false }));
                        return;
                    }
                    try {
                        const response = await loadRowsRef.current(path, cursor, controller.signal);
                        if (generation !== generationRef.current || controller.signal.aborted) return;
                        setLeafState(leafId, state => ({
                            ...state,
                            rows: append ? appendUniqueRows(state.rows, response.rows, stableGetRowId) : response.rows,
                            total: response.total,
                            pageSize: response.pageSize,
                            hasMore: response.hasMore,
                            nextCursor: response.nextCursor,
                            dicts: mergeEntityDicts(state.dicts, response.dicts),
                            loaded: true,
                            loading: false,
                            refreshing: false,
                            error: undefined,
                        }));
                    } catch (error) {
                        if (generation !== generationRef.current || controller.signal.aborted) return;
                        setLeafState(leafId, state => ({
                            ...state,
                            loaded: true,
                            loading: false,
                            refreshing: false,
                            error: isSilentReload ? state.error : (error instanceof Error ? error.message : '列表加载失败'),
                        }));
                    }
                },
            });
            drainLeafQueue();
        });
    }, [drainLeafQueue, setLeafState, stableGetRowId]);

    const loadGroupTree = useCallback(async (generation: number, silent = false) => {
        // 静默刷新不置 loading，也不动展开状态：旧分组和旧行留在屏幕上直到新数据到达
        if (!silent) setGroupsLoading(true);
        setGroupsError(undefined);
        try {
            const response = await loadGroupsRef.current();
            if (generation !== generationRef.current) return;
            const dicts = response.dicts ?? {};
            const resolvedTree = resolveEntityGroupTree(response.groups, dicts, fieldsRef.current);
            const nextExpandedIds = silent
                ? expandedIdsRef.current
                : getDefaultExpandedEntityGroupIds(resolvedTree);
            setGroupDicts(dicts);
            setGroupTree(resolvedTree);
            if (!silent) {
                expandedIdsRef.current = nextExpandedIds;
                setExpandedIds(nextExpandedIds);
            }
            setWarnings(response.warnings ?? []);
            settledGroupKey.current = groupKeyRef.current;
            setLoadedGroupKey(groupKeyRef.current);
            getVisibleExpandedEntityLeafGroups(resolvedTree, nextExpandedIds).forEach((node) => {
                void loadLeafPage(node.id, node.path, false, silent);
            });
            return true;
        } catch (error) {
            if (generation !== generationRef.current) return;
            settledGroupKey.current = groupKeyRef.current;
            setGroupsError(error instanceof Error ? error.message : '分组加载失败');
            return false;
        } finally {
            if (!silent && generation === generationRef.current) setGroupsLoading(false);
        }
    }, [loadLeafPage]);

    useEffect(() => {
        generationRef.current += 1;
        cancelPendingLeafLoads();
        const generation = generationRef.current;
        setGroupTree([]);
        setGroupDicts({});
        // 分组树被清空了，「已加载」标记必须同批次失效：切走再切回时 groupKey 可能与上次相同，
        // 留着旧标记会让 groupsPending 判为 false，露出一帧空状态。
        setLoadedGroupKey(null);
        setGroupsError(undefined);
        setWarnings([]);
        setExpandedIds(new Set());
        expandedIdsRef.current = new Set();
        setLeafStates({});
        leafStatesRef.current = {};
        if (!enabled) return;
        if (grouped) {
            void loadGroupTree(generation);
        } else {
            void loadLeafPage('__ungrouped__', [], false);
        }
    }, [cancelPendingLeafLoads, enabled, grouped, loadGroupTree, loadLeafPage, resetKey]);

    useEffect(() => () => {
        generationRef.current += 1;
        cancelPendingLeafLoads();
    }, [cancelPendingLeafLoads]);

    // 静默刷新：不清空现有数据，后台重拉后替换。首次挂载不触发（上面的 effect 已经加载过）。
    const lastSilentRefreshKeyRef = useRef(silentRefreshKey);
    useEffect(() => {
        if (lastSilentRefreshKeyRef.current === silentRefreshKey) return;
        lastSilentRefreshKeyRef.current = silentRefreshKey;
        if (!enabled) return;
        const generation = generationRef.current;
        if (grouped) {
            void loadGroupTree(generation, true);
        } else {
            void loadLeafPage('__ungrouped__', [], false, true);
        }
    }, [enabled, grouped, loadGroupTree, loadLeafPage, silentRefreshKey]);

    const toggleGroup = useCallback((node: ResolvedEntityGroupNode) => {
        const willExpand = !expandedIdsRef.current.has(node.id);
        const next = new Set(expandedIdsRef.current);
        if (willExpand) next.add(node.id);
        else next.delete(node.id);
        expandedIdsRef.current = next;
        setExpandedIds(next);
        if (willExpand) {
            getVisibleExpandedEntityLeafGroups([node], next).forEach((leaf) => {
                if (!leafStatesRef.current[leaf.id]?.loaded) {
                    void loadLeafPage(leaf.id, leaf.path, false);
                }
            });
        }
    }, [loadLeafPage]);

    const refreshSilently = useCallback(async () => {
        if (!enabled) return false;
        const generation = generationRef.current;
        if (grouped) return await loadGroupTree(generation, true);
        await loadLeafPage('__ungrouped__', [], false, true);
        return true;
    }, [enabled, grouped, loadGroupTree, loadLeafPage]);

    const retryGroups = useCallback(() => {
        generationRef.current += 1;
        cancelPendingLeafLoads();
        setLeafStates({});
        leafStatesRef.current = {};
        const generation = generationRef.current;
        void loadGroupTree(generation);
    }, [cancelPendingLeafLoads, loadGroupTree]);

    const groupedRows = useMemo(() => flattenGroupRows(
        groupTree,
        expandedIds,
        leafStates,
        stableGetRowId,
    ), [expandedIds, groupTree, leafStates, stableGetRowId]);

    const mergedDicts = useMemo(() => Object.values(leafStates).reduce(
        (result, state) => mergeEntityDicts(result, state.dicts),
        groupDicts,
    ), [groupDicts, leafStates]);

    const ungroupedState = leafStates.__ungrouped__ ?? (EMPTY_LEAF_STATE as EntityLeafState<Row>);

    return {
        grouped,
        groupedRows,
        groupTree,
        groupsSettled: settledGroupKey.current === groupKey,
        groupsLoading: groupsLoading || groupsPending,
        groupsError,
        warnings,
        mergedDicts,
        ungroupedState,
        toggleGroup,
        retryGroups,
        refreshSilently,
        loadMore: (leafId: string, path: EntityGroupPathSegment[]) => loadLeafPage(leafId, path, true),
        retryLeaf: (leafId: string, path: EntityGroupPathSegment[]) => loadLeafPage(
            leafId,
            path,
            Boolean(leafStatesRef.current[leafId]?.rows.length),
        ),
        loadMoreUngrouped: () => loadLeafPage('__ungrouped__', [], true),
        retryUngrouped: () => loadLeafPage('__ungrouped__', [], Boolean(ungroupedState.rows.length)),
    };
}

function flattenGroupRows<Row>(
    nodes: ResolvedEntityGroupNode[],
    expandedIds: Set<string>,
    leafStates: Record<string, EntityLeafState<Row>>,
    getRowId: (row: Row, index: number) => string,
): EntityGroupedDisplayRow<Row>[] {
    const rows: EntityGroupedDisplayRow<Row>[] = [];
    const visit = (list: ResolvedEntityGroupNode[]) => {
        list.forEach((node) => {
            const expanded = expandedIds.has(node.id);
            rows.push({ kind: 'group', id: `group:${node.id}`, node, expanded });
            if (!expanded) return;
            if (node.children?.length) {
                visit(node.children);
                return;
            }
            const state = leafStates[node.id] ?? (EMPTY_LEAF_STATE as EntityLeafState<Row>);
            state.rows.forEach((row, index) => {
                rows.push({
                    kind: 'entity',
                    id: `entity:${node.id}:${getRowId(row, index)}`,
                    row,
                    leafId: node.id,
                });
            });
            if (shouldRenderEntityGroupLoadStatus(state)) {
                rows.push({
                    kind: 'status',
                    id: `status:${node.id}`,
                    leafId: node.id,
                    depth: node.depth + 1,
                    path: node.path,
                    state,
                });
            }
        });
    };
    visit(nodes);
    return rows;
}

function appendUniqueRows<Row>(
    current: Row[],
    incoming: Row[],
    getRowId: (row: Row, index: number) => string,
): Row[] {
    const seen = new Set(current.map((row, index) => getRowId(row, index)));
    return [...current, ...incoming.filter((row, index) => {
        const id = getRowId(row, current.length + index);
        if (seen.has(id)) return false;
        seen.add(id);
        return true;
    })];
}

function mergeEntityDicts(
    left: Record<string, Record<string, string>> | undefined,
    right: Record<string, Record<string, string>> | undefined,
): Record<string, Record<string, string>> {
    const result = { ...(left ?? {}) };
    Object.entries(right ?? {}).forEach(([field, values]) => {
        result[field] = { ...(result[field] ?? {}), ...values };
    });
    return result;
}
