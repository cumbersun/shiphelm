/** Normalize same-origin paths before deciding between SPA and cross-app navigation. */
export function normalizeLoginRedirect(value: string, origin: string): string {
    if (!value.startsWith('/') || value.startsWith('//') || /[\\\u0000-\u0020]/.test(value)) return '/';
    try {
        const decoded = decodeURIComponent(value);
        if (decoded.startsWith('//') || /[\\\u0000-\u0020]/.test(decoded)) return '/';
        const url = new URL(value, origin);
        if (url.origin !== origin) return '/';
        if (url.pathname === '/login') return '/';
        return `${url.pathname}${url.search}${url.hash}`;
    } catch { return '/'; }
}
export function isConsoleRedirect(path: string): boolean {
    const pathname = path.split(/[?#]/)[0];
    return pathname === '/console' || pathname.startsWith('/console/');
}
export function completeLoginRedirect(path: string, navigate: (path: string, options: { replace: boolean }) => void): void {
    if (isConsoleRedirect(path)) window.location.replace(path);
    else navigate(path, { replace: true });
}
