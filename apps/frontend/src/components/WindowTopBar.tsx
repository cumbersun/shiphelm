import { appMessage } from '@/utils/appMessage';
import { LoadingOutlined, ReloadOutlined } from '@ant-design/icons';
import { Tooltip } from '@gate/gate-ui';
import { useEffect, useState, type CSSProperties } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { AssistantBallIcon } from './AssistantBallIcon';
import { HeaderServerStatus } from './HeaderServerStatus';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { isDesktopAssistantVisibleForCurrentClient } from '@/featureFlags/desktopAssistant';

// Full-width custom window chrome that replaces the native title bar in the desktop
// client (mirrors Orbit apps/web/components/shared/WindowTopBar.tsx). On macOS the
// native traffic lights are kept (via Electron trafficLightPosition) and fall into
// the reserved left safe area. Renders nothing in the browser.
const DRAG_STYLE = { WebkitAppRegion: 'drag' } as unknown as CSSProperties;
const NO_DRAG_STYLE = { WebkitAppRegion: 'no-drag' } as unknown as CSSProperties;

// macOS traffic lights ~52px wide + breathing room.
const TRAFFIC_LIGHT_SAFE_WIDTH = 78;

/** 桌面客户端自定义 titlebar 高度（px）。全屏覆盖层须避让这条栏，否则会盖住窗口控制按钮。 */
export const WINDOW_TOP_BAR_HEIGHT = 36;

/** 是否运行在桌面客户端（Electron）。浏览器端为 false，titlebar 不渲染、无需避让。 */
export function isDesktopClient(): boolean {
    return typeof window !== 'undefined' && Boolean(window.aicpDesktop?.isDesktop);
}

export function WindowTopBar() {
    const isDesktop = isDesktopClient();
    const isMac = navigator.platform.toLowerCase().includes('mac');
    const navigate = useNavigate();
    const location = useLocation();
    const initCurrentUser = useCurrentUserStore((s) => s.init);
    const desktopAssistantVisible = isDesktopAssistantVisibleForCurrentClient();
    const [floatingEnabled, setFloatingEnabled] = useState(false);
    const [refreshingAuth, setRefreshingAuth] = useState(false);

    useEffect(() => {
        if (!isDesktop || !desktopAssistantVisible) return;
        void window.aicpDesktop?.floating
            .getConfig()
            .then((cfg) => setFloatingEnabled(cfg?.enabled ?? false))
            .catch(() => {});
    }, [desktopAssistantVisible, isDesktop]);

    if (!isDesktop) return null;

    const handleRefreshAuth = async () => {
        if (refreshingAuth) return;
        setRefreshingAuth(true);
        try {
            await initCurrentUser(true);
            const { user, isUnauthorized, error } = useCurrentUserStore.getState();
            if (user) {
                return;
            }

            if (isUnauthorized) {
                const current = `${location.pathname}${location.search}${location.hash}`;
                const redirect = current.startsWith('/') && !current.startsWith('//') ? current : '/';
                navigate(`/login?redirect=${encodeURIComponent(redirect)}`, { replace: true });
                return;
            }

            appMessage.error(error || '登录状态刷新失败，请稍后重试');
        } finally {
            setRefreshingAuth(false);
        }
    };

    return (
        <header
            style={{
                ...DRAG_STYLE,
                display: 'flex',
                height: WINDOW_TOP_BAR_HEIGHT,
                flexShrink: 0,
                userSelect: 'none',
                alignItems: 'center',
                borderBottom: '1px solid var(--app-border)',
                background: 'var(--app-surface)',
                color: 'var(--app-text)',
            }}
        >
            {/* left: keep the traffic-light safe area and the remaining titlebar draggable */}
            <div style={{ display: 'flex', minWidth: 0, flex: 1, alignItems: 'center' }}>
                <span aria-hidden style={{ width: isMac ? TRAFFIC_LIGHT_SAFE_WIDTH : 12, flexShrink: 0 }} />
            </div>

            {/* right: service status + launcher toggle (no-drag so they stay clickable) */}
            <div style={{ ...NO_DRAG_STYLE, display: 'flex', alignItems: 'center', gap: 6, paddingRight: 10 }}>
                <Tooltip label="刷新">
                    <button
                        type="button"
                        aria-label="刷新"
                        title="刷新"
                        onClick={() => void handleRefreshAuth()}
                        disabled={refreshingAuth}
                        style={{
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            width: 24,
                            height: 24,
                            borderRadius: 6,
                            border: 0,
                            cursor: refreshingAuth ? 'wait' : 'pointer',
                            background: 'transparent',
                            color: 'var(--app-text-muted)',
                            fontSize: 14,
                            opacity: refreshingAuth ? 0.72 : 1,
                        }}
                        onMouseEnter={(e) => {
                            if (!refreshingAuth) e.currentTarget.style.background = 'var(--app-surface-alt)';
                        }}
                        onMouseLeave={(e) => {
                            e.currentTarget.style.background = 'transparent';
                        }}
                    >
                        {refreshingAuth ? <LoadingOutlined /> : <ReloadOutlined />}
                    </button>
                </Tooltip>
                <HeaderServerStatus />
                {desktopAssistantVisible && floatingEnabled && (
                    <button
                        type="button"
                        aria-label="唤起悬浮窗 (Cmd+Shift+K)"
                        title="唤起悬浮窗 (Cmd+Shift+K)"
                        onClick={() => window.aicpDesktop?.floating.toggle()}
                        style={{
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            width: 24,
                            height: 24,
                            borderRadius: 6,
                            border: 0,
                            cursor: 'pointer',
                            background: 'transparent',
                            color: 'var(--app-accent)',
                            fontSize: 14,
                        }}
                        onMouseEnter={(e) => (e.currentTarget.style.background = 'var(--app-surface-alt)')}
                        onMouseLeave={(e) => (e.currentTarget.style.background = 'transparent')}
                    >
                        <AssistantBallIcon size={16} />
                    </button>
                )}
            </div>
        </header>
    );
}
