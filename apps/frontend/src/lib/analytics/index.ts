import { createAnalyticsClient } from './client';
export { PAGE_EVENTS, REQUIREMENT_EVENTS, TASK_EVENTS, MCP_EVENTS, SKILL_EVENTS, COMMAND_PALETTE_EVENTS, WORKBENCH_EVENTS } from './events';
export { analyticsErrorCode } from './client';
export type { AnalyticsParams } from './client';

declare global {
    interface Window {
        collectEvent?: ((...args: unknown[]) => void) & { q?: unknown[][] };
        LogAnalyticsObject?: string;
    }
}
const env = import.meta.env;
const enabled = env.VITE_ANALYTICS_ENABLED !== 'false';
export const analytics = createAnalyticsClient({
    enabled,
    environment: env.VITE_ANALYTICS_ENV || (typeof __APP_BUILD_ENV__ === 'undefined' ? '' : __APP_BUILD_ENV__) || env.MODE,
    collector: () => window.collectEvent,
    debug: env.DEV ? (event, params) => console.debug('[埋点]', event, params) : undefined,
});
let started = false;
export function initializeAnalytics(): void {
    if (started) return;
    started = true;
    if (enabled) {
        if (!window.collectEvent) {
            const queue: unknown[][] = [];
            window.LogAnalyticsObject = 'collectEvent';
            window.collectEvent = Object.assign((...args: unknown[]) => {
                // 网络失败或脚本迟迟未加载时，限制内存中的待上报事件数。
                if (queue.length < 100) queue.push(args);
            }, { q: queue });
            const script = document.createElement('script');
            script.src = `${env.BASE_URL}javascript/collect-rangers-v5.2.8.js`;
            script.async = true;
            script.onerror = () => { analytics.fail(); queue.length = 0; };
            document.head.appendChild(script);
        }
        analytics.initialize();
    }
}
export const reportCollectRequest = analytics.track;
