import { beginDocumentArrival, cancelAbandonedArrival, dynamicPageModules, pageArrival } from './navigationUsage';
import { themeVisit } from './themeUsage';
import { useAnalyticsSpaceId } from './spaceContext';
import { COLLECTED_AGENT_EVENTS } from './events';
import { useEffect, useLayoutEffect, useRef } from 'react';
import { useLocation, matchPath } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { analytics, PAGE_EVENTS, initializeAnalytics } from './index';
import type { AnalyticsParams } from './client';

const detailRoutes = Object.keys(dynamicPageModules);

/** 采用路由模板，既可聚合页面，也避免上传原始查询参数和未知路径。 */
export function getAnalyticsPage(pathname: string): string {
    const detail = detailRoutes.find((route) => matchPath(route, pathname));
    if (detail) return detail;
    const pages = ['/', '/login', '/ball', '/launcher', '/create', '/resource-pool', '/workbench', '/board', '/requirements/create', '/agent-mcp',
        '/notifications', '/skills', '/knowledge-bases', '/topics', '/creative/topics', '/creative/topics-statistics',
        '/metrics', '/release-dashboard', '/webhooks', '/agent-management', '/workflows',
        '/project-space/projects', '/project-space/tasks', '/project-space/requirements',
        '/project-space/requirements-v2', '/project-space/view-management',
        '/project-space/feedbacks', '/project-space/bugs', '/project-space/resource-calendar', '/project-space/sprints',
        '/project-space/space-management', '/admin/spaces', '/admin/role-management', '/admin/resource-pool'];
    return pages.includes(pathname) ? pathname : '/other';
}
export function AnalyticsRuntime({ theme = 'light' }: { theme?: 'light' | 'dark' } = {}) {
    const location = useLocation();
    const userId = useCurrentUserStore((state) => state.user?.userId ?? '');
    const userKey = useCurrentUserStore((state) => state.user?.user_key ?? '');
    const loading = useCurrentUserStore((state) => state.loading);
    const { i18n } = useTranslation();
    const page = getAnalyticsPage(location.pathname);
    const selectedSpaceId = useAnalyticsSpaceId();
    const rawSpaceId = selectedSpaceId ?? (new URLSearchParams(location.search).get('spaceId') ?? '');
    const spaceId = /^[\w-]{1,80}$/.test(rawSpaceId) ? rawSpaceId : '';
    // 上下文在子组件被动 effect 上报前就绪，身份变化不重复上报页面访问。
    useLayoutEffect(() => {
        analytics.setContext({ user_id: userId, user_key: userId ? userKey : '', is_login: userId ? 'Y' : 'N',
            locale: i18n.resolvedLanguage || i18n.language, terminal: window.aicpDesktop?.isDesktop ? 'desktop' : 'web',
            page_path: page, page_name: page, space_id: spaceId });
        initializeAnalytics();
        beginDocumentArrival();
    }, [userId, userKey, i18n.resolvedLanguage, i18n.language, page, spaceId]);
    useLayoutEffect(cancelAbandonedArrival, [location.pathname, location.search]);
    const lastView = useRef('');
    useEffect(() => {
        if (loading || (userId && !['/login', '/ball', '/launcher'].includes(location.pathname) && selectedSpaceId === null)) return;
        const view = `${location.pathname}:${spaceId}`;
        if (lastView.current === view) return;
        lastView.current = view;
        analytics.track(PAGE_EVENTS.VIEW, { effective_theme: theme, ...themeVisit(userId, theme), ...pageArrival(location.pathname, page) });
    }, [location.key, location.pathname, spaceId, loading, selectedSpaceId, userId, theme]);
    useEffect(() => {
        const previous = window.__CODRIVE_AGENT_ANALYTICS__;
        const bridge: NonNullable<Window['__CODRIVE_AGENT_ANALYTICS__']> = (event, props) => {
            if (COLLECTED_AGENT_EVENTS.has(event)) analytics.track(`codrive_${event}`, props);
            else if (!previous && import.meta.env.DEV) console.debug(`[codrive-agent:telemetry] ${event}`, props);
            try { previous?.(event, props); } catch { /* 兼容已有调试接收方。 */ }
        };
        window.__CODRIVE_AGENT_ANALYTICS__ = bridge;
        return () => { if (window.__CODRIVE_AGENT_ANALYTICS__ === bridge) window.__CODRIVE_AGENT_ANALYTICS__ = previous; };
    }, []);
    return null;
}

/** 对同一展示实例去重；关闭后再次打开、切换对象会重新记录。 */
export function useAnalyticsView(event: string, id: string | undefined, params: AnalyticsParams = {}) {
    const lastId = useRef<string>();
    useEffect(() => {
        if (id && lastId.current !== id) analytics.track(event, { ...params, object_id: id });
        lastId.current = id;
    }, [event, id]);
}
