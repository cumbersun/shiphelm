import { markNavigation, sourcedUrl } from '@/lib/analytics/navigationUsage';
import { ConcentricRing } from '@/ui/ConcentricRing';
import { Tooltip } from '@gate/gate-ui';
import { useEffect, useMemo, useRef } from 'react';
import { Search, SquareTerminal, X } from 'lucide-react';
import { useLocation, useNavigate } from 'react-router-dom';
import { Dialog } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { IconSearch } from '@/ui/icons';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import {
    fetchGlobalSearch,
    touchNavigationFavorite,
    useDeleteNavigationFavoriteMutation,
    useGlobalSearchQuery,
    useNavigationCapabilitiesQuery,
    useNavigationFavoritesQuery,
    usePutNavigationFavoriteMutation,
    type NavigationFavorite,
} from '@/api/globalNavigationApi';
import { saveSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import { useUsersQuery } from '@/api/requirementApi';
import {
    buildCommandTargetPath,
    buildCommandPaletteHomeContent,
    buildQuickCreatePath,
    buildScopedSearchPath,
    commandItemKey,
    favoriteToCommandItem,
    filterCommandItemsForSpace,
    mergeCommandTargets,
    pageToCommandItem,
    QUICK_CREATE_ITEMS,
    rankCommandItems,
    readCommandRecents,
    resolveSlashScope,
    searchResultToCommandItem,
    SLASH_SCOPE_OPTIONS,
    writeCommandRecent,
    type CommandPageDefinition,
    type CommandPaletteItem,
    type CommandSearchScope,
    type ScopedSearchState,
} from './commandPaletteModel';
import {
    buildCommandPreset,
    buildUnifiedSlashOptions,
    COMMAND_MODE_DEFINITIONS,
    COMMAND_MODE_GROUP_LABELS,
    filterCommandModeSpaces,
    filterUnifiedSlashOptions,
    resolveUnifiedScopeInput,
    resolveUnifiedSlashInput,
    type CommandModeCommandId,
    type UnifiedSlashOption,
} from './commandModeModel';
import { resolveCurrentCommandTarget } from './currentCommandTarget';
import { useCommandPaletteController } from './useCommandPaletteController';
import { useCommandPaletteAnalytics, type CommandPaletteOpenSource } from './useCommandPaletteAnalytics';
import { CommandResultRow, CommandResultSkeletonRows } from './CommandPaletteResults';
import { CommandPaletteFavorites } from './CommandPaletteHome';
import {
    CommandPaletteScopeSelector,
    CommandPaletteStructuredFilters,
    PRIORITY_OPTIONS,
    SCOPE_LABELS,
    STATUS_OPTIONS,
} from './CommandPaletteFilters';
import { CommandPaletteCommandMenu } from './CommandPaletteCommandMenu';

export interface CommandPaletteSpace {
    id: string;
    name: string;
}

export interface CommandPaletteProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    currentSpaceId?: string;
    currentSpaceName?: string;
    userId?: string | null;
    pages: CommandPageDefinition[];
    spaces?: CommandPaletteSpace[];
    onSelectSpace: (spaceId: string) => void;
    onSwitchSpace?: (spaceId: string) => void;
    /** 本次打开的入口，仅用于埋点。 */
    openSource?: CommandPaletteOpenSource;
}

const SOURCE_LABELS: Record<string, string> = {
    projects: '项目', requirements: '需求', bugs: 'BUG', tasks: '任务', views: '视图',
};

async function copyToClipboard(value: string) {
    if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(value);
        return;
    }
    const textarea = document.createElement('textarea');
    textarea.value = value;
    textarea.style.position = 'fixed';
    textarea.style.opacity = '0';
    document.body.appendChild(textarea);
    textarea.select();
    const copied = document.execCommand('copy');
    textarea.remove();
    if (!copied) throw new Error('copy failed');
}

