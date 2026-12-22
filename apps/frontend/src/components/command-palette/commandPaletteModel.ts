import type { CommandTargetType, GlobalSearchResult, NavigationFavorite } from '@/api/globalNavigationApi';

export type CommandItemKind = 'action' | 'target';
export type CommandSearchScope = 'requirement' | 'task' | 'bug' | 'project' | 'query_view' | 'resource_calendar_view';

export interface ScopedSearchState {
    scope: CommandSearchScope;
    keyword: string;
    statuses: string[];
    priorities: string[];
    personId?: string;
    personName?: string;
}

export interface SlashScopeResolution {
    scope: CommandSearchScope;
    keyword: string;
    command: string;
}

export interface CommandPaletteItem {
    key: string;
    kind: CommandItemKind;
    type: CommandTargetType | 'create_requirement' | 'create_bug';
    title: string;
    subtitle?: string;
    aliases?: string[];
    targetId?: string;
    pageKey?: string;
    spaceId?: string;
    spaceName?: string;
    projectId?: string;
    projectName?: string;
    requirementId?: string;
    requirementName?: string;
    cardId?: string;
    entity?: string;
    number?: string;
    status?: string;
    statusLabel?: string;
    priority?: string;
    priorityLabel?: string;
    personId?: string;
    personName?: string;
    updatedAt?: number;
    disabledReason?: string;
    score: number;
}

export interface CommandPageDefinition {
    key: string;
    title: string;
    aliases?: string[];
    spaceAware?: boolean;
}

export const QUICK_CREATE_ITEMS: CommandPaletteItem[] = [
    {
        key: 'action:create-requirement',
        kind: 'action',
        type: 'create_requirement',
        title: '新建需求',
        subtitle: '在当前空间创建需求',
        aliases: ['创建需求', '需求', 'requirement'],
        score: 1_200,
    },
    {
        key: 'action:create-bug',
        kind: 'action',
        type: 'create_bug',
        title: '新建 BUG',
        subtitle: '在当前空间创建 BUG',
        aliases: ['创建bug', '新增bug', '缺陷', 'bug'],
        score: 1_200,
    },
];

export function commandItemKey(type: string, targetId?: string, pageKey?: string, spaceId?: string) {
    return [type, targetId ?? '', pageKey ?? '', spaceId ?? ''].join(':');
}

export function pageToCommandItem(page: CommandPageDefinition, currentSpaceId?: string): CommandPaletteItem {
    return {
        key: commandItemKey('page', undefined, page.key, page.spaceAware ? currentSpaceId : undefined),
        kind: 'target',
        type: 'page',
        title: page.title,
        aliases: page.aliases,
        pageKey: page.key,
        spaceId: page.spaceAware ? currentSpaceId : undefined,
        score: 300,
    };
}

export function searchResultToCommandItem(item: GlobalSearchResult): CommandPaletteItem {
    return {
        key: commandItemKey(item.type, item.targetId, undefined, item.spaceId),
        kind: 'target',
        type: item.type,
        title: item.title,
        subtitle: item.subtitle,
        targetId: item.targetId,
        spaceId: item.spaceId,
        spaceName: item.spaceName,
        projectId: item.projectId,
        projectName: item.projectName,
        requirementId: item.requirementId,
        requirementName: item.requirementName,
        cardId: item.cardId,
        entity: item.entity,
        number: item.number,
        status: item.status,
        statusLabel: item.statusLabel,
        priority: item.priority,
        priorityLabel: item.priorityLabel,
        personId: item.personId,
        personName: item.personName,
        updatedAt: item.updatedAt,
        score: item.score,
    };
}

export function favoriteToCommandItem(item: NavigationFavorite): CommandPaletteItem {
    return {
        key: commandItemKey(item.targetType, item.targetId, item.pageKey, item.spaceId),
        kind: 'target',
        type: item.targetType,
        title: item.title,
        targetId: item.targetId,
        pageKey: item.pageKey,
        spaceId: item.spaceId,
        spaceName: item.spaceName,
        projectId: item.projectId,
        projectName: item.projectName,
        requirementId: item.requirementId,
        requirementName: item.requirementName,
        cardId: item.cardId,
        entity: item.entity,
        number: item.number,
        score: 650,
    };
}

