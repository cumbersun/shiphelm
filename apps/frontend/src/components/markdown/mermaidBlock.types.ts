/** MermaidBlock 视图模式：图表 或 源码。 */
export type MermaidViewMode = 'diagram' | 'code';

export type MermaidRenderStatus = 'loading' | 'success' | 'error';

export interface MermaidRenderState {
    status: MermaidRenderStatus;
    svg: string | null;
    error: string | null;
}

/**
 * Mermaid 主题标识。项目暗色模式的判定口径是
 * `document.documentElement.dataset.theme === 'dark'`（与 MarkdownCodeBlock 一致）。
 */
export type MermaidTheme = 'default' | 'dark';

/** CodeBlock 分发判断的语言标识。 */
export const MERMAID_LANGUAGE = 'mermaid';

/** 单次渲染超时上限（ms），防止畸形图表把主线程卡死。 */
export const MERMAID_RENDER_TIMEOUT_MS = 10_000;
