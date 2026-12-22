import { useEffect, useMemo, useRef, useState } from 'react';
import { Skeleton } from '@gate/gate-ui';
import { useQuery } from '@tanstack/react-query';
import { fetchRequirementArtifactContent } from '@/api/requirementApi';
import { getArtifactPreviewKind } from '@/utils/artifactMarkdown';
import {
    IconClipboardCheck, IconCode, IconFileText, IconFileTypeCsv, IconFileTypeDoc, IconFileTypeDocx,
    IconFileTypeHtml, IconFileTypePdf, IconFileTypePpt, IconFileTypeTxt, IconFileTypeXls, IconFileTypeZip,
    IconLink, IconMarkdown, IconPhoto, IconSitemap, IconVideo,
} from '@/ui/icons';

// Covers are optional. Large documents still open in the regular preview on demand.
export const MAX_COVER_BYTES = 1024 * 1024;
const staticHtmlPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'";
const staticHtmlHead = `<!doctype html><meta http-equiv="Content-Security-Policy" content="${staticHtmlPolicy}"><style>html{overflow:hidden;pointer-events:none}*,*::before,*::after{animation:none!important;transition:none!important}</style>`;

function TextCover({ format, body }: { format: string; body: string }) {
    const preview = useMemo(() => {
        if (!body.trim() || body.length > MAX_COVER_BYTES) return null;
        if (format === 'HTML') {
            // Parse in an inert template. Only the sandboxed, network-isolated frame renders the result.
            const template = document.createElement('template');
            template.innerHTML = body;
            template.content.querySelectorAll('script,meta,link,base,iframe,frame,object,embed,title,noscript').forEach(node => node.remove());
            const snapshot = template.innerHTML;
            template.content.querySelectorAll('style').forEach(node => node.remove());
            if (!template.content.textContent?.trim() && !template.content.querySelector('img[src^="data:"],svg,input,textarea')) return null;
            return <iframe sandbox="" tabIndex={-1} title="HTML 缩略图" referrerPolicy="no-referrer"
                srcDoc={staticHtmlHead + snapshot} />;
        }
        const lines = body.slice(0, 4000).split(/\r?\n/).map(line => line.trim()
            .replace(/^#{1,6}\s+/, '').replace(/!?(?:\[([^\]]*)\])\([^)]+\)/g, '$1').replace(/\*\*|__|`/g, ''))
            .filter(line => line && !/^(---+|\|[- :|]+\|)$/.test(line)).slice(0, 3);
        return lines.length ? <span className="doc-cover-paper">{lines.map((line, index) => <span key={index}>{line}</span>)}</span> : null;
    }, [body, format]);
    return preview ?? <FormatCover format={format} />;
}

type FormatIcon = { icon: typeof IconFileText; tone?: 'teal' | 'green' | 'orange' | 'red' | 'purple' };
const imageIcon: FormatIcon = { icon: IconPhoto, tone: 'purple' };
const videoIcon: FormatIcon = { icon: IconVideo, tone: 'purple' };
const sheetIcon: FormatIcon = { icon: IconFileTypeXls, tone: 'green' };
const slideIcon: FormatIcon = { icon: IconFileTypePpt, tone: 'orange' };

const formatIcons: Record<string, FormatIcon> = {
    MD: { icon: IconMarkdown, tone: 'green' },
    HTML: { icon: IconFileTypeHtml, tone: 'orange' },
    XMIND: { icon: IconSitemap, tone: 'purple' },
    LINK: { icon: IconLink, tone: 'teal' },
    PDF: { icon: IconFileTypePdf, tone: 'red' },
    TXT: { icon: IconFileTypeTxt },
    DOC: { icon: IconFileTypeDoc, tone: 'teal' },
    DOCX: { icon: IconFileTypeDocx, tone: 'teal' },
    XLS: sheetIcon, XLSX: sheetIcon, CSV: { icon: IconFileTypeCsv, tone: 'green' },
    PPT: slideIcon, PPTX: slideIcon,
    ZIP: { icon: IconFileTypeZip, tone: 'orange' },
    JSON: { icon: IconCode, tone: 'orange' },
    IMG: imageIcon, PNG: imageIcon, JPG: imageIcon, JPEG: imageIcon, GIF: imageIcon,
    BMP: imageIcon, WEBP: imageIcon, SVG: imageIcon, AVIF: imageIcon, ICO: imageIcon,
    MP4: videoIcon, WEBM: videoIcon, MOV: videoIcon,
    验收报告: { icon: IconClipboardCheck, tone: 'green' },
};

export function DocumentFormatIcon({ format, size = 20 }: { format: string; size?: number }) {
    const entry = formatIcons[format];
    const Icon = entry?.icon ?? IconFileText;
    const color = `var(--color-document-icon-${entry?.tone ?? 'gray'})`;
    return <Icon size={size} stroke={1.5} color={color} aria-hidden />;
}

function FormatCover({ format, source }: { format: string; source?: string }) {
    return <span className="doc-cover-format">
        <DocumentFormatIcon format={format} />
        {source || format}
    </span>;
}

export interface DocumentCoverSource {
    body?: string;
    sizeBytes?: number;
    sourceUrl?: string;
    remote?: { key: readonly unknown[]; load: () => Promise<string> };
}

export function requirementArtifactCover(reqId: string | undefined, id: string | undefined, artifact: {
    body?: string; sizeBytes?: number; source_url?: string; updatedAt?: number | string | null;
}): DocumentCoverSource {
    return {
        body: artifact.body, sizeBytes: artifact.sizeBytes, sourceUrl: artifact.source_url,
        remote: reqId && id ? {
            key: ['requirement', reqId, 'artifacts', 'cover', id, artifact.updatedAt],
            load: async () => (await fetchRequirementArtifactContent(reqId, id)).content,
        } : undefined,
    };
}

export function documentFormat(fileName: string, format: string | undefined, mimeType: string | undefined, isLink: boolean, fallback: string) {
    if (isLink) return 'LINK';
    const kind = getArtifactPreviewKind(fileName, { format, mimeType });
    if (kind === 'markdown') return 'MD';
    if (kind === 'html') return 'HTML';
    return fileName.trim().match(/\.([a-z0-9]+)$/i)?.[1].toUpperCase() ?? fallback;
}

function RemoteCover({ remote, format }: { remote: NonNullable<DocumentCoverSource['remote']>; format: string }) {
    const { data, isLoading } = useQuery({
        queryKey: [...remote.key, format],
        queryFn: remote.load,
        staleTime: 60_000,
        retry: false,
        refetchOnWindowFocus: false,
    });
    if (isLoading) return <span className="content-skeleton flex w-full flex-col gap-2">
        <Skeleton w="65%" h={10} /><Skeleton w="84%" h={8} />
    </span>;
    return data ? <TextCover format={format} body={data} /> : <FormatCover format={format} />;
}

export function RequirementDocumentCover({ format, body, sizeBytes, sourceUrl, remote }: DocumentCoverSource & { format: string }) {
    const ref = useRef<HTMLSpanElement>(null);
    const [visible, setVisible] = useState(false);
    const canPreview = (format === 'HTML' || format === 'MD') && (sizeBytes ?? 0) <= MAX_COVER_BYTES;
    useEffect(() => {
        if (!canPreview || !ref.current || typeof IntersectionObserver === 'undefined') return;
        const observer = new IntersectionObserver(([entry]) => {
            if (entry.isIntersecting) {
                setVisible(true);
                observer.disconnect();
            }
        });
        observer.observe(ref.current);
        return () => observer.disconnect();
    }, [canPreview]);
    let source: string | undefined;
    if (format === 'LINK' && sourceUrl) {
        try { source = new URL(sourceUrl).hostname; } catch { /* Keep the format for legacy links. */ }
    }
    let content = <FormatCover format={format} source={source} />;
    if (visible && canPreview) {
        if (body) content = <TextCover format={format} body={body} />;
        else if (remote) content = <RemoteCover remote={remote} format={format} />;
    }
    return <span ref={ref} aria-hidden="true" className="doc-preview-cover" data-format={format}>{content}</span>;
}