export function matchesCommandItem(item: CommandPaletteItem, rawQuery: string) {
    const query = rawQuery.trim().toLocaleLowerCase();
    if (!query) return true;
    return [item.title, item.subtitle, item.number, item.targetId, item.requirementName, item.projectName, item.spaceName, ...(item.aliases ?? [])]
        .some((value) => value?.toLocaleLowerCase().includes(query));
}

export function commandItemSecondaryContext(item: CommandPaletteItem) {
    return item.requirementName || item.projectName || item.subtitle;
}

export function mergeCommandTargets(...groups: CommandPaletteItem[][]) {
    const targets = new Map<string, CommandPaletteItem>();
    groups.flat().forEach((item) => targets.set(item.key, item));
    return [...targets.values()];
}

export function buildCommandPaletteHomeContent(
    favorites: CommandPaletteItem[],
    quickActions: CommandPaletteItem[],
    recents: CommandPaletteItem[],
    common: CommandPaletteItem[],
) {
    return {
        pinnedFavorites: favorites.slice(0, 6),
        listItems: [...quickActions, ...recents, ...common],
    };
}

function isSpaceScopedPage(pageKey?: string) {
    return pageKey?.startsWith('/project-space/') === true || pageKey === '/admin/role-management';
}

export function filterCommandItemsForSpace(items: CommandPaletteItem[], currentSpaceId?: string) {
    return items.filter((item) => {
        if (item.kind === 'action') return true;
        if (item.type === 'space') return false;
        if (item.type === 'page') {
            if (!isSpaceScopedPage(item.pageKey)) return true;
        }
        return Boolean(currentSpaceId) && item.spaceId === currentSpaceId;
    });
}

export function rankCommandItems(
    items: CommandPaletteItem[],
    query: string,
    favoriteKeys: Set<string>,
    recentKeys: Set<string>,
    limit = 20,
) {
    const normalized = query.trim().toLocaleLowerCase();
    return items
        .filter((item) => matchesCommandItem(item, normalized))
        .map((item) => {
            let score = item.score;
            if (item.kind === 'action') score += 300;
            if (item.targetId?.toLocaleLowerCase() === normalized || item.number?.toLocaleLowerCase() === normalized) score += 1_000;
            if (item.title.toLocaleLowerCase() === normalized) score += 800;
            else if (item.title.toLocaleLowerCase().startsWith(normalized)) score += 400;
            if (favoriteKeys.has(item.key)) score += 180;
            if (recentKeys.has(item.key)) score += 40;
            return { ...item, score };
        })
        .sort((a, b) => b.score - a.score || a.title.localeCompare(b.title, 'zh-CN'))
        .slice(0, limit);
}

export function buildCommandTargetPath(item: CommandPaletteItem, currentSpaceId?: string) {
    const spaceId = item.spaceId || currentSpaceId;
    const withSpace = (path: string) => {
        if (!spaceId) return path;
        const separator = path.includes('?') ? '&' : '?';
        return `${path}${separator}spaceId=${encodeURIComponent(spaceId)}`;
    };
    switch (item.type) {
        case 'page':
            if (!item.pageKey) return null;
            return isSpaceScopedPage(item.pageKey) ? withSpace(item.pageKey) : item.pageKey;
        case 'space':
            return item.targetId ? `/project-space/projects?spaceId=${encodeURIComponent(item.targetId)}` : null;
        case 'project':
            return item.targetId ? withSpace(`/project-space/projects/${encodeURIComponent(item.targetId)}`) : null;
        case 'requirement':
            return item.targetId ? withSpace(`/project-space/requirements/${encodeURIComponent(item.targetId)}`) : null;
        case 'task': {
            if (!item.requirementId || !item.cardId) return null;
            const params = new URLSearchParams({ cardId: item.cardId });
            if (spaceId) params.set('spaceId', spaceId);
            return `/board/${encodeURIComponent(item.requirementId)}?${params.toString()}`;
        }
        case 'bug':
            return item.targetId ? withSpace(`/project-space/bugs/${encodeURIComponent(item.targetId)}`) : null;
        case 'query_view':
            return item.targetId ? withSpace(`/project-space/view-management/${encodeURIComponent(item.targetId)}`) : null;
        case 'resource_calendar_view':
            return item.targetId ? withSpace(`/project-space/resource-calendar/${encodeURIComponent(item.targetId)}`) : null;
        default:
            return null;
    }
}

