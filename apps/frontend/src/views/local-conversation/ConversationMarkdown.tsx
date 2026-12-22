import { createContext, memo, useContext, useMemo } from 'react';
import { defaultUrlTransform } from 'react-markdown';
import { Streamdown, type Components } from 'streamdown';
import remarkGfm from 'remark-gfm';
import { isLocalFileLink } from './fileLinks';
import { isHtmlFileLink } from './htmlPreview';
import { useStreamingText } from './useStreamingText';

export type OpenConversationFile = (href: string, runID?: string, workspaceRef?: string, previewHTML?: boolean, previewImage?: boolean) => void;
const remarkPlugins = [remarkGfm];
const rehypePlugins: [] = [];
const transformUrl = (url: string) => /^(?:file|workflow-document):/i.test(url) ? url : defaultUrlTransform(url);

type LinkContextValue = { onOpenFile?: OpenConversationFile; runID?: string; previewHTML: boolean };
const LinkContext = createContext<LinkContextValue>({ previewHTML: false });
const ConversationLink: NonNullable<Components['a']> = ({ href, children: label }) => {
    // Context keeps cached Markdown links connected to the latest workspace/callback.
    const { onOpenFile, runID, previewHTML } = useContext(LinkContext);
    if (!href) return <span>{label}</span>;
    if (href.startsWith('workflow-document:') || isLocalFileLink(href)) return <button type="button" className="cli-file-link" title={href} onClick={() => previewHTML && isHtmlFileLink(href) ? onOpenFile?.(href, runID, undefined, true) : onOpenFile?.(href, runID)} disabled={!onOpenFile}>{label}</button>;
    if (/^https?:\/\//i.test(href)) return <a href={href} target="_blank" rel="noopener noreferrer">{label}</a>;
    return <span>{label}</span>;
};
const components: Components = {
    a: ConversationLink,
    // Keep existing text-only image policy and native code/table layout.
    img: ({ alt }) => <span>{alt || '图片（本次不支持查看）'}</span>,
    strong: ({ children }) => <strong>{children}</strong>,
    em: ({ children }) => <em>{children}</em>,
    pre: ({ children }) => <pre>{children}</pre>,
    code: ({ children, className }) => <code className={className}>{children}</code>,
    table: ({ children }) => <table>{children}</table>,
    thead: ({ children }) => <thead>{children}</thead>,
    tbody: ({ children }) => <tbody>{children}</tbody>,
    tr: ({ children }) => <tr>{children}</tr>,
    th: ({ children, style }) => <th style={style}>{children}</th>,
    td: ({ children, style }) => <td style={style}>{children}</td>,
};

export const ConversationMarkdown = memo(function ConversationMarkdown({ children, onOpenFile, runID, previewHTML = false, streaming = false }: { children: string; onOpenFile?: OpenConversationFile; runID?: string; previewHTML?: boolean; streaming?: boolean }) {
    const text = useStreamingText(children, streaming);
    const links = useMemo(() => ({ onOpenFile, runID, previewHTML }), [onOpenFile, runID, previewHTML]);
    // Keep block mode for completed replies too: switching renderer mode remounts
    // the response. Only incomplete-syntax repair and busy state change on finish.
    return <LinkContext.Provider value={links}><div className="cli-markdown" aria-busy={streaming}>
        <Streamdown mode="streaming" isAnimating={streaming} parseIncompleteMarkdown={streaming}
            className="cli-markdown-blocks" controls={false} animated={false}
            remarkPlugins={remarkPlugins} rehypePlugins={rehypePlugins} skipHtml
            urlTransform={transformUrl} components={components}>{text}</Streamdown>
    </div></LinkContext.Provider>;
});
