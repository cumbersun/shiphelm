/**
 * 侧边栏菜单分组（空间管理 / 能力中心等）的折叠偏好（持久化）。
 *
 * 存的是「被折叠的分组 key 列表」而不是展开列表：新增分组时默认展开，
 * 不会因为旧存储里没有它就被误判为折叠。
 */
export const SIDEBAR_GROUP_COLLAPSE_PREF_KEY = 'aicp.sidebar.collapsed-groups';

export function readSidebarGroupCollapsePref(): Set<string> {
    try {
        const raw = window.localStorage.getItem(SIDEBAR_GROUP_COLLAPSE_PREF_KEY);
        if (!raw) return new Set();
        const parsed: unknown = JSON.parse(raw);
        if (!Array.isArray(parsed)) return new Set();
        return new Set(parsed.filter((key): key is string => typeof key === 'string'));
    } catch {
        // localStorage 不可用或历史数据格式损坏时按「全部展开」处理
        return new Set();
    }
}

export function saveSidebarGroupCollapsePref(collapsedGroups: Set<string>) {
    try {
        window.localStorage.setItem(
            SIDEBAR_GROUP_COLLAPSE_PREF_KEY,
            JSON.stringify([...collapsedGroups]),
        );
    } catch {
        // localStorage 不可用时忽略
    }
}
