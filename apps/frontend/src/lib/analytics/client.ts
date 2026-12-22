import { workbenchStructuredParams } from './events/workbench';
/** 默认仅接收校验后的标量；工作台结构字段在事件级单独校验。 */
export type AnalyticsParams = Record<string, unknown>;
type Collector = (...args: unknown[]) => void;
export interface AnalyticsContext {
    user_id: string;
    user_key: string;
    is_login: 'Y' | 'N';
    locale: string;
    terminal: 'web' | 'desktop';
    page_path: string;
    page_name: string;
    space_id?: string;
}
/** 公共身份与页面由应用维护；space_id 允许按操作对象覆盖。 */
const protectedKeys = new Set([
    'product', 'environment', 'user_id', 'user_key', 'is_login', 'locale', 'terminal', 'page_path', 'page_name',
]);
export function sanitizeParams(params: AnalyticsParams): AnalyticsParams {
    return Object.fromEntries(Object.entries(params).filter(([key, value]) =>
        !protectedKeys.has(key) && (
            typeof value === 'boolean' || (typeof value === 'number' && Number.isFinite(value))
            || (typeof value === 'string' && value.length <= 200 && !/[?@]|Bearer\s|:\/\//i.test(value))
        ),
    ));
}
export function createAnalyticsClient(options: {
    enabled: boolean;
    environment: string;
    collector: () => Collector | undefined;
    debug?: (event: string, params: AnalyticsParams) => void;
}) {
    let context: AnalyticsContext = {
        user_id: '', user_key: '', is_login: 'N', locale: 'zh-CN', terminal: 'web', page_path: '/', page_name: '/',
    };
    let initialized = false;
    let failed = false;
    const call = (...args: unknown[]) => {
        try { options.collector()?.(...args); } catch { /* 采集失败不能影响业务。 */ }
    };
    return {
        initialize() {
            if (initialized || !options.enabled) return;
            initialized = true;
            call('init', {
                app_id: 10000001, channel: 'cn', channel_domain: 'https://snssdk.gatedata.org',
                autotrack: false, disable_auto_pv: true, disable_route_report: true,
                enable_stay_duration: false, log: false, timeout: 10000, reportTime: 250,
            });
            call('config', { user_unique_id: context.user_key });
            call('start');
        },
        setContext(next: Partial<AnalyticsContext>) {
            const previousUser = context.user_key;
            context = { ...context, ...next };
            if (initialized && !failed && previousUser !== context.user_key) {
                call('config', { user_unique_id: context.user_key });
            }
        },
        fail() { failed = true; },
        track(event: string, params: AnalyticsParams = {}) {
            if (!/^codrive_[a-z0-9_]+$/.test(event)) return;
            const payload = { ...context, ...sanitizeParams(params), ...workbenchStructuredParams(event, params), product: 'codrive', environment: options.environment };
            try { options.debug?.(event, payload); } catch { /* 调试输出同样不能影响业务。 */ }
            if (initialized && !failed && options.enabled) {
                // One filter action can produce several field events. Let the SDK group them in one request.
                if (event.startsWith('codrive_query_')) call(event, payload);
                else call('beconEvent', event, payload);
            }
        },
    };
}

/** 只提取稳定错误码，禁止上传服务端错误正文。 */
export function analyticsErrorCode(error: unknown): string {
    const code = (error as { apiCode?: unknown } | null)?.apiCode;
    return typeof code === 'string' && /^[A-Z0-9_]{1,80}$/.test(code) ? code : 'REQUEST_FAILED';
}
