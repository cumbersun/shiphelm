import type { ReactNode } from 'react';

export interface RichTextEditorHandle {
    /** 等待媒体上传后读取内容；markdown 模式返回 Markdown。 */
    getHtmlAfterUploads: () => Promise<string>;
}

export interface RichTextEditorProps {
    value?: string;
    /** 读写格式：html（默认，需求描述等）或 markdown（.md 文档）；markdown 模式隐藏 Markdown 无法表达的颜色、对齐、视频等能力。 */
    format?: 'html' | 'markdown';
    disabled?: boolean;
    onChange?: (value: string) => void;
    /** 当前文档可见文字的字符数，忽略空白和媒体。 */
    onCharacterCountChange?: (count: number) => void;
    onBlur?: () => void;
    onCancel?: () => void;
    projectId?: string | null;
    imageUpload?: (file: File) => Promise<{ url: string }>;
    placeholder?: string;
    minHeight?: number;
    /** true / 'end' 聚焦到末尾，'start' 聚焦到开头（长文档在弹窗中编辑时光标在可视区内）。 */
    autoFocus?: boolean | 'start' | 'end';
    /** 自动聚焦时把光标放在该视口坐标处（通常是预览态的点击位置）；取不到位置时放到末尾。 */
    focusAt?: { x: number; y: number };
    showToolbar?: boolean;
    /** seamless：无边框、无固定工具栏，排版与只读预览完全一致，格式操作走 / 命令和选中浮动条（参考 Linear）。 */
    variant?: 'boxed' | 'seamless';
    enableImagePreview?: boolean;
    /** 页面级状态（保存中、保存失败等），与编辑器自身提示一起显示在工具栏右侧（无框模式在内容区右上角）。 */
    status?: ReactNode;
}
