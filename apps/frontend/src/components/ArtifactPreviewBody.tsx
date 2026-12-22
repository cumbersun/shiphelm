import type { Components } from 'react-markdown';
import {
    Component,
    isValidElement,
    type ErrorInfo,
    type ReactNode,
    useEffect,
    useMemo,
    useRef,
    useState,
} from 'react';
import { PhotoProvider, PhotoView } from 'react-photo-view';
import ReactMarkdown from 'react-markdown';
import '@/components/markdown/markdownTypography.css';
import remarkGfm from 'remark-gfm';
import rehypeRaw from 'rehype-raw';
import rehypeSanitize from 'rehype-sanitize';
import 'react-photo-view/dist/react-photo-view.css';
import {
    getArtifactPreviewKind,
    type ArtifactPreviewSource,
} from '@/utils/artifactMarkdown';
import { markdownSanitizeSchema } from '@/components/markdown/sanitizeSchema';
import { MermaidBlock } from '@/components/markdown/MermaidBlock';
import { MERMAID_LANGUAGE } from '@/components/markdown/mermaidBlock.types';
import { MarkdownCodeBlock } from '@/views/topics/MarkdownCodeBlock';

/**
 * Markdown 正文的 rehype 链。顺序不可换：先把原始 HTML 解析成 hast（rehype-raw），
 * 再统一净化（rehype-sanitize）。产物正文可能来自 MCP/Cursor 回传，不是完全可信输入。
 *
 * rehype-raw 会重建 hast，但实测 node.position 的 offset 完整保留，
 * 质量审查工作台基于 offset 的高亮定位不受影响。
 */
const MARKDOWN_REHYPE_PLUGINS = [rehypeRaw, [rehypeSanitize, markdownSanitizeSchema]] as const;

const HTML_PREVIEW_CSP = [
    "default-src 'none'",
    "script-src 'unsafe-inline'",
    "connect-src 'none'",
    "object-src 'none'",
    "frame-src 'none'",
    "worker-src 'none'",
    "manifest-src 'none'",
    "form-action 'none'",
    "base-uri 'none'",
    "img-src data: blob: https: http:",
    "media-src data: blob: https: http:",
    "font-src data: https: http:",
    "style-src 'unsafe-inline' https: http:",
].join('; ');

function previewChromeCss(stableScroll: boolean): string {
    return [
        'html,body{margin:0;min-height:100%;background:#fff;color:#111827;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;}',
        // 固定根滚动区的纵向占位，避免临界高度或响应式 HTML 因滚动条显隐反复改变宽度。
        stableScroll ? 'html{overflow-y:scroll!important;scrollbar-gutter:stable!important;}' : '',
        'body{box-sizing:border-box;padding:16px;}',
        'img,video,canvas,svg{max-width:100%;height:auto;}',
        'table{max-width:100%;border-collapse:collapse;}',
        'pre{white-space:pre-wrap;word-break:break-word;}',
        'a{color:#2563eb;}',
        // iframe 内是独立文档，全站那套 6px 细滚动条管不到，浏览器默认条明显更粗
        '*{scrollbar-width:thin;scrollbar-color:rgba(17,24,39,0.28) transparent;}',
        '::-webkit-scrollbar{width:6px;height:6px;}',
        '::-webkit-scrollbar-track{background:transparent;}',
        '::-webkit-scrollbar-thumb{background:rgba(17,24,39,0.28);border-radius:3px;}',
        '::-webkit-scrollbar-thumb:hover{background:rgba(17,24,39,0.45);}',
    ].join('');
}

function buildSandboxedHtmlDocument(body: string, stableScroll = false): string {
    const headInjection = [
        '<meta charset="utf-8">',
        `<meta http-equiv="Content-Security-Policy" content="${HTML_PREVIEW_CSP}">`,
        '<meta name="viewport" content="width=device-width, initial-scale=1">',
        '<base target="_blank">',
        `<style>${previewChromeCss(stableScroll)}</style>`,
    ].join('');

    if (/<head(?:\s|>)/i.test(body)) {
        return body.replace(/<head([^>]*)>/i, `<head$1>${headInjection}`);
    }
    if (/<html(?:\s|>)/i.test(body)) {
        return body.replace(/<html([^>]*)>/i, `<html$1><head>${headInjection}</head>`);
    }
    return `<!doctype html><html><head>${headInjection}</head><body>${body}</body></html>`;
}

