/** 与项目空间侧边栏 Select 共用，工作台等页面读取同一 spaceId */
export const SELECTED_PROJECT_SPACE_ID_KEY = 'aicp.project-space.selected-space-id';

export function readSelectedProjectSpaceId(): string {
    try {
        return window.localStorage.getItem(SELECTED_PROJECT_SPACE_ID_KEY) ?? '';
    } catch {
        return '';
    }
}

export function saveSelectedProjectSpaceId(spaceId: string) {
    try {
        if (spaceId) {
            window.localStorage.setItem(SELECTED_PROJECT_SPACE_ID_KEY, spaceId);
        } else {
            window.localStorage.removeItem(SELECTED_PROJECT_SPACE_ID_KEY);
        }
    } catch {
        // localStorage 不可用时忽略；URL 仍可携带 spaceId
    }
}
