import { createContext, lazy, Suspense, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { NotificationPageSkeleton } from './NotificationSkeleton';
import { useDrawerResize } from '@/ui/useDrawerResize';
import './notificationWindow.css';
import { notificationIdentity } from '@/api/notificationIdentity';
import type { NotificationGroup } from '@/api/notificationsApi';

type OpenRequest = { id: string; kind?: NotificationGroup['kind']; sequence: number };
function notificationURL(identity: Pick<OpenRequest, 'id' | 'kind'>) {
    const query = new URLSearchParams({ notificationId: identity.id });
    if (identity.kind) query.set('kind', identity.kind);
    return `/notifications?${query}`;
}

type Mode = 'page' | 'floating';
type WindowContext = { mode: Mode; open: boolean; requested?: OpenRequest; openNotification: (id: string, trigger?: HTMLElement) => void; show: (trigger?: HTMLElement) => void; close: () => void; toggle: () => void };
const Context = createContext<WindowContext | null>(null);
const Center = lazy(() => import('./NotificationCenter').then(module => ({ default: module.NotificationCenter })));
export function useNotificationWindow() { return useContext(Context); }

/** One center instance survives page/floating switches; the background route stays independent. */
export function NotificationWindowProvider({ children }: { children: ReactNode }) {
    const userId = useCurrentUserStore(s => s.user?.userId);
    const preferenceKey = `notifications:presentation:${userId ?? 'guest'}`;
    const [mode, setMode] = useState<Mode>(() => {
        try { return localStorage.getItem(preferenceKey) === 'floating' ? 'floating' : 'page'; } catch { return 'page'; }
    });
    const [open, setOpen] = useState(false);
    const [requested, setRequested] = useState<OpenRequest>();
    const location = useLocation();
    const navigate = useNavigate();
    const background = useRef({ pathname: '/', search: '', hash: '', state: null as unknown });
    const trigger = useRef<HTMLElement | null>(null);
    useLayoutEffect(() => {
        if (location.pathname !== '/notifications') background.current = { pathname: location.pathname, search: location.search, hash: location.hash, state: location.state };
    }, [location]);
    // BrowserRouter transitions commit navigation after the urgent local update.
    // Keep the floating instance alive until the page route has actually committed.
    useEffect(() => { if (location.pathname === '/notifications') setOpen(false); }, [location.pathname]);
    const close = () => {
        setOpen(false);
        requestAnimationFrame(() => {
            const entry = document.querySelector<HTMLElement>('.sidebar-notifications');
            (trigger.current?.isConnected ? trigger.current : entry)?.focus({ preventScroll: true });
        });
    };
    const toggle = () => {
        const next: Mode = location.pathname === '/notifications' ? 'floating' : 'page';
        setMode(next);
        try { localStorage.setItem(preferenceKey, next); } catch { /* Session preference still works. */ }
        if (next === 'floating') {
            setOpen(true);
            navigate(background.current, { replace: true, state: background.current.state });
        } else {
            navigate(requested ? notificationURL(requested) : '/notifications');
        }
    };
    const openNotification = (id: string, element?: HTMLElement) => {
        trigger.current = element ?? document.activeElement as HTMLElement;
        const identity = notificationIdentity(id);
        setRequested((old) => ({ ...identity, sequence: (old?.sequence ?? 0) + 1 }));
        if (mode === 'floating' && location.pathname !== '/notifications') setOpen(true);
        else navigate(notificationURL(identity));
    };
    return <Context.Provider value={{ mode, open, requested, openNotification, show: (element) => { trigger.current = element ?? document.activeElement as HTMLElement; setOpen(true); }, close, toggle }}>{children}</Context.Provider>;
}

export function NotificationWindowHost() {
    const window = useNotificationWindow()!;
    const location = useLocation();
    const page = location.pathname === '/notifications';
    const visible = page || window.open;
    const panel = useRef<HTMLDivElement>(null);
    const [detailOpen, setDetailOpen] = useState(false);
    const [detailCollapsed, setDetailCollapsed] = useState(false);
    const resize = useDrawerResize(detailCollapsed ? '408px' : '960px', { storageKey: detailCollapsed ? 'notification-center-list' : 'notification-center', minWidth: detailCollapsed ? 380 : 820, maxWidth: detailCollapsed ? 640 : 1180, rightInset: 20, targetRef: panel, resizeEdge: 'right', label: '调整消息中心宽度', disabled: page }, visible);
    useEffect(() => { if (visible && !page) panel.current?.focus({ preventScroll: true }); }, [visible, page]);
    useEffect(() => { if (!visible) setDetailOpen(false); }, [visible]);
    if (!visible) return null;
    return <div ref={panel} className={`notification-window ${page ? 'is-page' : 'is-floating'}`} data-resizing={resize.resizing || undefined}
        style={page ? undefined : { width: resize.width }}
        role={page ? 'region' : 'dialog'} aria-label={page ? '消息中心' : '消息中心悬浮窗'} aria-modal={page ? undefined : false} tabIndex={-1}
        onKeyDown={event => {
            if (!page && !detailOpen && event.key === 'Escape' && !event.defaultPrevented && event.currentTarget.contains(event.target as Node)) {
                event.preventDefault(); event.stopPropagation(); window.close();
            }
        }}>
        <Suspense fallback={<NotificationPageSkeleton />}>
            <Center openRequest={window.requested} detailCollapsed={detailCollapsed} onDetailCollapsedChange={setDetailCollapsed} presentation={page ? 'page' : 'floating'} onTogglePresentation={window.toggle} onClose={page ? undefined : window.close} onDetailOpenChange={setDetailOpen} />
        </Suspense>
        {!page && <div className="notification-window-resize">{resize.handle}</div>}
    </div>;
}
