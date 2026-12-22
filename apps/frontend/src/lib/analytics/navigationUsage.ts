import { createContext, useContext, useEffect, useRef } from 'react';
import { trackUsage, usageId } from './usage';

export type Target = { type: string; id: string };
type Intent = { target: Target; source: string; id: string; at: number; link: boolean };
export type NoticeTarget = Target & { view_id: string; kind: string; arrival_id: string; nodeRequirement?: string };
export const NoticeDestination = createContext<NoticeTarget | null>(null);
export const DetailVisible = createContext<((type: string, id: string) => void) | undefined>(undefined);
const lifetime = 30 * 60_000;
const storageKey = 'codrive.analytics.link';
let started = false;
let intent: Intent | undefined;
let pageIntent: { path: string; source: string } | undefined;

/** Route templates and their reporting modules share one definition. */
export const dynamicPageModules: Readonly<Record<string, string>> = {
    '/project-space/requirements/:id/work-items/:workItemId': 'task',
    '/board/:id/work-items/:workItemId': 'task',
    '/project-space/requirements/:id/:no?': 'requirement',
    '/board/:id': 'requirement',
    '/project-space/projects/:id': 'project',
    '/project-space/feedbacks/:id': 'feedback',
    '/project-space/bugs/:id/detail': 'bug',
    '/project-space/bugs/:id': 'bug',
    '/topics/:topicId': 'topics',
    '/project-space/resource-calendar/:viewId': 'resource-calendar',
    '/project-space/view-management/:viewId': 'view-management',
    '/workflows/:workflowId': 'workflows',
};

function targetOf(url: URL): Target | undefined {
    const p = url.searchParams;
    const match = url.pathname.match(/^\/(?:project-space\/requirements|board)\/([^/]+)\/work-items\/([^/]+)/);
    if (match) return { type: 'task', id: match[2] };
    for (const [type, keys] of Object.entries({
        task: ['workItemId', 'workItem'], mission: ['independentTask'], feedback: ['feedbackId'], bug: ['bugId', 'bug', 'previewBugId'],
        requirement: ['requirementId', 'requirement', 'previewRequirementId'], project: ['projectId', 'project', 'previewProjectId'],
    })) {
        for (const key of keys) { const id = p.get(key); if (id) return { type, id }; }
    }
    const detail = url.pathname.match(/^\/(board|project-space\/(requirements|projects|bugs|feedbacks))\/([^/]+)/);
    if (!detail || detail[3] === 'create') return;
    const types: Record<string, string> = { requirements: 'requirement', projects: 'project', bugs: 'bug', feedbacks: 'feedback' };
    return { type: types[detail[2]] ?? 'requirement', id: detail[3] };
}
export function sourcedUrl(path: string, source: 'share' | 'search') {
    const url = new URL(path, window.location.origin);
    url.searchParams.set('cd_entry', source);
    return path.startsWith('/') ? url.pathname + url.search + url.hash : url.toString();
}
export function markNavigation(path: string, source: string) {
    const url = new URL(path, window.location.origin);
    const target = targetOf(url);
    pageIntent = target ? undefined : { path: url.pathname, source };
    if (target) markDetail(target, source);
}
export function markDetail(target: Target, source: string) {
    intent = { target, source, id: usageId(), at: Date.now(), link: false };
}
export function beginDocumentArrival() {
    if (started) return;
    started = true;
    const url = new URL(window.location.href);
    const nav = performance.getEntriesByType?.('navigation')[0] as PerformanceNavigationTiming | undefined;
    if (nav?.type === 'reload' || nav?.type === 'back_forward') return;
    const target = targetOf(url);
    if (!target) {
        if (url.searchParams.get('cd_entry') === 'search') pageIntent = { path: url.pathname, source: 'search' };
        return;
    }
    try {
        const saved = JSON.parse(sessionStorage.getItem(storageKey) ?? 'null') as Intent | null;
        if (saved?.target.type === target.type && saved.target.id === target.id && Date.now() - saved.at < lifetime) {
            intent = saved;
            return;
        }
    } catch { /* Storage may be unavailable. */ }
    const marker = url.searchParams.get('cd_entry');
    const source = marker === 'search' || marker === 'share' ? marker : 'deep_link';
    intent = { target, source, id: usageId(), at: Date.now(), link: source !== 'search' };
    if (intent.link) {
        trackUsage('link_open', { attempt_id: intent.id, target_module: target.type, nav_source: source });
        try { sessionStorage.setItem(storageKey, JSON.stringify(intent)); } catch { /* Login correlation is optional. */ }
    }
}
/** Keep a pending arrival only while its target is open, including a link's login round trip. */
export function cancelAbandonedArrival() {
    if (!intent || (intent.link && window.location.pathname === '/login')) return;
    const target = targetOf(new URL(window.location.href));
    if (target?.type === intent.target.type && target.id === intent.target.id) return;
    if (intent.link) {
        try { sessionStorage.removeItem(storageKey); } catch { /* Optional login correlation. */ }
    }
    intent = undefined;
}
export function pageArrival(path: string, template: string) {
    const source = pageIntent?.path === path ? pageIntent.source : 'direct';
    pageIntent = undefined;
    const target = targetOf(new URL(window.location.href));
    const paired = intent && target && intent.target.type === target.type && intent.target.id === target.id;
    const module = template === '/' ? 'workbench' : dynamicPageModules[template] ?? template.split('/').pop() ?? 'other';
    return { arrival_id: paired ? intent!.id : usageId(), target_module: target?.type ?? module,
        nav_source: paired ? intent!.source : source, arrival_kind: target ? 'detail_container' : 'page' };
}
function failureResult(error: unknown) {
    const e = error as { status?: number; httpStatus?: number; apiCode?: string; response?: { status?: number } };
    const status = e?.status ?? e?.httpStatus ?? e?.response?.status;
    return status === 403 || e?.apiCode === 'PERMISSION_DENIED' ? 'forbidden' : status === 404 ? 'not_found' : 'fail';
}
/** Resolve only the expected object after the detail query has settled. */
export function useDetailArrival(type: string, id: string | null | undefined, ready: boolean, error?: unknown) {
    const notice = useContext(NoticeDestination);
    const onVisible = useContext(DetailVisible);
    const previous = useRef('');
    useEffect(() => {
        if (!id) { previous.current = ''; return; }
        if (!ready && !error) return;
        const message = notice && ((notice.type === type && notice.id === id) || (type === 'requirement' && notice.nodeRequirement === id)) ? notice : undefined;
        const expected = intent?.target.type === type && intent.target.id === id && Date.now() - intent.at < lifetime ? intent : undefined;
        const result = ready ? 'success' : failureResult(error);
        const key = [type, id, result, message?.arrival_id].join(':');
        if (key === previous.current) return;
        previous.current = key;
        const dims = { arrival_id: message?.arrival_id ?? expected?.id ?? usageId(), target_module: message?.type ?? type,
            nav_source: message ? 'message' : expected?.source ?? 'direct', result };
        if (message) trackUsage('notice_target_result', { ...dims, view_id: message.view_id, kind: message.kind });
        if (expected) {
            if (expected.link) {
                trackUsage('link_result', { ...dims, attempt_id: expected.id });
                try { sessionStorage.removeItem(storageKey); } catch { /* Optional persistence. */ }
            }
            intent = undefined;
        }
        trackUsage('module_arrival', dims);
        if (ready && !message) onVisible?.(type, id);
    }, [type, id, ready, error, notice, onVisible]);
}
