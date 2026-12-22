/**
 * 一级侧边栏折叠偏好（持久化）。
 * 项目空间 / 管理中心等带二级侧栏的路由会临时强制折叠一级；离开后须还原到用户偏好。
 * 该偏好仅在「非自动折叠路由」下由用户手动切换时更新，刷新后仍保留。
 */
export const SIDEBAR_COLLAPSE_PREF_KEY = 'aicp.sidebar.collapsed-pref';

export function readSidebarCollapsePref(): boolean {
    try {
        const value = window.localStorage.getItem(SIDEBAR_COLLAPSE_PREF_KEY);
        // 未设置过时默认展开
        return value === null ? false : value === 'true';
    } catch {
        return false;
    }
}

export function saveSidebarCollapsePref(collapsed: boolean) {
    try {
        window.localStorage.setItem(SIDEBAR_COLLAPSE_PREF_KEY, String(collapsed));
    } catch {
        // localStorage 不可用时忽略
    }
}
