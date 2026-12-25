/** 外部云枢入口默认留空；仅通过 VITE_NIMBUS_APPLICATIONS_URL 显式注入，不在源码硬编码企业域名。 */
export const DEFAULT_NIMBUS_APPLICATIONS_URL = '';

export function resolveNimbusApplicationsUrl(configured?: string): string {
    const candidate = configured?.trim() || DEFAULT_NIMBUS_APPLICATIONS_URL;
    try {
        const parsed = new URL(candidate);
        if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') {
            return '';
        }
        return parsed.toString();
    } catch {
        return '';
    }
}

export function openNimbusApplicationsList(
    openWindow: typeof window.open = window.open,
    configured?: string,
): boolean {
    const url = resolveNimbusApplicationsUrl(configured);
    if (!url) {
        return false;
    }
    openWindow(url, '_blank', 'noopener,noreferrer');
    return true;
}
