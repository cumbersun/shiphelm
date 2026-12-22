/** @description Console article composition matches recipient reading, with safe Markdown and accessible media. @owner Codrive */
import { useState, type ReactElement, type ReactNode } from 'react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { OptionIcon } from '@/components/ui/option-label';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Checkbox } from '@/components/ui/checkbox';
import { IconCopy } from '@/components/ui/icons';
import { formatDate } from '@/lib/utils';
import { typeLabel, typeOption, type Content } from './api';
import codriveLogoUrl from '@/assets/codrive-logo.png';
export function safeArticleURL(value: string) { return /^https?:\/\//i.test(value) ? value : ''; }
function ArticleImage({ src, alt }: { src?: string; alt?: string }) {
    const [failed, setFailed] = useState(false); const [zoom, setZoom] = useState(false);
    return !src || failed ? <span className="muted-text">图片无法显示{alt ? `：${alt}` : ''}</span> : <span className="announcement-image">
        <Button variant="subtle" className="article-image-button" aria-label={`放大图片：${alt || '公告图片'}`} onClick={() => setZoom(true)}><img src={src} alt={alt ?? ''} loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} /></Button>
        {alt && <span className="muted-text block text-caption mt-2">{alt}</span>}
        <Dialog size="wide" open={zoom} onOpenChange={setZoom} title={alt || '公告图片'}><img src={src} alt={alt ?? ''} className="max-w-full" referrerPolicy="no-referrer" /></Dialog>
    </span>;
}
function CodeBlock({ children }: { children?: ReactNode }) {
    const [feedback, setFeedback] = useState('复制代码');
    const code = children as ReactElement<{children?: ReactNode; className?: string}>;
    const text = typeof code?.props?.children === 'string' ? code.props.children : '';
    return <div className="announcement-code"><div className="flex items-center justify-between gap-2 px-3 py-2"><span className="muted-text text-caption">{code?.props?.className?.replace('language-', '') || '代码'}</span><Button size="sm" variant="subtle" onClick={async () => { try { await navigator.clipboard.writeText(text); setFeedback('已复制'); } catch {setFeedback('复制失败，请选取代码复制');} }}><IconCopy aria-hidden="true" />{feedback}</Button></div><ScrollArea horizontal label="公告代码"><pre>{children}</pre></ScrollArea></div>;
}
export function MarkdownBody({ body }: {body: string}) {
    return <div className="announcement-markdown"><Markdown remarkPlugins={[remarkGfm]} skipHtml urlTransform={safeArticleURL} components={{
        a: ({ href, children }) => href ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a> : <span>{children}</span>,
        img: ({ src, alt }) => <ArticleImage key={src} src={src} alt={alt} />,
        h1: ({children}) => <h2>{children}</h2>,
        table: ({children}) => <ScrollArea horizontal label="公告表格"><table>{children}</table></ScrollArea>,
        pre: CodeBlock, input: ({checked}) => <Checkbox checked={!!checked} disabled aria-label={checked ? '已完成事项' : '未完成事项'} />,
    }}>{body || '正文将在这里显示。'}</Markdown></div>;
}
export function Article({ content, publishedAt }: { content: Content; publishedAt?: string | null }) {
    return <article className="announcement-article">
        <p className="announcement-kicker flex items-center gap-1.5"><OptionIcon option={typeOption(content.type)} />{typeLabel(content.type)}</p>
        <h2 className="announcement-title">{content.title || '公告标题'}</h2>
        <div className="announcement-meta"><img className="announcement-brand" src={codriveLogoUrl} alt="Gate Codrive" /><span>Codrive 团队</span><span aria-hidden="true">·</span><time>{publishedAt ? `${formatDate(publishedAt)}（UTC+08）` : '发布后显示时间'}</time></div>
        {content.summary && <p className="announcement-summary">{content.summary}</p>}
        <MarkdownBody body={content.body} />
    </article>;
}
