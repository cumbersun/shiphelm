import { useLayoutEffect, useRef, useState, type HTMLAttributes, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { MarkdownCodeBlock } from '@/views/topics/MarkdownCodeBlock';
import { sanitizeRichTextHtml } from './richTextHtml';

type RichTextCodeBlockPortal = {
    code: string;
    language?: string;
    mount: HTMLDivElement;
};

export interface RichTextHtmlPreviewProps extends Omit<HTMLAttributes<HTMLDivElement>, 'dangerouslySetInnerHTML'> {
    html: string;
    hideCodeCopy?: boolean;
    /** 自定义块级代码渲染；不传时沿用 MarkdownCodeBlock。 */
    renderCodeBlock?: (code: string, language?: string) => ReactNode;
    /** Exact authenticated object URLs owned and released by the caller. */
    allowedBlobUrls?: readonly string[];
}

/** 富文本只读预览：普通 HTML 保持原样，块级代码统一交给 MarkdownCodeBlock。 */
export function RichTextHtmlPreview({ html, hideCodeCopy = false, renderCodeBlock, allowedBlobUrls = [], ...props }: RichTextHtmlPreviewProps) {
    const rootRef = useRef<HTMLDivElement>(null);
    const [codeBlocks, setCodeBlocks] = useState<RichTextCodeBlockPortal[]>([]);
    const mountsRef = useRef(new WeakMap<HTMLPreElement, HTMLDivElement>());
    const sanitizedHtml = sanitizeRichTextHtml(html, allowedBlobUrls);

    useLayoutEffect(() => {
        const root = rootRef.current;
        if (!root) return;

        const replaced: Array<{ pre: HTMLPreElement; mount: HTMLDivElement }> = [];
        // 只替换正文里的 pre，跳过已挂载代码块组件内部自带的 pre。
        const nextCodeBlocks = Array.from(root.querySelectorAll('pre')).flatMap((pre) => {
            if (pre.closest('[data-rich-text-code-block]')) return [];
            const codeElement = pre.querySelector(':scope > code');
            if (!codeElement) return [];

            const language = /(?:^|\s)language-([\w-]+)/.exec(codeElement.className)?.[1];
            // 同一 pre 复用同一挂载点：StrictMode 二次执行时挂载点里已有渲染好的代码块，不会先画出空挂载点（高度 0）导致下方内容跳动。
            let mount = mountsRef.current.get(pre);
            if (!mount) {
                mount = document.createElement('div');
                mount.dataset.richTextCodeBlock = 'true';
                mountsRef.current.set(pre, mount);
            }
            pre.replaceWith(mount);
            replaced.push({ pre, mount });
            return [{
                code: codeElement.textContent ?? '',
                language,
                mount,
            }];
        });
        setCodeBlocks(nextCodeBlocks);
        // 清理时把原始 pre 放回：StrictMode 二次执行或同一 HTML 重跑时还能找到代码块，不会把已挂载的代码块清空。
        return () => {
            for (const { pre, mount } of replaced) if (mount.isConnected) mount.replaceWith(pre);
        };
    }, [sanitizedHtml]);

    return (
        <>
            <div
                {...props}
                ref={rootRef}
                dangerouslySetInnerHTML={{ __html: sanitizedHtml }}
            />
            {codeBlocks.map((block, index) => createPortal(
                renderCodeBlock ? renderCodeBlock(block.code, block.language) : <MarkdownCodeBlock code={block.code} hideCopy={hideCodeCopy} lang={block.language} />,
                block.mount,
                `rich-text-code-block-${index}`,
            ))}
        </>
    );
}
