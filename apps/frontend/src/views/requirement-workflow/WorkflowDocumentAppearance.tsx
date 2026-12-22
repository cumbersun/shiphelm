import { IconCode, IconFileText, IconLink } from '@/ui/icons';
import { Tag } from '@/ui/Tag';
import type { DocumentType } from '../local-conversation/DocumentTypeIcon';

export function documentTitle(title: string, document?: DocumentType) {
    if (document?.kind === 'LINK') return title;
    const name = document?.fileName?.split(/[\\/]/).pop() || '';
    const extension = name.match(/\.[a-z0-9]+$/i)?.[0] || ({ MARKDOWN: '.md', TEXT: '.txt', HTML: '.html' }[document?.format?.toUpperCase() || '']);
    return extension && !title.toLowerCase().endsWith(extension.toLowerCase()) ? title + extension : title;
}
export function WorkflowCategoryBadge({ category }: { category: string }) {
    return <Tag className="shrink-0 wf-document-category" variant="status" tone="muted">{category}</Tag>;
}
export function WorkflowDocumentIcon({ document }: { document?: DocumentType }) {
    const kind = document?.kind === 'LINK' ? 'link' : document?.format?.toUpperCase() === 'HTML' || /\.html?$/i.test(document?.fileName || document?.name || '') ? 'html' : 'file';
    const Icon = kind === 'link' ? IconLink : kind === 'html' ? IconCode : IconFileText;
    return <span className={`wf-document-icon wf-document-icon-${kind}`} data-document-icon={kind}><Icon size={24} stroke={1.5} aria-hidden /></span>;
}
