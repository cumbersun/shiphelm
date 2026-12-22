import { useCallback, useEffect, useRef } from 'react';
import { COMMAND_PALETTE_EVENTS, reportCollectRequest } from '@/lib/analytics';
import type { CommandSearchScope } from './commandPaletteModel';

export type CommandPaletteOpenSource = 'shortcut' | 'sidebar';

export type CommandPaletteActionType = 'open' | 'create' | 'view_all' | 'copy' | 'favorite' | 'switch_space';

/** 混合搜索并发查询的后端来源数，与 global_navigation_logic.go 的来源列表保持一致。 */
const MIXED_SEARCH_SOURCE_COUNT = 5;

export interface CommandPaletteSearchSnapshot {
    /** 当前查询条件的稳定签名，用于去重同一次远程返回。 */
    signature: string;
    updatedAt: number;
    failed: boolean;
    resultCount: number;
    unavailableCount: number;
    scope: CommandSearchScope | null;
    keywordLength: number;
    filterCount: number;
    mode: 'search' | 'command_target';
}

interface CommandPaletteSession {
    id: string;
    openedAt: number;
    succeeded: boolean;
}

function createSessionId() {
    return `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10)}`;
}

/**
 * CmdK 埋点：一次打开到关闭为一个会话，会话内的搜索返回与操作结果都带同一 session_id。
 * 口径说明见 src/lib/analytics/command-palette.md。
 */
export function useCommandPaletteAnalytics(open: boolean, openSource: CommandPaletteOpenSource) {
    const sessionRef = useRef<CommandPaletteSession | null>(null);
    const openSourceRef = useRef(openSource);
    const reportedSearchesRef = useRef(new Set<string>());
    openSourceRef.current = openSource;

    useEffect(() => {
        if (!open) {
            sessionRef.current = null;
            return;
        }
        const session = { id: createSessionId(), openedAt: Date.now(), succeeded: false };
        sessionRef.current = session;
        reportedSearchesRef.current = new Set();
        reportCollectRequest(COMMAND_PALETTE_EVENTS.OPEN, { session_id: session.id, source: openSourceRef.current });
    }, [open]);

    const trackAction = useCallback((
        actionType: CommandPaletteActionType,
        params: { result?: 'success' | 'fail'; targetType?: string; newTab?: boolean; withKeyword?: boolean } = {},
    ) => {
        const session = sessionRef.current;
        if (!session) return;
        const result = params.result ?? 'success';
        const isFirstSuccess = result === 'success' && !session.succeeded;
        if (result === 'success') session.succeeded = true;
        reportCollectRequest(COMMAND_PALETTE_EVENTS.ACTION_RESULT, {
            session_id: session.id,
            action_type: actionType,
            result,
            elapsed_ms: Date.now() - session.openedAt,
            is_first_success: isFirstSuccess,
            ...(params.targetType ? { target_type: params.targetType } : {}),
            ...(params.newTab !== undefined ? { new_tab: params.newTab } : {}),
            ...(params.withKeyword !== undefined ? { with_keyword: params.withKeyword } : {}),
        });
    }, []);

    const trackSearch = useCallback((snapshot: CommandPaletteSearchSnapshot) => {
        const session = sessionRef.current;
        if (!session) return;
        const key = `${snapshot.signature}@${snapshot.updatedAt}`;
        // 切回缓存中的旧条件不会发新请求，同一次返回在会话内只记一次。
        if (reportedSearchesRef.current.has(key)) return;
        reportedSearchesRef.current.add(key);
        const expectedSources = snapshot.scope ? 1 : MIXED_SEARCH_SOURCE_COUNT;
        const searchStatus = snapshot.failed || snapshot.unavailableCount >= expectedSources
            ? 'all_fail'
            : snapshot.unavailableCount > 0 ? 'partial_fail' : 'success';
        reportCollectRequest(COMMAND_PALETTE_EVENTS.SEARCH_RESULT, {
            session_id: session.id,
            search_status: searchStatus,
            result_count: snapshot.resultCount,
            unavailable_count: snapshot.unavailableCount,
            scope: snapshot.scope ?? 'all',
            keyword_length: snapshot.keywordLength,
            filter_count: snapshot.filterCount,
            mode: snapshot.mode,
        });
    }, []);

    return { trackAction, trackSearch };
}
