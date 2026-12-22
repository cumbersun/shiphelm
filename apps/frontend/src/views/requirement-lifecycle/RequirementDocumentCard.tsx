import { InlineLoading } from '@/ui/InlineLoading';
import { PopupMenu } from '@/ui/PopupMenu';
import { IconEye, IconExternalLink, IconPencil, IconTrash } from '@/ui/icons';
import '@/ui/DetailHeaderActions/style.css';
import { DetailDocumentCardContent } from './DetailDocumentCardContent';
import { RequirementMoreActionsIcon } from './RequirementMoreActionsIcon';
import { isArtifactLinkEntry } from './artifactLinkUtils';
import {
    resolveWorkItemArtifactName, resolveWorkItemArtifactId, resolveWorkItemArtifactProducerName,
    resolveWorkItemArtifactProducerAvatar, resolveWorkItemArtifactProducerUserKey,
    resolveWorkItemArtifactDisplayTime, resolveWorkItemArtifactFormatBadge,
    type DocumentEntry,
} from './taskManagementDocuments';
import { documentFormat, requirementArtifactCover } from './RequirementDocumentCover';
import './requirementDocumentCard.css';

export function RequirementDocumentCard({ entry, reqId, showCardMeta, listRow = false, loading, canDelete, canEdit = false, deleting, onOpenPreview, onEdit, onDelete }: {
    reqId?: string;
    listRow?: boolean;
    entry: DocumentEntry;
    showCardMeta: boolean;
    loading: boolean;
    canDelete: boolean;
    canEdit?: boolean;
    deleting: boolean;
    onOpenPreview: (entry: DocumentEntry) => void;
    onEdit?: (entry: DocumentEntry) => void;
    onDelete: (entry: DocumentEntry) => void;
}) {
    const { artifact, workItem } = entry;
    const title = resolveWorkItemArtifactName(artifact);
    const producerName = resolveWorkItemArtifactProducerName(artifact, workItem);
    const displayTime = resolveWorkItemArtifactDisplayTime(artifact, workItem, 'compact');
    const fullTime = resolveWorkItemArtifactDisplayTime(artifact, workItem, 'full');
    const isLink = isArtifactLinkEntry(artifact);
    const format = documentFormat(artifact.fileName || title, artifact.format, artifact.mimeType || artifact.mime_type,
        isLink, resolveWorkItemArtifactFormatBadge(artifact));
    return (
        <article className="requirement-document-card" aria-label={title}>
            <div role={isLink ? 'link' : 'button'} tabIndex={0} className="requirement-document-card-main requirement-document-card-content"
                aria-label={`${isLink ? '打开链接' : '预览'} ${title}`} aria-busy={loading || deleting}
                onClick={() => onOpenPreview(entry)}
                onKeyDown={(event) => {
                    if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
                        event.preventDefault(); onOpenPreview(entry);
                    }
                }}>
                <DetailDocumentCardContent
                    listRow={listRow}
                    cover={requirementArtifactCover(reqId, resolveWorkItemArtifactId(artifact), artifact)}
                    compactMeta
                    title={title}
                    formatLabel={format}
                    isLink={isLink}
                    contextLabel={showCardMeta ? entry.cardTitle : undefined}
                    producerName={producerName}
                    avatarUrl={resolveWorkItemArtifactProducerAvatar(artifact, workItem) || undefined}
                    userKey={resolveWorkItemArtifactProducerUserKey(artifact, workItem) || undefined}
                    displayTime={displayTime}
                    fullTime={fullTime}
                />
            </div>
            <div className="requirement-document-menu">
                <PopupMenu>
                    <PopupMenu.Trigger>
                        <button type="button" className="requirement-document-more" aria-label={`更多操作：${title}`}>
                            {deleting ? <InlineLoading /> : <RequirementMoreActionsIcon size={16} />}
                        </button>
                    </PopupMenu.Trigger>
                    <PopupMenu.Content size="md" align="end" styles={{ content: { zIndex: 1200 } }}
                        classNames={{ content: 'detail-header-menu', item: 'detail-header-menu-item' }} menu={[
                        { key: 'preview', label: isLink ? '打开链接' : '预览', icon: isLink ? <IconExternalLink size={16} stroke={1.5} aria-hidden /> : <IconEye size={16} stroke={1.5} aria-hidden />, onClick: () => onOpenPreview(entry) },
                        ...(canEdit && onEdit && !isLink ? [{ key: 'edit', label: '编辑正文', icon: <IconPencil size={16} stroke={1.5} aria-hidden />, onClick: () => onEdit(entry) }] : []),
                        ...(canDelete ? [{ key: 'delete', label: <span className="text-[var(--color-text-text-error)]">删除</span>, icon: <IconTrash size={16} stroke={1.5} aria-hidden className="text-[var(--color-text-text-error)]" />, disabled: deleting, onClick: () => onDelete(entry) }] : []),
                    ]} />
                </PopupMenu>
            </div>
        </article>
    );
}
