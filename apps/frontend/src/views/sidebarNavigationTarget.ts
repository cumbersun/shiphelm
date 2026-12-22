const SPACE_AWARE_SIDEBAR_ROUTES = new Set([
    '/creative/topics',
    '/creative/topics-statistics',
    '/test-cases',
]);

export function buildSidebarNavigationTarget(key: string, spaceId: string): string {
    const carriesSpace = key.startsWith('/project-space') || SPACE_AWARE_SIDEBAR_ROUTES.has(key);
    if (!carriesSpace || !spaceId) return key;
    return `${key}?spaceId=${encodeURIComponent(spaceId)}`;
}

/**
 * 侧栏切换空间后的跳转地址；当前页与空间无关时返回 null（不跳转）。
 * 实体详情页（如需求、BUG 详情）的数据属于原空间，详情页会把 URL 自愈回所属空间，
 * 因此回到新空间下对应菜单的列表页，而不是只替换 spaceId。
 */
export function buildSpaceSwitchTarget(currentPath: string, menuKey: string | undefined, spaceId: string): string | null {
    if (currentPath.startsWith('/project-space')) {
        const listPath = menuKey?.startsWith('/project-space') ? menuKey : currentPath;
        return buildSidebarNavigationTarget(listPath, spaceId);
    }
    if (currentPath === '/admin/role-management' || SPACE_AWARE_SIDEBAR_ROUTES.has(currentPath)) {
        return `${currentPath}?spaceId=${encodeURIComponent(spaceId)}`;
    }
    return null;
}
