/// <reference types="vite/client" />

/** 构建时刻（UTC+8），由 vite.config.ts 在构建时注入 */
declare const __APP_BUILD_TIME_CST__: string;
/** Jenkins/Nimbus 构建号，本地开发为空串 */
declare const __APP_BUILD_NUMBER__: string;
/** 构建目标环境（test / pre / production），本地开发为 vite mode */
declare const __APP_BUILD_ENV__: string;

interface ImportMetaEnv {
    readonly VITE_API_BASE_URL?: string;
    readonly VITE_APP_ENV?: string;
    readonly VITE_API_PROXY_TARGET?: string;
    readonly VITE_ASSET_BASE_URL?: string;
    readonly VITE_DESKTOP_RELEASE_ENV?: string;
    /** 本地工具面板走查 mock：假装本地代理已连通并装好工具 */
    readonly VITE_LOCAL_TOOLS_MOCK?: string;
    /** 为 false 时关闭 Agent 入口（悬浮球 / Overlay / 引导） */
    readonly VITE_CODRIVE_AGENT_ENABLED?: string;
    /** 为 false 时关闭 L1 上新引导气泡 */
    readonly VITE_CODRIVE_AGENT_ONBOARD_ENABLED?: string;
    /** Thinking 最长等待秒数；默认且最大为 120 秒 */
    readonly VITE_CODRIVE_AGENT_RUN_TIMEOUT_SECONDS?: string;
    /** 云枢应用管理列表地址；未配置时使用 Demo 默认入口。 */
    readonly VITE_NIMBUS_APPLICATIONS_URL?: string;
    /** Transflow 创建翻译单页面地址。 */
    readonly VITE_TRANSFLOW_CREATE_PAGE_URL?: string;
    /** Transflow 创建来源枚举，默认 10。 */
    readonly VITE_TRANSFLOW_SOURCE_CODE?: string;
}

interface ImportMeta {
    readonly env: ImportMetaEnv;
}
