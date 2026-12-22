/** 桌面助手随 Bridge 退役，旧构建开关不再恢复入口。 */
export function isDesktopAssistantEntryEnabled(): boolean {
    // Retired with Bridge; old build flags must not restore its entry.
    return false;
}

export function isDesktopAssistantVisibleForCurrentClient(): boolean {
    if (typeof window === 'undefined') {
        return true;
    }
    if (window.aicpDesktop?.isDesktop !== true) {
        return true;
    }
    return isDesktopAssistantEntryEnabled();
}
