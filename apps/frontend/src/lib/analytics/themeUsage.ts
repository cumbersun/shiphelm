import { trackUsage, usageId } from './usage';

type Theme = 'light' | 'dark';
const week = 7 * 24 * 3600_000;
const visit = usageId();

function previous(user: string) {
    try { return JSON.parse(localStorage.getItem('codrive.analytics.theme.' + user) || 'null') as
        { theme: Theme; from: Theme; at: number; visit: string; id: string; observed?: boolean } | null; }
    catch { return null; }
}
function store(user: string, value: object) {
    try { localStorage.setItem('codrive.analytics.theme.' + user, JSON.stringify(value)); } catch { /* Optional analytics. */ }
}
export function trackThemeChange(user: string, from: Theme, theme: Theme) {
    if (from === theme || !user) return;
    const last = previous(user);
    const now = Date.now();
    const id = usageId();
    trackUsage('theme_change', { from_theme: from, to_theme: theme, change_id: id,
        reversed_change_id: last && last.theme === from && last.from === theme && now - last.at <= 300_000 ? last.id : undefined });
    store(user, { from, theme, at: now, visit, id });
}
export function themeVisit(user: string, theme: Theme) {
    const last = user && previous(user);
    if (!last || last.visit === visit || last.observed || Date.now() - last.at > week) return {};
    store(user, { ...last, observed: true });
    return { previous_change_id: last.id, theme_retained: last.theme === theme };
}