export function CommandPalette({
    open,
    onOpenChange,
    currentSpaceId,
    currentSpaceName,
    userId,
    pages,
    spaces = [],
    onSelectSpace,
    onSwitchSpace,
    openSource = 'shortcut',
}: CommandPaletteProps) {
    const navigate = useNavigate();
    const location = useLocation();
    const inputRef = useRef<HTMLInputElement>(null);
    const scopeTriggerRef = useRef<HTMLButtonElement>(null);
    const scopeOptionRefs = useRef<Array<HTMLButtonElement | null>>([]);
    const personTriggerRef = useRef<HTMLButtonElement>(null);
    const personOptionRefs = useRef<Array<HTMLButtonElement | null>>([]);
    const previousFocusRef = useRef<HTMLElement | null>(null);
    const wasOpenRef = useRef(false);
    const currentTargetRef = useMemo(
        () => resolveCurrentCommandTarget(location.pathname, location.search),
        [location.pathname, location.search],
    );
    const {
        query, setQuery, debouncedQuery, setDebouncedQuery, scope, setScope,
        statuses, setStatuses, priorities, setPriorities, person, setPerson,
        openFilter, setOpenFilter, filterIndex, setFilterIndex, personQuery, setPersonQuery,
        undoState, setUndoState, activeIndex, setActiveIndex,
        navigationMethod, setNavigationMethod, recents, setRecents, commandMode, setCommandMode,
        selectedCommand, setSelectedCommand, commandFeedback, setCommandFeedback,
        pendingFavoriteKey, setPendingFavoriteKey,
    } = useCommandPaletteController(open, userId);
    const { trackAction, trackSearch } = useCommandPaletteAnalytics(open, openSource);
    const favoritesQuery = useNavigationFavoritesQuery(open);
    const capabilitiesQuery = useNavigationCapabilitiesQuery(currentSpaceId, open);
    const putFavorite = usePutNavigationFavoriteMutation();
    const deleteFavorite = useDeleteNavigationFavoriteMutation();
    const commandTargetStep = commandMode && selectedCommand?.step === 'target';
    const currentTargetQuery = useGlobalSearchQuery({
        q: currentTargetRef?.targetId ?? '',
        currentSpaceId,
        targetType: currentTargetRef?.type,
    }, open && Boolean(currentTargetRef) && Boolean(currentSpaceId));
    const searchQuery = useGlobalSearchQuery({
        q: commandMode && !commandTargetStep ? '' : debouncedQuery,
        currentSpaceId,
        targetType: scope ?? undefined,
        statuses,
        priorities,
        personId: person?.id,
    }, open && (!commandMode || commandTargetStep));
    const usersQuery = useUsersQuery({
        status: 'ACTIVE', spaceId: currentSpaceId, keyword: personQuery.trim() || undefined, page: 1, pageSize: 20,
    }, { enabled: open && openFilter === 'person' && Boolean(currentSpaceId), staleTime: 30_000 });

    useEffect(() => {
        if (!open || !currentSpaceId || (commandMode && !commandTargetStep)) return;
        if (searchQuery.fetchStatus !== 'idle') return;
        const filterCount = statuses.length + priorities.length + (person ? 1 : 0);
        // 无关键词、无筛选的范围浏览不算有效搜索。
        if (!debouncedQuery && filterCount === 0) return;
        const failed = searchQuery.isError;
        if (!failed && (!searchQuery.isSuccess || searchQuery.isPlaceholderData)) return;
        trackSearch({
            signature: JSON.stringify([scope, debouncedQuery, statuses, priorities, person?.id]),
            updatedAt: failed ? searchQuery.errorUpdatedAt : searchQuery.dataUpdatedAt,
            failed,
            resultCount: failed ? 0 : searchQuery.data?.list.length ?? 0,
            unavailableCount: failed ? 0 : searchQuery.data?.unavailableSources?.length ?? 0,
            scope,
            keywordLength: debouncedQuery.length,
            filterCount,
            mode: commandTargetStep ? 'command_target' : 'search',
        });
    }, [
        open, currentSpaceId, commandMode, commandTargetStep, debouncedQuery, scope, statuses, priorities, person,
        searchQuery.fetchStatus, searchQuery.isError, searchQuery.isSuccess, searchQuery.isPlaceholderData,
        searchQuery.dataUpdatedAt, searchQuery.errorUpdatedAt, searchQuery.data, trackSearch,
    ]);

    useEffect(() => {
        if (open && !wasOpenRef.current) {
            previousFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
            wasOpenRef.current = true;
            return;
        }
        if (!open && wasOpenRef.current) {
            wasOpenRef.current = false;
            const previousFocus = previousFocusRef.current;
            previousFocusRef.current = null;
            window.requestAnimationFrame(() => {
                if (previousFocus?.isConnected) previousFocus.focus();
            });
        }
    }, [open]);

    useEffect(() => {
        if (open) requestAnimationFrame(() => inputRef.current?.focus());
    }, [open]);

    useEffect(() => {
        if (scope || commandMode) return;
        const scoped = resolveSlashScope(query);
        if (scoped) {
            setScope(scoped.scope);
            setQuery(scoped.keyword);
            setDebouncedQuery(scoped.keyword);
            setOpenFilter(null);
            return;
        }
        const resolved = resolveUnifiedSlashInput(query);
        if (!resolved) return;
        setCommandMode(true);
        setSelectedCommand(null);
        setCommandFeedback('');
        setQuery(resolved.query);
        setDebouncedQuery(resolved.query);
        setOpenFilter(null);
    }, [commandMode, query, scope]);

    useEffect(() => {
        if (!commandMode || selectedCommand) return;
        const resolved = resolveUnifiedScopeInput(query);
        if (!resolved) return;
        setCommandMode(false);
        setSelectedCommand(null);
        setScope(resolved.scope);
        setStatuses([]);
        setPriorities([]);
        setPerson(null);
        setQuery(resolved.keyword);
        setDebouncedQuery(resolved.keyword);
        setOpenFilter(null);
        setActiveIndex(0);
    }, [commandMode, query, selectedCommand]);

    const favorites = favoritesQuery.data ?? [];
    const visibleFavorites = useMemo(() => {
        const pageByKey = new Map(pages.map((page) => [page.key, page]));
        return favorites.flatMap((favorite) => {
            if (favorite.targetType !== 'page') return [favorite];
            const page = favorite.pageKey ? pageByKey.get(favorite.pageKey) : undefined;
            return page ? [{ ...favorite, title: page.title }] : [];
        });
    }, [favorites, pages]);
    const favoriteItems = useMemo(
        () => filterCommandItemsForSpace(visibleFavorites.map(favoriteToCommandItem), currentSpaceId),
        [currentSpaceId, visibleFavorites],
    );
    const scopedFavoriteKeys = useMemo(() => new Set(favoriteItems.map((item) => item.key)), [favoriteItems]);
    const favoriteByKey = useMemo(() => new Map(visibleFavorites.flatMap((favorite) => {
        const key = commandItemKey(favorite.targetType, favorite.targetId, favorite.pageKey, favorite.spaceId);
        return scopedFavoriteKeys.has(key) ? [[key, favorite] as const] : [];
    })), [scopedFavoriteKeys, visibleFavorites]);
    const favoriteKeys = useMemo(() => new Set(favoriteByKey.keys()), [favoriteByKey]);
    const scopedRecents = useMemo(() => filterCommandItemsForSpace(recents, currentSpaceId), [currentSpaceId, recents]);
    const recentKeys = useMemo(() => new Set(scopedRecents.map((item) => item.key)), [scopedRecents]);
    const normalizedQuery = query.trim();
    const quickCreateItems = useMemo(() => QUICK_CREATE_ITEMS.map((item) => {
        let disabledReason: string | undefined;
        if (!currentSpaceId) {
            disabledReason = '请先选择空间';
        } else if (capabilitiesQuery.isPending) {
            disabledReason = '正在检查创建权限';
        } else if (capabilitiesQuery.isError) {
            disabledReason = '权限状态暂不可用，请稍后重试';
        } else if (item.type === 'create_requirement' && !capabilitiesQuery.data?.canCreateRequirement) {
            disabledReason = '当前空间无新建需求权限';
        } else if (item.type === 'create_bug' && !capabilitiesQuery.data?.canCreateBug) {
            disabledReason = '当前空间无新建 BUG 权限';
        }
        return disabledReason ? { ...item, subtitle: disabledReason, disabledReason } : item;
    }), [capabilitiesQuery.data, capabilitiesQuery.isError, capabilitiesQuery.isPending, currentSpaceId]);
    const pageItems = useMemo(
        () => filterCommandItemsForSpace(pages.map((page) => pageToCommandItem(page, currentSpaceId)), currentSpaceId),
        [currentSpaceId, pages],
    );
    const currentObject = useMemo(() => {
        if (!currentTargetRef || currentTargetQuery.isPlaceholderData) return null;
        const match = currentTargetQuery.data?.list.find((item) => (
            item.type === currentTargetRef.type && item.targetId === currentTargetRef.targetId
        ));
        return match ? searchResultToCommandItem(match) : null;
    }, [currentTargetQuery.data?.list, currentTargetQuery.isPlaceholderData, currentTargetRef]);
    const searchResultIsCurrent = debouncedQuery === normalizedQuery && !searchQuery.isPlaceholderData;
    const remoteItems = useMemo(
        () => searchResultIsCurrent ? filterCommandItemsForSpace((searchQuery.data?.list ?? [])
            .filter((item) => !scope || item.type === scope)
            .map(searchResultToCommandItem), currentSpaceId) : [],
        [currentSpaceId, scope, searchQuery.data?.list, searchResultIsCurrent],
    );
    const resultItems = useMemo(() => {
        if (scope) return remoteItems;
        if (!normalizedQuery) return [];
        const targets = mergeCommandTargets(favoriteItems, pageItems, scopedRecents, remoteItems);
        return rankCommandItems([...quickCreateItems, ...targets], normalizedQuery, favoriteKeys, recentKeys, 50);
    }, [favoriteItems, favoriteKeys, normalizedQuery, pageItems, quickCreateItems, recentKeys, remoteItems, scope, scopedRecents]);
    const plainGrouped = useMemo(() => {
        if (scope || !normalizedQuery) return { items: resultItems, sections: new Map<string, string>() };
        const normalized = normalizedQuery.toLocaleLowerCase();
        const exact = resultItems.filter((item) => item.kind === 'target' && (
            item.targetId?.toLocaleLowerCase() === normalized
            || item.number?.toLocaleLowerCase() === normalized
            || item.title.toLocaleLowerCase() === normalized
        )).slice(0, 3);
        const exactKeys = new Set(exact.map((item) => item.key));
        const definitions: Array<{ key: string; label: string; matches: (item: CommandPaletteItem) => boolean }> = [
            { key: 'requirement', label: '需求', matches: (item) => item.type === 'requirement' },
            { key: 'task', label: '任务', matches: (item) => item.type === 'task' },
            { key: 'bug', label: 'BUG', matches: (item) => item.type === 'bug' },
            { key: 'project', label: '项目', matches: (item) => item.type === 'project' },
            { key: 'page', label: '页面与视图', matches: (item) => ['page', 'query_view', 'resource_calendar_view'].includes(item.type) },
            { key: 'action', label: '快捷操作', matches: (item) => item.kind === 'action' },
        ];
        const businessGroupCount = definitions.slice(0, 4).filter((definition) => resultItems.some(definition.matches)).length;
        const perBusinessGroup = businessGroupCount === 1 ? 8 : 3;
        const items = [...exact];
        const sections = new Map<string, string>();
        if (exact[0]) sections.set(exact[0].key, '最佳匹配');
        definitions.forEach((definition, index) => {
            const group = resultItems.filter((item) => !exactKeys.has(item.key) && definition.matches(item)).slice(0, index < 4 ? perBusinessGroup : 3);
            if (group[0]) sections.set(group[0].key, definition.label);
            items.push(...group);
        });
        return { items, sections };
    }, [normalizedQuery, resultItems, scope]);
    const homeRecents = useMemo(() => scopedRecents.filter((item) => !favoriteKeys.has(item.key)).slice(0, 5), [favoriteKeys, scopedRecents]);
    const homeCommon = useMemo(() => pageItems.filter((item) => (
        ['/', '/project-space/projects', '/project-space/requirements-v2', '/project-space/bugs'].includes(item.pageKey ?? '')
        && !favoriteKeys.has(item.key)
        && !recentKeys.has(item.key)
    )).slice(0, 4), [favoriteKeys, pageItems, recentKeys]);
    const homeContent = useMemo(
        () => buildCommandPaletteHomeContent(favoriteItems, quickCreateItems, homeRecents, homeCommon),
        [favoriteItems, homeCommon, homeRecents, quickCreateItems],
    );
    const homeFavorites = homeContent.pinnedFavorites;
    const homeMode = !commandMode && !scope && !normalizedQuery;
    const homeFavoriteOptionCount = homeMode ? homeFavorites.length : 0;
    const commandDefinitions = useMemo(() => COMMAND_MODE_DEFINITIONS.map((command) => {
        let disabledReason: string | undefined;
        const currentObjectCommand = [
            'copy_current_object_link', 'copy_current_number', 'copy_current_title',
            'copy_current_reference', 'toggle_current_favorite', 'open_current_object',
        ].includes(command.id);
        if (currentObjectCommand && !currentTargetRef) {
            disabledReason = '当前页面没有可操作对象';
        } else if (currentObjectCommand && (currentTargetQuery.isFetching || currentTargetQuery.isPlaceholderData)) {
            disabledReason = '正在识别当前对象';
        } else if (currentObjectCommand && !currentObject) {
            disabledReason = '当前对象暂不可用';
        } else if (['copy_current_number', 'copy_current_reference'].includes(command.id) && !currentObject?.number) {
            disabledReason = '当前对象没有可复制编号';
        } else if (command.id === 'create_requirement') {
            disabledReason = quickCreateItems.find((item) => item.type === 'create_requirement')?.disabledReason;
        } else if (command.id === 'create_bug') {
            disabledReason = quickCreateItems.find((item) => item.type === 'create_bug')?.disabledReason;
        } else if (['my_tasks', 'my_bugs', 'my_requirements'].includes(command.id) && (!currentSpaceId || !userId)) {
            disabledReason = currentSpaceId ? '当前用户信息不可用' : '请先选择空间';
        } else if (command.id === 'switch_space' && spaces.length === 0) {
            disabledReason = '暂无可切换空间';
        }
        return { ...command, disabledReason };
    }), [currentObject, currentSpaceId, currentTargetQuery.isFetching, currentTargetQuery.isPlaceholderData, currentTargetRef, quickCreateItems, spaces.length, userId]);
    const commandOptions = useMemo(
        () => filterUnifiedSlashOptions(buildUnifiedSlashOptions(commandDefinitions), query),
        [commandDefinitions, query],
    );
    const commandTargetItems = useMemo(() => {
        if (!commandTargetStep) return [];
        const targets = mergeCommandTargets(favoriteItems, scopedRecents, pageItems, remoteItems);
        const ranked = normalizedQuery
            ? rankCommandItems(targets, normalizedQuery, favoriteKeys, recentKeys, 30)
            : targets.slice(0, 20);
        if (selectedCommand?.id === 'copy_number' || selectedCommand?.id === 'copy_reference') {
            return ranked.filter((item) => Boolean(item.number));
        }
        return ranked;
    }, [commandTargetStep, favoriteItems, favoriteKeys, normalizedQuery, pageItems, recentKeys, remoteItems, scopedRecents, selectedCommand?.id]);
    const commandSpaceOptions = useMemo(
        () => selectedCommand?.step === 'space' ? filterCommandModeSpaces(spaces, query) : [],
        [query, selectedCommand?.step, spaces],
    );
    const commandSectionStarts = useMemo(() => {
        const seen = new Set<string>();
        const sections = new Map<string, string>();
        commandOptions.forEach((command) => {
            if (seen.has(command.group)) return;
            seen.add(command.group);
            sections.set(command.id, COMMAND_MODE_GROUP_LABELS[command.group]);
        });
        return sections;
    }, [commandOptions]);
    const visibleItems = scope
        ? resultItems
        : normalizedQuery
        ? plainGrouped.items
        : homeContent.listItems;
    const searchHasMore = searchResultIsCurrent && Boolean(searchQuery.data?.hasMore);
    const showViewAll = Boolean(scope) && searchHasMore;
    const supportsStructuredFilters = scope === 'requirement' || scope === 'task' || scope === 'bug' || scope === 'project';

    useEffect(() => setActiveIndex(0), [commandMode, debouncedQuery, scope, selectedCommand?.id, statuses, priorities, person?.id]);
    useEffect(() => {
        const count = commandMode
            ? selectedCommand?.step === 'target'
                ? commandTargetItems.length
                : selectedCommand?.step === 'space'
                    ? commandSpaceOptions.length
                    : commandOptions.length
            : homeFavoriteOptionCount + visibleItems.length + (showViewAll ? 1 : 0);
        if (activeIndex >= count) setActiveIndex(Math.max(count - 1, 0));
    }, [activeIndex, commandMode, commandOptions.length, commandSpaceOptions.length, commandTargetItems.length, homeFavoriteOptionCount, selectedCommand?.step, showViewAll, visibleItems.length]);

    const close = () => onOpenChange(false);

    const resolveFavoriteItem = async (item: CommandPaletteItem) => {
        if (item.type !== 'task' || item.requirementId) return item;
        if (!item.targetId || !currentSpaceId) return item;
        try {
            const resolved = await fetchGlobalSearch(item.targetId, currentSpaceId);
            const match = resolved.list.find((candidate) => candidate.type === item.type && candidate.targetId === item.targetId);
            return match ? searchResultToCommandItem(match) : item;
        } catch {
            return item;
        }
    };

    const currentScopedState = (): ScopedSearchState | null => scope ? {
        scope, keyword: query.trim(), statuses, priorities, personId: person?.id, personName: person?.name,
    } : null;

    const runItem = async (rawItem: CommandPaletteItem, newTab = false) => {
        if (rawItem.disabledReason) return;
        if (rawItem.type === 'create_requirement' || rawItem.type === 'create_bug') {
            const path = buildQuickCreatePath(rawItem.type, currentSpaceId);
            if (!path) return;
            trackAction('create', { targetType: rawItem.type, newTab, withKeyword: Boolean(normalizedQuery) });
            close();
            if (newTab) window.open(path, '_blank', 'noopener,noreferrer');
            else { markNavigation(path, 'search'); navigate(path); }
            return;
        }
        const item = await resolveFavoriteItem(rawItem);
        const path = buildCommandTargetPath(item, currentSpaceId);
        if (!path) return;
        if (item.spaceId) {
            onSelectSpace(item.spaceId);
            saveSelectedProjectSpaceId(item.spaceId);
        }
        writeCommandRecent(userId, item);
        setRecents(readCommandRecents(userId));
        const favorite = favoriteByKey.get(rawItem.key);
        if (favorite) {
            void touchNavigationFavorite(favorite.id).then(() => favoritesQuery.refetch());
        }
        trackAction('open', { targetType: item.type, newTab, withKeyword: Boolean(normalizedQuery) });
        close();
        if (newTab) window.open(sourcedUrl(path, 'search'), '_blank', 'noopener,noreferrer');
        else { markNavigation(path, 'search'); navigate(path); }
    };

    const runViewAll = () => {
        const state = currentScopedState();
        if (!state) return;
        const path = buildScopedSearchPath(state, currentSpaceId);
        if (!path) return;
        trackAction('view_all', { targetType: state.scope, withKeyword: Boolean(state.keyword) });
        close();
        markNavigation(path, 'search');
        navigate(path);
    };

    const selectScope = (nextScope: CommandSearchScope) => {
        if (scope && scope !== nextScope) {
            setUndoState({ scope, keyword: query, statuses, priorities, personId: person?.id, personName: person?.name });
        }
        setScope(nextScope);
        setStatuses([]);
        setPriorities([]);
        setPerson(null);
        setQuery(scope ? query : query.replace(/^\s*\/\S*\s*/, ''));
        setOpenFilter(null);
        requestAnimationFrame(() => inputRef.current?.focus());
    };

    const clearScope = () => {
        setScope(null);
        setStatuses([]);
        setPriorities([]);
        setPerson(null);
        setOpenFilter(null);
        requestAnimationFrame(() => inputRef.current?.focus());
    };

    const removeLastConstraint = () => {
        if (person) setPerson(null);
        else if (priorities.length) setPriorities((values) => values.slice(0, -1));
        else if (statuses.length) setStatuses((values) => values.slice(0, -1));
        else clearScope();
    };

    const toggleFavorite = async (item: CommandPaletteItem) => {
        if (item.kind !== 'target' || pendingFavoriteKey) return false;
        const favorite = favoriteByKey.get(item.key);
        setPendingFavoriteKey(item.key);
        try {
            if (favorite) {
                await deleteFavorite.mutateAsync(favorite.id);
                setCommandFeedback(`已取消收藏 ${item.title}`);
            } else {
                await putFavorite.mutateAsync({
                    targetType: item.type as NavigationFavorite['targetType'],
                    targetId: item.targetId,
                    pageKey: item.pageKey,
                    spaceId: item.spaceId,
                    title: item.title,
                });
                setCommandFeedback(`已收藏 ${item.title}`);
            }
            trackAction('favorite', { targetType: item.type });
            return true;
        } catch {
            setCommandFeedback(`${favorite ? '取消收藏' : '收藏'}失败，请重试`);
            trackAction('favorite', { result: 'fail', targetType: item.type });
            return false;
        } finally {
            setPendingFavoriteKey(null);
        }
    };

    const exitCommandMode = () => {
        setCommandMode(false);
        setSelectedCommand(null);
        setCommandFeedback('');
        setQuery('');
        setDebouncedQuery('');
        setActiveIndex(0);
        requestAnimationFrame(() => inputRef.current?.focus());
    };

    const backCommandMode = () => {
        if (!selectedCommand) {
            exitCommandMode();
            return;
        }
        setSelectedCommand(null);
        setCommandFeedback('');
        setQuery('');
        setDebouncedQuery('');
        setActiveIndex(0);
        requestAnimationFrame(() => inputRef.current?.focus());
    };

    const applyCommandPreset = (commandId: CommandModeCommandId) => {
        const preset = buildCommandPreset(commandId, userId);
        if (!preset) return;
        setCommandMode(false);
        setSelectedCommand(null);
        setCommandFeedback('');
        setScope(preset.scope);
        setStatuses(preset.statuses);
        setPriorities(preset.priorities);
        setPerson(preset.personId ? { id: preset.personId, name: preset.personName || preset.personId } : null);
        setQuery(preset.keyword);
        setDebouncedQuery(preset.keyword);
        setActiveIndex(0);
    };

    const runCurrentObjectCommand = async (commandId: CommandModeCommandId) => {
        if (!currentObject) {
            setCommandFeedback('当前对象暂不可用，请稍后重试');
            return;
        }
        if (commandId === 'toggle_current_favorite') {
            await toggleFavorite(currentObject);
            return;
        }
        if (commandId === 'open_current_object') {
            await runItem(currentObject);
            return;
        }
        const path = buildCommandTargetPath(currentObject, currentSpaceId);
        let value = '';
        let success = '';
        if (commandId === 'copy_current_object_link' && path) {
            value = new URL(path, window.location.origin).toString();
            success = `已复制 ${currentObject.number || currentObject.title} 的链接`;
        } else if (commandId === 'copy_current_number' && currentObject.number) {
            value = currentObject.number;
            success = `已复制 ${currentObject.number}`;
        } else if (commandId === 'copy_current_title') {
            value = currentObject.title;
            success = `已复制 ${currentObject.title}`;
        } else if (commandId === 'copy_current_reference' && currentObject.number) {
            value = `${currentObject.number} ${currentObject.title}`;
            success = `已复制 ${currentObject.number} 和标题`;
        }
        if (!value) {
            setCommandFeedback('当前对象不支持此操作');
            return;
        }
        try {
            await copyToClipboard(value);
            setCommandFeedback(success);
            trackAction('copy', { targetType: currentObject.type });
        } catch {
            setCommandFeedback('复制失败，请重试');
            trackAction('copy', { result: 'fail', targetType: currentObject.type });
        }
    };

    const runUnifiedSlashOption = async (option: UnifiedSlashOption & { disabledReason?: string }) => {
        if (option.disabledReason) return;
        setCommandFeedback('');
        if (option.kind === 'scope') {
            setCommandMode(false);
            setSelectedCommand(null);
            setScope(option.scope);
            setStatuses([]);
            setPriorities([]);
            setPerson(null);
            setQuery('');
            setDebouncedQuery('');
            setOpenFilter(null);
            setActiveIndex(0);
            requestAnimationFrame(() => inputRef.current?.focus());
            return;
        }
        const command = option;
        if (command.step !== 'immediate') {
            setSelectedCommand(command);
            setQuery('');
            setDebouncedQuery('');
            setActiveIndex(0);
            requestAnimationFrame(() => inputRef.current?.focus());
            return;
        }
        if (command.id === 'copy_current_link') {
            try {
                await copyToClipboard(new URL(`${location.pathname}${location.search}${location.hash}`, window.location.origin).toString());
                setCommandFeedback('已复制当前页面链接');
                trackAction('copy', { targetType: 'page' });
            } catch {
                setCommandFeedback('复制失败，请重试');
                trackAction('copy', { result: 'fail', targetType: 'page' });
            }
            return;
        }
        if ([
            'copy_current_object_link', 'copy_current_number', 'copy_current_title',
            'copy_current_reference', 'toggle_current_favorite', 'open_current_object',
        ].includes(command.id)) {
            await runCurrentObjectCommand(command.id);
            return;
        }
        if (command.id === 'create_requirement' || command.id === 'create_bug') {
            const item = quickCreateItems.find((candidate) => candidate.type === command.id);
            if (item) await runItem(item);
            return;
        }
        applyCommandPreset(command.id);
    };

    const runCommandTarget = async (rawItem: CommandPaletteItem) => {
        if (!selectedCommand) return;
        const item = await resolveFavoriteItem(rawItem);
        if (selectedCommand.id === 'toggle_favorite') {
            await toggleFavorite(item);
            return;
        }
        if (selectedCommand.id === 'open_target' || selectedCommand.id === 'open_target_new_tab') {
            await runItem(item, selectedCommand.id === 'open_target_new_tab');
            return;
        }
        const path = buildCommandTargetPath(item, currentSpaceId);
        let value = '';
        let success = '';
        if (selectedCommand.id === 'copy_link' && path) {
            value = new URL(path, window.location.origin).toString();
            success = `已复制 ${item.number || item.title} 的链接`;
        } else if (selectedCommand.id === 'copy_number' && item.number) {
            value = item.number;
            success = `已复制 ${item.number}`;
        } else if (selectedCommand.id === 'copy_title') {
            value = item.title;
            success = `已复制 ${item.title}`;
        } else if (selectedCommand.id === 'copy_reference' && item.number) {
            value = `${item.number} ${item.title}`;
            success = `已复制 ${item.number} 和标题`;
        }
        if (!value) {
            setCommandFeedback('该对象不支持此命令');
            return;
        }
        try {
            await copyToClipboard(value);
            setCommandFeedback(success);
            trackAction('copy', { targetType: item.type, withKeyword: Boolean(normalizedQuery) });
        } catch {
            setCommandFeedback('复制失败，请重试');
            trackAction('copy', { result: 'fail', targetType: item.type, withKeyword: Boolean(normalizedQuery) });
        }
    };

    const runCommandSpace = (space: CommandPaletteSpace) => {
        if (space.id === currentSpaceId) {
            setCommandFeedback(`当前已在 ${space.name}`);
            return;
        }
        (onSwitchSpace ?? onSelectSpace)(space.id);
        saveSelectedProjectSpaceId(space.id);
        trackAction('switch_space', { targetType: 'space' });
        close();
    };

    const handleKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
        if (event.nativeEvent.isComposing) return;
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            setNavigationMethod('keyboard');
        }
        if (commandMode) {
            const options = selectedCommand?.step === 'target'
                ? commandTargetItems
                : selectedCommand?.step === 'space'
                    ? commandSpaceOptions
                    : commandOptions;
            if (event.key === 'Backspace' && !query) {
                event.preventDefault();
                backCommandMode();
                return;
            }
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                setActiveIndex((index) => options.length
                    ? (index + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length
                    : 0);
                return;
            }
            if (event.key === 'Enter' && options[activeIndex]) {
                event.preventDefault();
                if (selectedCommand?.step === 'target') void runCommandTarget(options[activeIndex] as CommandPaletteItem);
                else if (selectedCommand?.step === 'space') runCommandSpace(options[activeIndex] as CommandPaletteSpace);
                else void runUnifiedSlashOption(options[activeIndex] as UnifiedSlashOption & { disabledReason?: string });
            }
            return;
        }
        if (event.key === 'Escape' && openFilter) {
            event.preventDefault();
            setOpenFilter(null);
            return;
        }
        if (openFilter === 'status' || openFilter === 'priority') {
            const options = openFilter === 'status' ? STATUS_OPTIONS[scope!] : PRIORITY_OPTIONS[scope!];
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                setFilterIndex((index) => (index + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length);
                return;
            }
            if (event.key === ' ') {
                event.preventDefault();
                const option = options[filterIndex];
                if (option) toggleValue(openFilter, option.value);
                return;
            }
            if (event.key === 'Enter') {
                event.preventDefault();
                setOpenFilter(null);
                return;
            }
        }
        if (event.key === 'Backspace' && scope && !query && !openFilter) {
            event.preventDefault();
            removeLastConstraint();
            return;
        }
        if (event.key === 'ArrowDown') {
            event.preventDefault();
            const count = homeFavoriteOptionCount + visibleItems.length + (showViewAll ? 1 : 0);
            setActiveIndex((index) => count ? (index + 1) % count : 0);
        } else if (event.key === 'ArrowUp') {
            event.preventDefault();
            const count = homeFavoriteOptionCount + visibleItems.length + (showViewAll ? 1 : 0);
            setActiveIndex((index) => count ? (index - 1 + count) % count : 0);
        } else if (event.key === 'Enter' && homeMode && activeIndex < homeFavoriteOptionCount) {
            event.preventDefault();
            void runItem(homeFavorites[activeIndex], event.metaKey);
        } else if (event.key === 'Enter' && visibleItems[activeIndex - homeFavoriteOptionCount]) {
            event.preventDefault();
            void runItem(visibleItems[activeIndex - homeFavoriteOptionCount], event.metaKey);
        } else if (event.key === 'Enter' && showViewAll && activeIndex === homeFavoriteOptionCount + visibleItems.length) {
            event.preventDefault();
            runViewAll();
        }
    };

    const sectionStarts = normalizedQuery && !scope ? plainGrouped.sections : !normalizedQuery && !scope ? new Map<string, string>([
        [quickCreateItems[0]?.key, '快速操作'],
        [homeRecents[0]?.key, '最近访问'],
        [homeCommon[0]?.key, '常用导航'],
    ].filter(([key]) => Boolean(key)) as Array<[string, string]>) : new Map<string, string>();

    const unavailable = searchResultIsCurrent ? searchQuery.data?.unavailableSources ?? [] : [];
    const statusCounts = useMemo(() => new Map((searchQuery.data?.facets?.statuses ?? []).map((option) => [option.value, option.count])), [searchQuery.data?.facets?.statuses]);
    const priorityCounts = useMemo(() => new Map((searchQuery.data?.facets?.priorities ?? []).map((option) => [option.value, option.count])), [searchQuery.data?.facets?.priorities]);
    const personOptions = useMemo(() => {
        const options: Array<{ id: string; name: string }> = userId ? [{ id: userId, name: '我' }] : [];
        (usersQuery.data?.list ?? []).forEach((user) => {
            const id = user.userId || user.id;
            if (!id || options.some((option) => option.id === id)) return;
            options.push({ id, name: user.username });
        });
        return options;
    }, [userId, usersQuery.data?.list]);
    const activeFilterCount = statuses.length + priorities.length + (person ? 1 : 0);
    function toggleValue(kind: 'status' | 'priority', value: string) {
        const setter = kind === 'status' ? setStatuses : setPriorities;
        setter((current) => current.includes(value) ? current.filter((item) => item !== value) : [...current, value]);
    }
    const handleFilterKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
        if (openFilter !== 'status' && openFilter !== 'priority') return;
        const options = openFilter === 'status' ? STATUS_OPTIONS[scope!] : PRIORITY_OPTIONS[scope!];
        if (event.key === 'Escape' || event.key === 'Enter') {
            event.preventDefault();
            setOpenFilter(null);
        } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            event.preventDefault();
            setFilterIndex((index) => (index + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length);
        } else if (event.key === ' ') {
            event.preventDefault();
            const option = options[filterIndex];
            if (option) toggleValue(openFilter, option.value);
        }
    };
    const focusScopeOption = (index: number) => {
        requestAnimationFrame(() => scopeOptionRefs.current[index]?.focus());
    };
    const openScopeSwitcher = () => {
        if (openFilter === 'scope') {
            setOpenFilter(null);
            requestAnimationFrame(() => inputRef.current?.focus());
            return;
        }
        const index = Math.max(SLASH_SCOPE_OPTIONS.findIndex((option) => option.scope === scope), 0);
        setFilterIndex(index);
        setOpenFilter('scope');
        focusScopeOption(index);
    };
    const handleScopeTriggerKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>) => {
        if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
        event.preventDefault();
        const current = Math.max(SLASH_SCOPE_OPTIONS.findIndex((option) => option.scope === scope), 0);
        const next = (current + (event.key === 'ArrowDown' ? 1 : -1) + SLASH_SCOPE_OPTIONS.length) % SLASH_SCOPE_OPTIONS.length;
        setFilterIndex(next);
        setOpenFilter('scope');
        focusScopeOption(next);
    };
    const handleScopeOptionKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>, index: number) => {
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            setOpenFilter(null);
            requestAnimationFrame(() => inputRef.current?.focus());
            return;
        }
        if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            selectScope(SLASH_SCOPE_OPTIONS[index].scope);
            return;
        }
        if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
        event.preventDefault();
        const next = (index + (event.key === 'ArrowDown' ? 1 : -1) + SLASH_SCOPE_OPTIONS.length) % SLASH_SCOPE_OPTIONS.length;
        setFilterIndex(next);
        focusScopeOption(next);
    };
    const selectPersonOption = (option: { id: string; name: string }) => {
        setPerson(option);
        setOpenFilter(null);
        requestAnimationFrame(() => inputRef.current?.focus());
    };
    const handlePersonSearchKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            setOpenFilter(null);
            requestAnimationFrame(() => personTriggerRef.current?.focus());
            return;
        }
        if (event.key === 'ArrowDown' && personOptions.length > 0) {
            event.preventDefault();
            personOptionRefs.current[0]?.focus();
        }
    };
    const handlePersonOptionKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>, index: number) => {
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            setOpenFilter(null);
            requestAnimationFrame(() => personTriggerRef.current?.focus());
            return;
        }
        if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            selectPersonOption(personOptions[index]);
            return;
        }
        if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
        event.preventDefault();
        const next = (index + (event.key === 'ArrowDown' ? 1 : -1) + personOptions.length) % personOptions.length;
        personOptionRefs.current[next]?.focus();
    };
    const commandInputLabel = !commandMode
        ? '全局搜索'
        : selectedCommand?.step === 'target'
            ? '操作目标搜索'
            : selectedCommand?.step === 'space'
                ? '空间搜索'
                : '操作搜索';
    const commandPlaceholder = !commandMode
        ? scope ? `搜索${SCOPE_LABELS[scope]}名称或编号…` : '快速搜索，并支持 / 唤起快捷操作'
        : selectedCommand?.step === 'target'
            ? '搜索对象名称或编号…'
            : selectedCommand?.step === 'space'
                ? '搜索空间名称…'
                : '搜索范围或操作…';
    const activeOptionCount = commandMode
        ? selectedCommand?.step === 'target'
            ? commandTargetItems.length
            : selectedCommand?.step === 'space'
                ? commandSpaceOptions.length
                : commandOptions.length
        : homeFavoriteOptionCount + visibleItems.length + (showViewAll ? 1 : 0);
    const activeOptionId = activeOptionCount > 0
        ? commandMode
            ? `command-mode-option-${activeIndex}`
            : homeMode && activeIndex < homeFavoriteOptionCount
                ? `command-home-favorite-option-${activeIndex}`
                : `command-palette-option-${activeIndex}`
        : undefined;
    useEffect(() => {
        if (!activeOptionId) return;
        const frame = window.requestAnimationFrame(() => {
            document.getElementById(activeOptionId)?.scrollIntoView?.({ block: 'nearest' });
        });
        return () => window.cancelAnimationFrame(frame);
    }, [activeOptionId, debouncedQuery, scope, selectedCommand?.id]);

    const scopedInitialLoading = !commandMode && Boolean(scope) && (
        searchQuery.isFetching || searchQuery.isPlaceholderData || debouncedQuery !== normalizedQuery
    ) && visibleItems.length === 0;
    const commandTargetInitialLoading = commandTargetStep && (
        searchQuery.isFetching || searchQuery.isPlaceholderData || debouncedQuery !== normalizedQuery
    ) && commandTargetItems.length === 0;
    const scopedSearchFailed = Boolean(scope)
        && searchQuery.isError
        && debouncedQuery === normalizedQuery
        && visibleItems.length === 0;
    const commandTargetSearchFailed = commandTargetStep
        && searchQuery.isError
        && debouncedQuery === normalizedQuery
        && commandTargetItems.length === 0;
    const handlePanelKeyDownCapture = (event: React.KeyboardEvent<HTMLDivElement>) => {
        if (event.key !== 'Escape') return;
        event.preventDefault();
        event.stopPropagation();
        if (openFilter) {
            setOpenFilter(null);
            requestAnimationFrame(() => inputRef.current?.focus());
        } else {
            close();
        }
    };
    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <Dialog.Content
                withHeader={false}
                withCloseButton={false}
                zIndex={APP_OVERLAY_Z_INDEX.commandPalette}
                closeOnEscape={false}
                closeOnClickOutside
                styles={{
                    overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                    content: {
                        width: 640,
                        maxWidth: 'calc(100vw - 32px)',
                        flex: '0 1 640px',
                        border: '1px solid var(--color-line-border-subtle,var(--app-border))',
                        borderRadius: 8,
                        padding: 0,
                        overflow: 'hidden',
                        background: 'var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))',
                        boxShadow: '0 4px 14px var(--app-shadow-pop)',
                    },
                    body: { padding: 0 },
                }}
            >
            <div
                data-command-palette-panel
                onKeyDownCapture={handlePanelKeyDownCapture}
                className="flex h-[min(620px,80vh)] min-h-[min(400px,80vh)] flex-col bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))]"
            >
                <div className="relative flex min-h-[52px] shrink-0 items-center gap-2 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-4">
                    {commandMode
                        ? <SquareTerminal size={16} strokeWidth={1.8} aria-hidden="true" className="shrink-0 text-[var(--color-text-text-secondary,var(--app-text-muted))]" />
                        : <Search size={16} strokeWidth={1.8} aria-hidden="true" className="shrink-0 text-[var(--color-text-text-secondary,var(--app-text-muted))]" />}
                    {commandMode && (
                        <span className="inline-flex h-7 shrink-0 items-center overflow-hidden rounded-md bg-[var(--color-bg-tertiary,var(--app-surface-alt))] text-[12px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="pl-2 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">/</span>
                            <span className="px-1.5">操作</span>
                            <button type="button" aria-label="退出操作菜单" onClick={exitCommandMode} className="flex size-7 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[var(--app-text-muted)] hover:text-[var(--app-text)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px]"><X size={12} /></button>
                        </span>
                    )}
                    {commandMode && selectedCommand && (
                        <span className="inline-flex h-7 max-w-[180px] shrink-0 items-center overflow-hidden rounded-md bg-[var(--color-bg-tertiary,var(--app-surface-alt))] text-[12px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="truncate pl-2">{selectedCommand.title}</span>
                            <button type="button" aria-label={`返回操作列表，取消${selectedCommand.title}`} onClick={backCommandMode} className="flex size-7 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[var(--app-text-muted)] hover:text-[var(--app-text)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px]"><X size={12} /></button>
                        </span>
                    )}
                    {!commandMode && scope && (
                        <CommandPaletteScopeSelector
                            scope={scope}
                            open={openFilter === 'scope'}
                            activeIndex={filterIndex}
                            triggerRef={scopeTriggerRef}
                            optionRefs={scopeOptionRefs}
                            onToggle={openScopeSwitcher}
                            onTriggerKeyDown={handleScopeTriggerKeyDown}
                            onOptionKeyDown={handleScopeOptionKeyDown}
                            onSelect={selectScope}
                            onClear={clearScope}
                        />
                    )}
                    <input
                        ref={inputRef}
                        value={query}
                        onChange={(event) => { setCommandFeedback(''); setQuery(event.target.value); }}
                        onKeyDown={handleKeyDown}
                        placeholder={commandPlaceholder}
                        aria-label={commandInputLabel}
                        role="combobox"
                        aria-autocomplete="list"
                        aria-controls="command-palette-results"
                        aria-expanded
                        aria-activedescendant={activeOptionId}
                        className="h-full min-w-0 flex-1 border-0 bg-transparent p-0 text-[14px] font-normal text-[var(--color-text-text-primary,var(--app-text))] outline-none placeholder:text-[var(--color-text-text-tertiary,var(--app-text-muted))] focus-visible:ring-0"
                    />
                    {searchQuery.isFetching && (!commandMode || commandTargetStep) && !scopedInitialLoading && !commandTargetInitialLoading && <ConcentricRing size={16} aria-hidden="true" className="text-[var(--app-text-muted)]" />}
                    <kbd className="rounded-1 border-0 bg-[var(--color-bg-tertiary,var(--app-surface-alt))] px-1.5 py-1 text-[10px] font-medium leading-none text-[var(--color-text-text-secondary,var(--app-text-muted))]">ESC</kbd>
                </div>

                {!commandMode && !normalizedQuery && !scope && (
                    <CommandPaletteFavorites
                        items={homeFavorites}
                        activeIndex={activeIndex}
                        pendingFavoriteKey={pendingFavoriteKey}
                        onActivate={(item) => void runItem(item)}
                        onRemove={(item) => void toggleFavorite(item)}
                        onPoint={(index) => { setNavigationMethod('pointer'); setActiveIndex(index); }}
                    />
                )}

                {!commandMode && supportsStructuredFilters && (
                    <CommandPaletteStructuredFilters
                        scope={scope!}
                        statuses={statuses}
                        priorities={priorities}
                        person={person}
                        openFilter={openFilter}
                        filterIndex={filterIndex}
                        activeFilterCount={activeFilterCount}
                        statusCounts={statusCounts}
                        priorityCounts={priorityCounts}
                        hasFacets={Boolean(searchQuery.data?.facets)}
                        searchFetching={searchQuery.isFetching}
                        personQuery={personQuery}
                        personOptions={personOptions}
                        personLoading={usersQuery.isFetching}
                        personTriggerRef={personTriggerRef}
                        personOptionRefs={personOptionRefs}
                        onKeyDown={handleFilterKeyDown}
                        onTogglePopover={(kind) => { setFilterIndex(0); setOpenFilter(openFilter === kind ? null : kind); }}
                        onPointOption={setFilterIndex}
                        onToggleValue={toggleValue}
                        onTogglePerson={() => setOpenFilter(openFilter === 'person' ? null : 'person')}
                        onClear={() => { setStatuses([]); setPriorities([]); setPerson(null); }}
                        onPersonQueryChange={setPersonQuery}
                        onPersonSearchKeyDown={handlePersonSearchKeyDown}
                        onPersonOptionKeyDown={handlePersonOptionKeyDown}
                        onSelectPerson={selectPersonOption}
                    />
                )}
                {!commandMode && undoState && scope && (
                    <div className="flex h-7 shrink-0 items-center justify-between bg-[var(--color-bg-tertiary,var(--app-surface-alt))] px-4 text-[11px] text-[var(--app-text-muted)]">
                        <span>已切换为仅搜索{SCOPE_LABELS[scope]}，原筛选已清除</span>
                        <button type="button" onClick={() => { setScope(undoState.scope); setQuery(undoState.keyword); setStatuses(undoState.statuses); setPriorities(undoState.priorities); setPerson(undoState.personId ? { id: undoState.personId, name: undoState.personName || undoState.personId } : null); setUndoState(null); }} className="cursor-pointer border-0 bg-transparent text-[11px] text-[var(--color-function-brand)]">撤销</button>
                    </div>
                )}

                <div
                    role="status"
                    aria-label="操作反馈"
                    className={commandFeedback ? 'mx-4 mt-2 shrink-0 rounded-md bg-[var(--color-bg-tertiary,var(--app-surface-alt))] px-3 py-2 text-[12px] text-[var(--app-text)]' : 'sr-only'}
                >
                    {commandFeedback}
                </div>

                <div id="command-palette-results" className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-2" role="listbox" aria-label={commandMode ? '操作菜单结果' : '命令结果'}>
                    {commandMode ? (
                        <CommandPaletteCommandMenu
                            selectedCommand={selectedCommand}
                            targetLoading={commandTargetInitialLoading}
                            targetFailed={commandTargetSearchFailed}
                            targetItems={commandTargetItems}
                            spaces={commandSpaceOptions}
                            options={commandOptions}
                            sectionStarts={commandSectionStarts}
                            activeIndex={activeIndex}
                            currentSpaceId={currentSpaceId}
                            query={normalizedQuery}
                            pendingFavoriteKey={pendingFavoriteKey}
                            isFavorite={(item) => favoriteByKey.has(item.key)}
                            onRetry={() => void searchQuery.refetch()}
                            onPoint={(index) => { setNavigationMethod('pointer'); setActiveIndex(index); }}
                            onRunTarget={(item) => void runCommandTarget(item)}
                            onToggleFavorite={(item) => void toggleFavorite(item)}
                            onRunSpace={runCommandSpace}
                            onRunOption={(option) => void runUnifiedSlashOption(option)}
                        />
                    ) : scopedInitialLoading ? (
                        <CommandResultSkeletonRows />
                    ) : scopedSearchFailed ? (
                        <div role="alert" className="flex min-h-[240px] flex-col items-center justify-center gap-2 text-center">
                            <Search size={24} strokeWidth={1.5} aria-hidden="true" className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]" />
                            <div className="text-[13px] font-medium text-[var(--app-text)]">{SCOPE_LABELS[scope!]}搜索暂不可用</div>
                            <div className="text-[12px] text-[var(--app-text-muted)]">请稍后重试，当前筛选条件会保留</div>
                            <button type="button" onClick={() => void searchQuery.refetch()} className="cursor-pointer rounded-md border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-transparent px-3 py-1.5 text-[12px] text-[var(--app-text)]">重试</button>
                        </div>
                    ) : visibleItems.length === 0 && !searchQuery.isFetching ? (
                        <div className="flex min-h-[240px] flex-col items-center justify-center gap-2 text-center">
                            <EmptyState className="py-0" label={currentSpaceId ? '暂无相关结果' : '请先选择空间'} />
                            <div className="text-[12px] text-[var(--app-text-muted)]">{currentSpaceId ? (scope && activeFilterCount ? '当前条件下没有结果，不会自动放宽筛选' : '试试当前空间内的名称、编号或页面关键词') : '选择空间后可搜索其中的需求、任务、BUG、项目和视图'}</div>
                            {scope && activeFilterCount > 0 && <div className="mt-1 flex gap-2"><button type="button" onClick={removeLastConstraint} className="cursor-pointer rounded-md border border-solid border-[var(--app-border)] bg-transparent px-2 py-1 text-[11px] text-[var(--app-text)]">移除最后一个条件</button><button type="button" onClick={() => { setStatuses([]); setPriorities([]); setPerson(null); }} className="cursor-pointer rounded-md border border-solid border-[var(--app-border)] bg-transparent px-2 py-1 text-[11px] text-[var(--app-text)]">清除全部</button></div>}
                        </div>
                    ) : visibleItems.map((item, index) => {
                        const optionIndex = homeFavoriteOptionCount + index;
                        const favorite = favoriteByKey.has(item.key);
                        const section = sectionStarts.get(item.key);
                        return (
                            <div key={`${item.key}:${index}`}>
                                {section && <div className={`flex items-center justify-between px-2 pb-1 text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))] ${!normalizedQuery && !scope && homeFavorites.length > 0 && index === 0 ? 'pt-0' : 'pt-3'}`}><span>{section}</span>{!scope && ['requirement', 'task', 'bug', 'project'].includes(item.type) && <button type="button" onClick={() => selectScope(item.type as CommandSearchScope)} className="cursor-pointer border-0 bg-transparent text-[11px] font-normal text-[var(--app-text-muted)] hover:text-[var(--app-text)]">仅搜索此类型</button>}</div>}
                                <CommandResultRow
                                    id={`command-palette-option-${optionIndex}`}
                                    item={item}
                                    active={optionIndex === activeIndex}
                                    favorite={favorite}
                                    favoritePending={pendingFavoriteKey === item.key}
                                    query={normalizedQuery}
                                    showOpenHint={optionIndex === activeIndex && navigationMethod === 'keyboard' && !item.disabledReason}
                                    onMouseEnter={() => { setNavigationMethod('pointer'); setActiveIndex(optionIndex); }}
                                    onActivate={() => void runItem(item)}
                                    onToggleFavorite={() => void toggleFavorite(item)}
                                />
                            </div>
                        );
                    })}
                    {!commandMode && !scope && Boolean(normalizedQuery) && searchHasMore && (
                        <div role="status" className="mx-3 my-1 rounded-md bg-[var(--color-bg-tertiary,var(--app-surface-alt))] px-3 py-2 text-[11px] text-[var(--app-text-muted)]">
                            还有更多相关结果，继续输入可缩小范围
                        </div>
                    )}
                    {showViewAll && (
                        <button id={`command-palette-option-${homeFavoriteOptionCount + visibleItems.length}`} type="button" role="option" aria-selected={activeIndex === homeFavoriteOptionCount + visibleItems.length} onMouseEnter={() => setActiveIndex(homeFavoriteOptionCount + visibleItems.length)} onClick={runViewAll} className={`mt-1 flex h-10 w-full cursor-pointer items-center justify-between rounded-lg border-0 px-3 text-[12px] font-medium text-[var(--app-text)] ${activeIndex === homeFavoriteOptionCount + visibleItems.length ? 'bg-[var(--color-bg-tertiary,var(--app-surface-alt))]' : 'bg-transparent hover:bg-[var(--color-bg-tertiary,var(--app-surface-alt))]'}`}>
                            <span>查看更多{SCOPE_LABELS[scope!]}</span><span className="text-[var(--app-text-muted)]">在完整列表中继续</span>
                        </button>
                    )}
                    {(!commandMode || commandTargetStep) && unavailable.length > 0 && (
                        <div className="mx-3 my-2 rounded-lg bg-[var(--color-bg-tertiary,var(--app-surface-alt))] px-3 py-2 text-[11px] text-[var(--app-text-muted)]">
                            部分来源暂不可用：{unavailable.map((source) => SOURCE_LABELS[source] ?? source).join('、')}
                        </div>
                    )}
                    {(!commandMode || commandTargetStep) && searchQuery.isError && debouncedQuery === normalizedQuery && !scopedSearchFailed && !commandTargetSearchFailed && (
                        <div className="mx-3 my-2 flex items-center justify-between px-1 py-1 text-[11px] text-[var(--app-text-muted)]"><span>{scope ? `${SCOPE_LABELS[scope]}搜索暂不可用` : '部分远程结果暂不可用，本地导航仍可使用'}</span><button type="button" onClick={() => void searchQuery.refetch()} className="cursor-pointer border-0 bg-transparent text-[11px] text-[var(--app-text-muted)] underline">重试</button></div>
                    )}
                </div>

                <div data-command-palette-footer className="flex h-9 shrink-0 items-center justify-between border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-4 text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    <span>{commandMode && selectedCommand ? `正在执行：${selectedCommand.title}` : currentSpaceName ? `当前空间：${currentSpaceName}` : '请先选择空间后创建'}</span>
                    <span className="flex items-center gap-3">
                        <span>↑↓ 选择</span>
                        <span>↵ {commandMode && !selectedCommand ? '继续' : '执行'}</span>
                        {!commandMode && <span>/ 快捷操作</span>}
                        <span>{commandMode ? '⌫ 返回' : '⌘K 唤起'}</span>
                    </span>
                </div>
            </div>
            </Dialog.Content>
        </Dialog>
    );
}

export function CommandPaletteSearchButton({ collapsed, onClick }: { collapsed: boolean; onClick: () => void }) {
    return (
        <Tooltip label="搜索 (⌘K)">
            <button type="button" aria-label="搜索" onClick={onClick} className={`sidebar-search-button ${collapsed ? 'sidebar-collapsed-trigger' : ''}`}>
                <IconSearch size={collapsed ? 16 : 14} stroke={1.7} aria-hidden="true" />
            </button>
        </Tooltip>
    );
}