function imageMimeTypeForArtifact(fileName: string, mimeType?: string) {
    const normalizedMimeType = (mimeType ?? '').trim().toLowerCase();
    if (normalizedMimeType.startsWith('image/')) return normalizedMimeType;

    const base = fileName.trim().split(/[/\\]/).pop() ?? '';
    if (/\.png$/i.test(base)) return 'image/png';
    if (/\.jpe?g$/i.test(base)) return 'image/jpeg';
    if (/\.gif$/i.test(base)) return 'image/gif';
    if (/\.webp$/i.test(base)) return 'image/webp';
    if (/\.bmp$/i.test(base)) return 'image/bmp';
    if (/\.svg$/i.test(base)) return 'image/svg+xml';
    if (/\.avif$/i.test(base)) return 'image/avif';
    if (/\.ico$/i.test(base)) return 'image/x-icon';
    return 'image/png';
}

function isLikelyBase64ImagePayload(value: string) {
    const compact = value.replace(/\s+/g, '');
    return compact.length > 32 && compact.length % 4 === 0 && /^[A-Za-z0-9+/]+={0,2}$/.test(compact);
}

function imagePreviewSrcForArtifact(body: string, fileName: string, mimeType?: string) {
    const trimmed = body.trim();
    if (!trimmed) return '';
    if (/^(data:image\/|blob:|https?:\/\/)/i.test(trimmed)) return trimmed;
    if (/^<svg[\s>]/i.test(trimmed)) {
        return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(trimmed)}`;
    }
    if (isLikelyBase64ImagePayload(trimmed)) {
        return `data:${imageMimeTypeForArtifact(fileName, mimeType)};base64,${trimmed.replace(/\s+/g, '')}`;
    }
    return '';
}

export interface ArtifactPreviewHighlightRange {
    start: number;
    end: number;
}

interface PositionedMarkdownNode {
    position?: {
        start?: { offset?: number };
        end?: { offset?: number };
    };
}

const MARKDOWN_HIGHLIGHT_CLASS = 'rounded-[4px] bg-[#fff8db] ring-1 ring-inset ring-[#f5cf69]';

function markdownNodeMatchesHighlight(node: unknown, range?: ArtifactPreviewHighlightRange): boolean {
    if (!range) return false;
    const positioned = node as PositionedMarkdownNode | undefined;
    const start = positioned?.position?.start?.offset;
    const end = positioned?.position?.end?.offset;
    return typeof start === 'number' && typeof end === 'number' && start < range.end && end > range.start;
}

function highlightedMarkdownProps(node: unknown, baseClassName: string, range?: ArtifactPreviewHighlightRange) {
    const highlighted = markdownNodeMatchesHighlight(node, range);
    return {
        className: `${baseClassName} ${highlighted ? MARKDOWN_HIGHLIGHT_CLASS : ''}`,
        'data-artifact-preview-highlight': highlighted ? 'active' : undefined,
    };
}

/** 从 `<pre>` 的子节点（那个 `<code>`）里读出围栏语言和原始代码文本。 */
function readFencedCode(children: ReactNode): { language: string; codeText: string } {
    const codeElement = isValidElement<{ className?: string; children?: ReactNode }>(children)
        ? children
        : undefined;
    if (!codeElement) return { language: '', codeText: '' };
    const language = /language-([\w-]+)/.exec(codeElement.props.className ?? '')?.[1] ?? '';
    const raw = codeElement.props.children;
    const codeText = typeof raw === 'string' ? raw : Array.isArray(raw) ? raw.filter((part) => typeof part === 'string').join('') : '';
    return { language, codeText };
}

function markdownComponents(highlightRange?: ArtifactPreviewHighlightRange): Components {
    return {
        h1: ({ children, node }) => (
            <h1 {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>{children}</h1>
        ),
        h2: ({ children, node }) => (
            <h2 {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>{children}</h2>
        ),
        h3: ({ children, node }) => (
            <h3 {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>{children}</h3>
        ),
        h4: ({ children, node }) => (
            <h4 {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>{children}</h4>
        ),
        h5: ({ children, node }) => (
            <h5 {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>{children}</h5>
        ),
        h6: ({ children, node }) => (
            <h6 {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>{children}</h6>
        ),
        strong: ({ children }) => <strong>{children}</strong>,
        del: ({ children }) => <del className="text-[var(--app-text-muted)] line-through">{children}</del>,
        p: ({ children, node }) => (
            <p {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>{children}</p>
        ),
        ul: ({ children }) => <ul className="list-disc break-words pl-5">{children}</ul>,
        ol: ({ children }) => <ol className="list-decimal break-words pl-5">{children}</ol>,
        li: ({ children, node }) => (
            <li {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>{children}</li>
        ),
        blockquote: ({ children, node }) => (
            <blockquote {...highlightedMarkdownProps(node, 'break-words', highlightRange)}>
                {children}
            </blockquote>
        ),
        a: ({ children, href }) => (
            <a
                href={href}
                target="_blank"
                rel="noopener noreferrer"
                className="break-all text-[var(--app-accent)] underline decoration-[var(--app-accent)] underline-offset-2 hover:opacity-90"
            >
                {children}
            </a>
        ),
        hr: () => <hr className="my-3 border-[var(--app-border)]" />,
        // 表格系一律透传 ...props：原始 HTML 表格靠 colSpan/rowSpan 做单元格合并，
        // 自定义组件不透传就会把这两个属性吃掉，合并单元格看着就是错位。
        table: ({ children, node: _node, ...props }) => (
            <div className="my-2 max-w-full overflow-hidden overflow-x-auto rounded-lg border border-solid border-[var(--color-border-subtle,var(--app-border))]">
                <table className="w-full min-w-[240px] border-collapse text-[13px]" {...props}>
                    {children}
                </table>
            </div>
        ),
        tr: ({ children, node, ...props }) => (
            <tr {...props} {...highlightedMarkdownProps(node, '', highlightRange)}>{children}</tr>
        ),
        thead: ({ children, node: _node, ...props }) => (
            <thead {...props}>{children}</thead>
        ),
        tbody: ({ children, node: _node, ...props }) => <tbody {...props}>{children}</tbody>,
        th: ({ children, node: _node, ...props }) => (
            <th
                className="h-[28px] border-t-0 border-r-0 border-b border-l border-solid border-[var(--color-border-subtle,var(--app-border))] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-2 py-0 text-left text-[12px] font-normal text-[var(--color-text-text-secondary,var(--app-text-secondary))] first:border-l-0"
                {...props}
            >
                {children}
            </th>
        ),
        td: ({ children, node: _node, ...props }) => (
            <td
                className="h-[40px] border-t-0 border-r-0 border-b border-l border-solid border-[var(--color-border-subtle,var(--app-border))] px-2 py-0 align-middle text-[13px] text-[var(--color-text-text-primary,var(--app-text))] first:border-l-0 [tr:last-child>&]:border-b-0"
                {...props}
            >
                {children}
            </td>
        ),
        // GFM 任务列表的复选框：只读预览，禁用但保留勾选态。
        // 外观由 markdownTypography.css 按 Figma 5121-453742 / 5121-453766 统一画，
        // 编辑态和预览态共用同一份样式，所以这里保留原生 input 不换组件。
        input: ({ node: _node, ...props }) =>
            props.type === 'checkbox' ? (
                <input {...props} disabled readOnly type="checkbox" />
            ) : (
                <input {...props} />
            ),
        code: ({ className, children, node: _node, ...props }) => {
            const inline = !className;
            if (inline) {
                return (
                    <code
                        className="break-all rounded bg-[var(--app-surface-alt)] px-1.5 font-mono text-[13px] text-[var(--app-accent)]"
                        {...props}
                    >
                        {children}
                    </code>
                );
            }
            return (
                <code className={`block font-mono text-[13px] leading-relaxed text-[var(--app-text-secondary)] ${className ?? ''}`} {...props}>
                    {children}
                </code>
            );
        },
        // pre 做代码块分发：mermaid → 流程图，svg → 沙箱 iframe，其余 → shiki 高亮 + 复制。
        pre: ({ children, node }) => {
            const { language, codeText } = readFencedCode(children);
            const highlightProps = highlightedMarkdownProps(node, 'mb-3 last:mb-0', highlightRange);

            if (language === MERMAID_LANGUAGE && codeText.trim()) {
                return (
                    <div {...highlightProps}>
                        <MermaidBlock code={codeText.replace(/\n$/, '')} />
                    </div>
                );
            }
            if (language === 'svg' && codeText.trim()) {
                return (
                    <div {...highlightProps}>
                        <iframe
                            title="SVG 预览"
                            sandbox=""
                            referrerPolicy="no-referrer"
                            srcDoc={buildSandboxedHtmlDocument(codeText)}
                            className="h-[min(50vh,420px)] min-h-[220px] w-full rounded border border-solid border-[var(--app-border)] bg-white"
                        />
                    </div>
                );
            }
            if (language) {
                return (
                    <div {...highlightProps}>
                        <MarkdownCodeBlock code={codeText} lang={language} className="!my-0" />
                    </div>
                );
            }
            return (
                <pre {...highlightedMarkdownProps(node, 'mb-3 overflow-x-auto rounded border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] p-3 last:mb-0 [&>code]:bg-transparent [&>code]:p-0', highlightRange)}>
                    {children}
                </pre>
            );
        },
        img: ({ src, alt }) => {
            if (!src) return null;
            return (
                <PhotoView src={src}>
                    <img
                        src={src}
                        alt={alt ?? ''}
                        className="mb-3 h-auto w-auto max-w-[min(300px,100%)] cursor-zoom-in rounded last:mb-0"
                    />
                </PhotoView>
            );
        },
    };
}

interface ArtifactPreviewBodyProps {
    fileName: string;
    body: string;
    /** Outer scroll area (shared between markdown and plain preview) */
    scrollClassName: string;
    /** Plain-text &lt;pre&gt; typography */
    plainPreClassName: string;
    /** 任务结果等非归档入口可传 `task-result`，与扩展名组合判定是否走 Markdown。 */
    previewSource?: ArtifactPreviewSource;
    format?: string;
    mimeType?: string;
    htmlIframeClassName?: string;
    highlightRange?: ArtifactPreviewHighlightRange;
    highlightRequested?: boolean;
    highlightFallbackText?: string;
}

class MarkdownRenderErrorBoundary extends Component<
    { children: ReactNode; fallback: ReactNode },
    { hasError: boolean }
> {
    constructor(props: { children: ReactNode; fallback: ReactNode }) {
        super(props);
        this.state = { hasError: false };
    }

    static getDerivedStateFromError(): { hasError: boolean } {
        return { hasError: true };
    }

    componentDidCatch(_error: Error, _info: ErrorInfo) {
        // 降级为纯文本；不向控制台刷屏（开发环境 React 仍会记录）
    }

    render() {
        if (this.state.hasError) {
            return this.props.fallback;
        }
        return this.props.children;
    }
}

/**
 * Renders requirement artifact body: safe Markdown, sandboxed HTML, plain text,
 * or a compact unsupported-format notice.
 */
export function ArtifactPreviewBody({
    fileName,
    body,
    scrollClassName,
    plainPreClassName,
    previewSource,
    format,
    mimeType,
    htmlIframeClassName,
    highlightRange,
    highlightRequested = false,
    highlightFallbackText,
}: ArtifactPreviewBodyProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const [highlightResolved, setHighlightResolved] = useState(!highlightRequested || Boolean(highlightRange));
    const previewKind = getArtifactPreviewKind(fileName, { previewSource, format, mimeType });
    const plainFallback = <pre className={plainPreClassName}>{body}</pre>;
    const sandboxedHtml = previewKind === 'html' ? buildSandboxedHtmlDocument(body, true) : '';
    const imageSrc = previewKind === 'image' ? imagePreviewSrcForArtifact(body, fileName, mimeType) : '';
    const renderedMarkdownComponents = useMemo(
        () => markdownComponents(highlightRange),
        [highlightRange?.end, highlightRange?.start],
    );

    const shouldLocate = highlightRequested || Boolean(highlightRange);

    useEffect(() => {
        if (!shouldLocate || previewKind !== 'markdown') {
            setHighlightResolved(true);
            return;
        }
        if (!highlightRange) {
            setHighlightResolved(false);
            return;
        }
        const target = containerRef.current?.querySelector<HTMLElement>('[data-artifact-preview-highlight="active"]');
        setHighlightResolved(Boolean(target));
        target?.scrollIntoView({ block: 'center', inline: 'nearest' });
    }, [body, highlightRange?.end, highlightRange?.start, previewKind, shouldLocate]);

    return (
        <div ref={containerRef} className={scrollClassName}>
            {shouldLocate && !highlightResolved && highlightFallbackText ? (
                <div className="sticky top-0 z-10 mb-3 rounded-[6px] border border-solid border-[#f5cf69] bg-[#fff8db] px-3 py-2 text-[13px] leading-5 text-[#6f5413] shadow-sm">
                    <span className="mr-1 font-semibold">定位内容：</span>{highlightFallbackText}
                </div>
            ) : null}
            {previewKind === 'unsupported' ? (
                <div className="flex min-h-[260px] flex-col items-center justify-center gap-2 rounded border border-dashed border-[var(--app-border)] bg-[var(--app-surface-alt)] px-6 py-10 text-center">
                    <div className="text-[14px] font-semibold text-[var(--app-text)]">暂不支持预览该格式</div>
                    <div className="max-w-[360px] text-[12px] leading-5 text-[var(--app-text-muted)]">
                        当前仅支持文本、Markdown 和 HTML 在线预览。请下载后使用本地应用打开查看。
                    </div>
                </div>
            ) : previewKind === 'html' ? (
                <iframe
                    title={`${fileName || 'HTML'} 预览`}
                    sandbox="allow-scripts"
                    referrerPolicy="no-referrer"
                    srcDoc={sandboxedHtml}
                    className={htmlIframeClassName ?? 'h-[min(70vh,720px)] min-h-[360px] w-full rounded border border-solid border-[var(--app-border)] bg-white'}
                />
            ) : previewKind === 'image' ? (
                imageSrc ? (
                    <PhotoProvider maskOpacity={0.78} bannerVisible={false}>
                        <div className="flex min-h-[320px] items-center justify-center rounded border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] p-4">
                            <PhotoView src={imageSrc}>
                                <img
                                    src={imageSrc}
                                    alt={fileName || '图片预览'}
                                    className="h-auto w-auto max-w-[min(300px,100%)] cursor-zoom-in"
                                />
                            </PhotoView>
                        </div>
                    </PhotoProvider>
                ) : (
                    plainFallback
                )
            ) : previewKind === 'video' ? (
                body.trim() ? (
                    <div className="flex min-h-[320px] items-center justify-center rounded border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] p-4">
                        <video
                            src={body.trim()}
                            controls
                            preload="metadata"
                            className="max-h-[min(72vh,760px)] max-w-full object-contain"
                        />
                    </div>
                ) : (
                    plainFallback
                )
            ) : previewKind === 'markdown' ? (
                <MarkdownRenderErrorBoundary
                    key={`${fileName}:${body.length}`}
                    fallback={plainFallback}
                >
                    <PhotoProvider maskOpacity={0.78} bannerVisible={false}>
                        <div className="artifact-md markdown-typography min-w-0 max-w-full overflow-x-hidden break-words px-4 py-3">
                            <ReactMarkdown
                                remarkPlugins={[remarkGfm]}
                                rehypePlugins={MARKDOWN_REHYPE_PLUGINS as never}
                                components={renderedMarkdownComponents}
                            >
                                {body}
                            </ReactMarkdown>
                        </div>
                    </PhotoProvider>
                </MarkdownRenderErrorBoundary>
            ) : (
                plainFallback
            )}
        </div>
    );
}
