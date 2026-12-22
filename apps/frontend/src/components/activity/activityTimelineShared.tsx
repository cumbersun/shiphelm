import { Children, isValidElement, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import type { ActivityMentionUser } from '@/api/activityApi';
import { MarkdownCodeBlock } from '@/views/topics/MarkdownCodeBlock';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { parseActivityMentionHref } from './activityMentionMarkdown';
import { activityColorInlineStyle, parseActivityColorHref } from './activityColorMarkdown';
import { DataTable, type DataTableColumnDef } from '@/ui/data-table';
import { ActivityMentionChip } from './ActivityMentionChip';
import {
    isAgentMarkdownExternalHref,
    resolveAgentMarkdownInternalHref,
} from '@/views/codrive-agent/navigation/resolveAgentMarkdownLink';
import '@/components/markdown/markdownTypography.css';

export { ActivityMentionChip } from './ActivityMentionChip';

export function toActivityTimestamp(timestamp: number) {
    if (!timestamp) return 0;
    return timestamp > 9_999_999_999 ? timestamp : timestamp * 1000;
}

function formatUtcOffset(date: Date) {
    const offsetMinutes = -date.getTimezoneOffset();
    if (offsetMinutes === 0) return 'UTC+0';
    const sign = offsetMinutes > 0 ? '+' : '-';
    const absoluteMinutes = Math.abs(offsetMinutes);
    const hours = Math.floor(absoluteMinutes / 60);
    const minutes = absoluteMinutes % 60;
    return minutes ? `UTC${sign}${hours}:${String(minutes).padStart(2, '0')}` : `UTC${sign}${hours}`;
}

export function formatAbsoluteTime(timestamp: number) {
    const milliseconds = toActivityTimestamp(timestamp);
    if (!milliseconds) return '';
    const date = new Date(milliseconds);
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    const hours = String(date.getHours()).padStart(2, '0');
    const minutes = String(date.getMinutes()).padStart(2, '0');
    const seconds = String(date.getSeconds()).padStart(2, '0');
    return `${year}-${month}-${day} ${hours}:${minutes}:${seconds} (${formatUtcOffset(date)})`;
}

export function formatRelativeTime(timestamp: number) {
    const milliseconds = toActivityTimestamp(timestamp);
    if (!milliseconds) return '';
    const elapsed = Date.now() - milliseconds;
    const minutes = Math.floor(elapsed / 60_000);
    if (minutes < 1) return '刚刚';
    if (minutes < 60) return `${minutes}分钟前`;
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return `${hours}小时前`;
    const date = new Date(milliseconds);
    const today = new Date();
    const startOfToday = new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime();
    const startOfTarget = new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
    if (startOfToday - startOfTarget === 86_400_000) return '昨天';
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    if (date.getFullYear() === today.getFullYear()) return `${month}-${day}`;
    return `${date.getFullYear()}-${month}-${day}`;
}

export function formatSystemEventTime(timestamp: number, now = Date.now()) {
    const milliseconds = toActivityTimestamp(timestamp);
    if (!milliseconds) return '';
    const elapsed = now - milliseconds;
    const minutes = Math.floor(elapsed / 60_000);
    if (minutes < 1) return '刚刚';
    if (minutes < 60) return `${minutes}分钟前`;
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return `${hours}小时前`;
    const date = new Date(milliseconds);
    const today = new Date(now);
    const startOfToday = new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime();
    const startOfTarget = new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
    if (startOfToday - startOfTarget === 86_400_000) return '昨天';
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    if (date.getFullYear() === today.getFullYear()) return `${month}-${day}`;
    return `${date.getFullYear()}-${month}-${day}`;
}
type ParsedSection =
    | { type: 'markdown'; content: string }
    | { type: 'details'; summary: string; body: string; open: boolean };

function parseActivityMarkdownSections(raw: string): ParsedSection[] {
    const sections: ParsedSection[] = [];
    const regex = /<details(?:\s+(open))?>\s*<summary>([\s\S]*?)<\/summary>([\s\S]*?)<\/details>/gi;
    let lastIndex = 0;
    let match = regex.exec(raw);

    while (match !== null) {
        if (match.index > lastIndex) {
            sections.push({ type: 'markdown', content: raw.slice(lastIndex, match.index) });
        }
        const open = Boolean(match[1]);
        const summary = match[2] ?? '';
        const body = match[3] ?? '';
        sections.push({ type: 'details', summary: summary.trim(), body: body.trim(), open });
        lastIndex = match.index + match[0].length;
        match = regex.exec(raw);
    }

    if (lastIndex < raw.length) {
        sections.push({ type: 'markdown', content: raw.slice(lastIndex) });
    }

    return sections;
}

type ActivityMarkdownTableRow = {
    id: string;
    cells: ReactNode[];
};

function elementChildren(node: ReactNode): ReactNode[] {
    if (!isValidElement<{ children?: ReactNode }>(node)) return [];
    return Children.toArray(node.props.children);
}

function elementOfType(node: ReactNode, type: string) {
    return isValidElement<{ children?: ReactNode }>(node) && node.type === type ? node : null;
}


const markdownTableColumnBorderClassName = 'border-l [border-left-style:solid] border-[var(--color-border-subtle,var(--app-border,#e5e7eb))]';

function ActivityMarkdownTable({ children }: { children?: ReactNode }) {
    const sections = Children.toArray(children);
    const head = sections.find((node) => elementOfType(node, 'thead'));
    const body = sections.find((node) => elementOfType(node, 'tbody'));
    const headerRow = elementChildren(head).find((node) => elementOfType(node, 'tr'));
    const headers = elementChildren(headerRow).filter((node) => elementOfType(node, 'th'));
    const rows = elementChildren(body)
        .filter((node) => elementOfType(node, 'tr'))
        .map((row, rowIndex): ActivityMarkdownTableRow => ({
            id: `row-${rowIndex}`,
            cells: elementChildren(row)
                .filter((cell) => elementOfType(cell, 'td'))
                .map((cell) => elementChildren(cell)),
        }));
    const columns: DataTableColumnDef<ActivityMarkdownTableRow>[] = headers.map((header, index) => ({
        id: `column-${index}`,
        header: () => <>{elementChildren(header)}</>,
        accessorFn: (): unknown => null,
        cell: ({ row }) => <>{row.original.cells[index] ?? null}</>,
        enableSorting: false,
        meta: {
            minWidth: 96,
            headerClassName: index === 0 ? '' : markdownTableColumnBorderClassName,
            cellClassName: ({ row }) => [
                index === 0 ? '' : markdownTableColumnBorderClassName,
                row.index === rows.length - 1 ? '!border-b-0 [border-bottom-style:none]' : '',
            ].filter(Boolean).join(' '),
        },
    }));

    if (columns.length === 0) return null;

    return (
        <DataTable
            bordered
            className="activity-markdown-table my-2 max-w-full text-[12px]"
            columns={columns}
            data={rows}
            getRowId={(row) => row.id}
            stickyHeader={false}
        />
    );
}

function ActivityImagePreview({ src, alt }: { src: string; alt: string }) {
    const previewButton = (
        <button
            type="button"
            aria-label={`预览图片${alt ? `：${alt}` : ''}`}
            className="block cursor-zoom-in overflow-hidden rounded-lg border-0 bg-transparent p-0"
            onClick={() => openPreviewModal({ url: src, fileName: alt || undefined, kind: 'image' })}
        >
            <img
                src={src}
                alt={alt}
                className="block max-h-[210px] max-w-[210px] rounded-lg object-contain"
            />
        </button>
    );

    return previewButton;
}

type ActivityMarkdownSegment =
    | { type: 'markdown'; content: string }
    | { type: 'images'; images: Array<{ src: string; alt: string }> };

function parseConsecutiveImageRows(markdown: string): ActivityMarkdownSegment[] {
    const segments: ActivityMarkdownSegment[] = [];
    const lines = markdown.split('\n');
    const imagePattern = /^!\[([^\]]*)\]\(([^\s)]+)(?:\s+"[^"]*")?\)\s*$/;
    let markdownLines: string[] = [];

    const addMarkdown = () => {
        const content = markdownLines.join('\n');
        if (content) segments.push({ type: 'markdown', content });
        markdownLines = [];
    };

    for (let lineIndex = 0; lineIndex < lines.length;) {
        const firstImage = imagePattern.exec(lines[lineIndex]);
        if (!firstImage) {
            markdownLines.push(lines[lineIndex]);
            lineIndex += 1;
            continue;
        }

        const images = [{ alt: firstImage[1], src: firstImage[2] }];
        let nextLineIndex = lineIndex + 1;
        while (nextLineIndex < lines.length) {
            let imageLineIndex = nextLineIndex;
            while (imageLineIndex < lines.length && lines[imageLineIndex].trim().length === 0) {
                imageLineIndex += 1;
            }
            const image = imagePattern.exec(lines[imageLineIndex]);
            if (!image) break;
            images.push({ alt: image[1], src: image[2] });
            nextLineIndex = imageLineIndex + 1;
        }
        if (images.length === 1) {
            markdownLines.push(lines[lineIndex]);
            lineIndex += 1;
            continue;
        }
        addMarkdown();
        segments.push({ type: 'images', images });
        lineIndex = nextLineIndex;
    }
    addMarkdown();
    return segments;
}

