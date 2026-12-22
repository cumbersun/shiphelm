export type Theme = 'light' | 'dark';
export const THEME_STORAGE_KEY = 'aicp-theme-mode';
export const THEME_CHANGE_EVENT = 'codrive-console-theme-change';
export function currentTheme(): Theme {
    return document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light';
}
// The preference is shared with Codrive; CSS and rendering remain Console-owned.
export function storedTheme(): Theme {
    try { return localStorage.getItem(THEME_STORAGE_KEY) === 'dark' ? 'dark' : 'light'; }
    catch { return currentTheme(); }
}
export function applyTheme(theme: Theme, persist = true): void {
    document.documentElement.dataset.theme = theme;
    document.documentElement.classList.toggle('dark', theme === 'dark');
    document.documentElement.style.colorScheme = theme;
    try {
        if (persist) localStorage.setItem(THEME_STORAGE_KEY, theme);
    } catch {
        /* Storage may be unavailable; in-tab switching still works. */
    }
    window.dispatchEvent(new Event(THEME_CHANGE_EVENT));
}
