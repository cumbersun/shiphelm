/** 所有标题入口共用；本机预览优先标为本地，其他地址使用构建环境。 */
export function formatDocumentTitle(title: string, environment: string, hostname: string): string {
    const local = hostname === 'localhost'
        || hostname.endsWith('.localhost')
        || /^127(?:\.\d{1,3}){3}$/.test(hostname)
        || hostname === '[::1]'
        || hostname === '::1';
    const env = local ? 'local' : environment.trim().toLowerCase();
    const prefix = env === 'local' || env === 'development'
        ? '【本地】'
        : env === 'test'
            ? '【测试】'
            : env === 'pre'
                ? '【预发】'
                : '';
    return `${prefix}${title}`;
}

export function setDocumentTitle(title: string): void {
    document.title = formatDocumentTitle(
        title,
        typeof __APP_BUILD_ENV__ === 'undefined' ? '' : __APP_BUILD_ENV__,
        window.location.hostname,
    );
}

/** 注入 head 末尾，在应用模块加载前设置初始标题，规则与页面切换一致。 */
export function createDocumentTitleScript(environment: string): string {
    return `document.title = (${formatDocumentTitle.toString()})(document.title, ${JSON.stringify(environment).replace(/</g, '\\u003c')}, window.location.hostname);`;
}