export function ActivityContent({
    content,
    className,
    mentionedUsers,
}: {
    content?: { raw: string };
    className?: string;
    mentionedUsers?: ActivityMentionUser[];
}) {
    if (!content?.raw) return null;
    const sections = parseActivityMarkdownSections(content.raw);

    const renderMarkdown = (markdownText: string) => (
        <>
            {parseConsecutiveImageRows(markdownText).map((segment, index) => {
                if (segment.type === 'images') {
                    return (
                        <div key={`images-${index}`} className="flex flex-wrap gap-2">
                            {segment.images.map((image) => (
                                <ActivityImagePreview key={`${image.src}-${image.alt}`} alt={image.alt} src={image.src} />
                            ))}
                        </div>
                    );
                }
                return (
                    <ReactMarkdown
                        key={`markdown-${index}`}
                        remarkPlugins={[remarkGfm]}
                        components={{
                            code({ className: codeClassName, children, ...props }) {
                                const str = String(children ?? '');
                                const match = /language-([\w-]+)/.exec(codeClassName ?? '');
                                const isBlock = str.includes('\n') || Boolean(match);
                                if (!isBlock) return <code {...props}>{children}</code>;
                                return <MarkdownCodeBlock code={str} lang={match?.[1]} />;
                            },
                            pre({ children }) { return <>{children}</>; },
                            a({ children, href }) {
                                const mentionedUserId = parseActivityMentionHref(href);
                                if (mentionedUserId) return <ActivityMentionChip mentionedUsers={mentionedUsers} userId={mentionedUserId}>{children}</ActivityMentionChip>;
                                const colorAttrs = parseActivityColorHref(href);
                                if (colorAttrs) {
                                    const style = activityColorInlineStyle(colorAttrs);
                                    return <span style={style}>{children}</span>;
                                }
                                const internalHref = resolveAgentMarkdownInternalHref(href);
                                if (internalHref) {
                                    return (
                                        <Link
                                            className="font-medium text-[var(--color-link-default,var(--app-accent))] underline"
                                            to={internalHref}
                                        >
                                            {children}
                                        </Link>
                                    );
                                }
                                if (!isAgentMarkdownExternalHref(href)) {
                                    return <span>{children}</span>;
                                }
                                return <a href={href} rel="noreferrer noopener" target="_blank">{children}</a>;
                            },
                            input({ type, checked, disabled, ...props }) {
                                // 方框外观由 markdownTypography.css 按 Figma 5121-453742 / 5121-453766 统一画，
                                // 编辑态和已发布内容共用同一份样式，这里保留原生 input
                                if (type === 'checkbox') return <input checked={Boolean(checked)} disabled readOnly type="checkbox" />;
                                return <input type={type} checked={checked} disabled={disabled} {...props} />;
                            },
                            table({ children }) { return <ActivityMarkdownTable>{children}</ActivityMarkdownTable>; },
                            img({ src, alt }) { return src ? <ActivityImagePreview alt={alt ?? ''} src={src} /> : null; },
                        }}
                    >
                        {segment.content}
                    </ReactMarkdown>
                );
            })}
        </>
    );

    // 排版走 markdownTypography.css 的共享层，className 只补布局，不再各写一套字号行高
    return (
        <div className={['markdown-typography', className ?? 'activity-timeline__content mt-1.5'].join(' ')}>
                {sections.map((section, idx) => {
                    if (section.type === 'markdown') {
                        return <div key={`sec-${idx}`}>{renderMarkdown(section.content)}</div>;
                    }
                    return (
                        <details
                            key={`sec-${idx}`}
                            className="group my-1.5 list-none open:pb-1"
                            open={section.open}
                        >
                            <summary className="flex cursor-pointer list-none items-center gap-1.5 font-medium text-[var(--color-text-text-primary,var(--app-text))] select-none [&::-webkit-details-marker]:hidden">
                                <span className="inline-flex size-[18px] shrink-0 items-center justify-center rounded text-[var(--color-text-text-tertiary,#a0a3a7)] transition-transform duration-150 group-open:rotate-90 hover:bg-[var(--color-cmpt-input,rgba(0,0,0,0.06))] hover:text-[var(--color-text-text-primary,#070808)]">
                                    <svg width="12" height="12" viewBox="0 0 16 16" fill="currentColor" xmlns="http://www.w3.org/2000/svg">
                                        <path d="M5.5 3.5L11.5 8L5.5 12.5V3.5Z" />
                                    </svg>
                                </span>
                                <span>{section.summary}</span>
                            </summary>
                            {section.body ? (
                                <div className="mt-1 pl-6">
                                    {renderMarkdown(section.body)}
                                </div>
                            ) : null}
                        </details>
                    );
                })}
        </div>
    );
}