export function buildQuickCreatePath(
    type: 'create_requirement' | 'create_bug',
    currentSpaceId?: string,
) {
    if (!currentSpaceId) return null;
    const params = new URLSearchParams({ spaceId: currentSpaceId, create: '1' });
    return type === 'create_requirement'
        ? `/project-space/requirements-v2?${params.toString()}`
        : `/project-space/bugs?${params.toString()}`;
}

const SLASH_SCOPE_ALIASES: Record<string, CommandSearchScope> = {
    '/需求': 'requirement',
    '/requirement': 'requirement',
    '/req': 'requirement',
    '/任务': 'task',
    '/task': 'task',
    '/bug': 'bug',
    '/缺陷': 'bug',
    '/项目': 'project',
    '/project': 'project',
    '/视图': 'query_view',
    '/查询视图': 'query_view',
    '/view': 'query_view',
    '/资源日历': 'resource_calendar_view',
    '/日历': 'resource_calendar_view',
    '/calendar': 'resource_calendar_view',
};

export const SLASH_SCOPE_OPTIONS: Array<{ scope: CommandSearchScope; command: string; label: string; aliases: string[] }> = [
    { scope: 'requirement', command: '/需求', label: '需求', aliases: ['/需求', '/requirement', '/req'] },
    { scope: 'task', command: '/任务', label: '任务', aliases: ['/任务', '/task'] },
    { scope: 'bug', command: '/BUG', label: 'BUG', aliases: ['/bug', '/缺陷'] },
    { scope: 'project', command: '/项目', label: '项目', aliases: ['/项目', '/project'] },
    { scope: 'query_view', command: '/视图', label: '查询视图', aliases: ['/视图', '/查询视图', '/view'] },
    { scope: 'resource_calendar_view', command: '/资源日历', label: '资源日历', aliases: ['/资源日历', '/日历', '/calendar'] },
];

export function resolveSlashScope(rawValue: string): SlashScopeResolution | null {
    const leadingTrimmed = rawValue.trimStart();
    if (!leadingTrimmed.startsWith('/')) return null;
    const [rawCommand = '', ...keywordParts] = leadingTrimmed.split(/\s+/);
    const scope = SLASH_SCOPE_ALIASES[rawCommand.toLocaleLowerCase()];
    if (!scope) return null;
    return { scope, keyword: keywordParts.join(' ').trim(), command: rawCommand };
}

export function buildScopedSearchPath(state: ScopedSearchState, currentSpaceId?: string) {
    if (!currentSpaceId) return null;
    const params = new URLSearchParams({ spaceId: currentSpaceId });
    if (state.scope === 'task') params.set('workItemType', 'task');
    if (state.keyword.trim()) params.set(state.scope === 'bug' ? 'q' : 'keyword', state.keyword.trim());
    if (state.statuses.length) params.set('status', state.statuses.join(','));
    if (state.priorities.length) {
        params.set(state.scope === 'bug' ? 'severity' : 'priority', state.priorities.join(','));
    }
    if (state.personId) {
        params.set(state.scope === 'requirement' ? 'participantUserId' : 'assigneeId', state.personId);
        if (state.personName) params.set('personName', state.personName);
    }
    params.set('source', 'cmdk');
    const path = state.scope === 'requirement'
        ? '/project-space/requirements-v2'
        : state.scope === 'bug'
            ? '/project-space/bugs'
            : state.scope === 'project'
                ? '/project-space/projects'
                : state.scope === 'query_view'
                    ? '/project-space/view-management'
                    : state.scope === 'resource_calendar_view'
                        ? '/project-space/resource-calendar'
                        : '/';
    return `${path}?${params.toString()}`;
}

const RECENT_LIMIT = 20;

export function readCommandRecents(userId?: string | null): CommandPaletteItem[] {
    if (!userId) return [];
    try {
        const parsed = JSON.parse(localStorage.getItem(`aicp:command-recents:${userId}`) ?? '[]');
        return Array.isArray(parsed) ? parsed.slice(0, RECENT_LIMIT) : [];
    } catch {
        return [];
    }
}

export function writeCommandRecent(userId: string | undefined | null, item: CommandPaletteItem) {
    if (!userId || item.kind !== 'target') return;
    const next = [item, ...readCommandRecents(userId).filter((recent) => recent.key !== item.key)].slice(0, RECENT_LIMIT);
    try {
        localStorage.setItem(`aicp:command-recents:${userId}`, JSON.stringify(next));
    } catch {
        // Private browsing or a full storage quota should not block navigation.
    }
}
