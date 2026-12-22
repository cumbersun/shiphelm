import { useCallback, useEffect, useRef, useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { MarkdownCodeBlock } from '@/views/topics/MarkdownCodeBlock';
import {
    MERMAID_RENDER_TIMEOUT_MS,
    type MermaidRenderState,
    type MermaidTheme,
    type MermaidViewMode,
} from './mermaidBlock.types';

let idCounter = 0;
function uniqueMermaidId(): string {
    return `mermaid-block-${++idCounter}`;
}

/**
 * 清掉 mermaid 挂在 `document.body` 上的临时测量节点。
 *
 * mermaid.render 不传第三个参数时，会往 body 追加 `<div id="d{id}"><svg id="{id}">`
 * 做布局测量（sandbox 模式下是 `<iframe id="i{id}">`）。成功路径它自己会清，
 * 但这些节点不在本组件的 DOM 子树里 —— 一旦漏清，弹窗关闭也带不走，
 * 会以「Syntax error in text」炸弹图的形式泄漏到宿主页面（C025）。
 */
function removeMermaidTempNodes(ids: Iterable<string>) {
    if (typeof document === 'undefined') return;
    for (const id of ids) {
        for (const nodeId of [id, `d${id}`, `i${id}`]) {
            document.getElementById(nodeId)?.remove();
        }
    }
}

// 模块级缓存：mermaid 约 1MB，只在文档真的含流程图时按需拉一次。
let mermaidPromise: Promise<typeof import('mermaid')> | null = null;
function loadMermaid() {
    if (!mermaidPromise) {
        mermaidPromise = import('mermaid').catch((error: unknown) => {
            mermaidPromise = null;
            throw error;
        });
    }
    return mermaidPromise;
}

/** 与 MarkdownCodeBlock 保持同一套暗色判定口径。 */
function detectTheme(): MermaidTheme {
    if (typeof document === 'undefined') return 'default';
    return document.documentElement.dataset.theme === 'dark' ? 'dark' : 'default';
}

interface MermaidBlockProps {
    code: string;
    className?: string;
}

/**
 * Markdown 正文里的 ```mermaid 代码块渲染。
 *
 * 懒加载 mermaid、跟随页面主题重渲、超时保护，渲染失败时降级贴出源码而不是留白。
 * 文档内联块走 strict 安全级，不改写用户源码。
 */
export function MermaidBlock({ code, className }: MermaidBlockProps) {
    const [viewMode, setViewMode] = useState<MermaidViewMode>('diagram');
    const [renderState, setRenderState] = useState<MermaidRenderState>({
        status: 'loading',
        svg: null,
        error: null,
    });
    const [copied, setCopied] = useState(false);
    const mountedRef = useRef(true);
    // 本组件用过的所有 render id，用于卸载时兜底清理 body 上的临时节点。
    const usedIdsRef = useRef<Set<string>>(new Set());

    const renderMermaid = useCallback(async () => {
        const id = uniqueMermaidId();
        usedIdsRef.current.add(id);
        try {
            const mermaid = (await loadMermaid()).default;
            mermaid.initialize({
                startOnLoad: false,
                theme: detectTheme(),
                securityLevel: 'strict',
                // 失败时不让 mermaid 自己画那张「Syntax error in text」炸弹图 —— 我们下面
                // 有自己的错误展示。顺带让它在抛错前调用内部的 removeTempElements()，
                // 否则失败路径的临时节点会永久留在 body 上（C025）。
                suppressErrorRendering: true,
            });
            const renderPromise = mermaid.render(id, code);
            const timeoutPromise = new Promise<never>((_, reject) => {
                setTimeout(() => reject(new Error('Mermaid 渲染超时')), MERMAID_RENDER_TIMEOUT_MS);
            });
            const { svg } = await Promise.race([renderPromise, timeoutPromise]);
            if (mountedRef.current) setRenderState({ status: 'success', svg, error: null });
        } catch (err: unknown) {
            if (mountedRef.current) {
                setRenderState({
                    status: 'error',
                    svg: null,
                    error: err instanceof Error ? err.message : String(err),
                });
            }
        } finally {
            // 超时分支下 mermaid 的 render 仍在跑，可能晚于这里才插入节点，
            // 所以卸载时还会再清一次（见下面的 cleanup）。
            removeMermaidTempNodes([id]);
        }
    }, [code]);

    useEffect(() => {
        mountedRef.current = true;
        setRenderState({ status: 'loading', svg: null, error: null });
        setViewMode('diagram');
        void renderMermaid();
        const usedIds = usedIdsRef.current;
        return () => {
            mountedRef.current = false;
            removeMermaidTempNodes(usedIds);
            usedIds.clear();
        };
    }, [renderMermaid]);

    // 主题切换后 SVG 里的颜色是渲染时烧进去的，必须整图重渲。
    useEffect(() => {
        if (renderState.status !== 'success') return;
        const observer = new MutationObserver(() => {
            void renderMermaid();
        });
        observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'class'] });
        return () => observer.disconnect();
    }, [renderState.status, renderMermaid]);

    const handleCopy = async () => {
        try {
            await navigator.clipboard.writeText(code);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
        } catch {
            /* ignore */
        }
    };

    const showToggle = renderState.status === 'success';
    const tabClassName = (active: boolean) =>
        `rounded px-1.5 py-0.5 transition-colors ${
            active
                ? 'bg-[var(--app-bg)] text-[var(--app-text)]'
                : 'text-[var(--app-text-muted)] hover:text-[var(--app-text)]'
        }`;

    return (
        <div
            className={`group relative my-3 w-full min-w-0 overflow-hidden rounded-lg border border-solid border-[color-mix(in_srgb,var(--app-border)_78%,transparent)] bg-[color-mix(in_srgb,var(--app-surface-alt)_82%,var(--app-bg)_18%)] ${className ?? ''}`}
        >
            <div className="flex items-center justify-between border-b [border-bottom-style:solid] border-[color-mix(in_srgb,var(--app-border)_70%,transparent)] bg-[color-mix(in_srgb,var(--app-surface-alt)_70%,transparent)] px-3 py-1.5">
                <span className="font-mono text-[10px] uppercase tracking-wider text-[var(--app-text-muted)]">mermaid</span>
                <div className="flex items-center gap-2 text-[10px]">
                    {showToggle ? (
                        <div className="flex items-center gap-0.5">
                            <button type="button" className={tabClassName(viewMode === 'diagram')} onClick={() => setViewMode('diagram')}>
                                图表
                            </button>
                            <button type="button" className={tabClassName(viewMode === 'code')} onClick={() => setViewMode('code')}>
                                源码
                            </button>
                        </div>
                    ) : null}
                    <button
                        type="button"
                        onClick={handleCopy}
                        aria-label={copied ? '已复制' : '复制源码'}
                        className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[var(--app-text-muted)] transition-colors hover:bg-[var(--app-bg)] hover:text-[var(--app-text)]"
                    >
                        {copied ? <><Check size={10} className="text-[var(--app-success,#12b76a)]" /> 已复制</> : <><Copy size={10} /> 复制</>}
                    </button>
                </div>
            </div>

            {renderState.status === 'loading' ? (
                <div className="px-3.5 py-6 text-center text-[12px] text-[var(--app-text-muted)]">流程图渲染中…</div>
            ) : renderState.status === 'error' ? (
                <div className="p-3">
                    <div className="mb-2 rounded border border-solid border-red-500/30 bg-red-500/10 px-2.5 py-1.5 text-[12px] leading-5 text-red-500">
                        流程图渲染失败：{renderState.error}
                    </div>
                    <MarkdownCodeBlock code={code} lang="text" hideCopy className="!my-0" />
                </div>
            ) : viewMode === 'diagram' ? (
                <div
                    className="mermaid-block-diagram overflow-x-auto px-3.5 py-3 text-center [&_svg]:mx-auto [&_svg]:h-auto [&_svg]:max-w-full"
                    // mermaid strict 模式下输出的 SVG 已剥离脚本与事件属性
                    dangerouslySetInnerHTML={{ __html: renderState.svg ?? '' }}
                />
            ) : (
                <MarkdownCodeBlock code={code} lang="text" hideCopy className="!my-0 !rounded-none !border-0" />
            )}
        </div>
    );
}
