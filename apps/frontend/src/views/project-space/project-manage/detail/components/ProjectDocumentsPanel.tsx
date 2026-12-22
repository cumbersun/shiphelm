import { documentFormat, MAX_COVER_BYTES } from '@/views/requirement-lifecycle/RequirementDocumentCover';
import { fetchPreviewText } from '@/components/GlobalPreviewModal/util';
import '@/ui/detailSectionActionButton.css';
/**
 * @file 项目文档：独立于描述附件，使用通用附件记录保存文档清单。
 */
import { useRef, useState } from 'react';
import { showNotification } from '@gate/gate-ui';
import { DangerConfirmDialog, InlineLoading } from '@/ui';
import { PopupMenu } from '@/ui/PopupMenu';
import { DocumentAddAction, isProjectLarkDocumentLink } from '@/views/requirement-lifecycle/RequirementDocumentAddAction';
import { openArtifactLink } from '@/views/requirement-lifecycle/artifactLinkUtils';
import { DocumentViewList, DocumentViewSkeleton, useDetailDocumentView } from '@/views/requirement-lifecycle/DetailDocumentView';
import { DetailDocumentCardContent } from '@/views/requirement-lifecycle/DetailDocumentCardContent';
import { RequirementMoreActionsIcon } from '@/views/requirement-lifecycle/RequirementMoreActionsIcon';
import { EmptyState } from '@/ui/EmptyState';
import {
    createAttachment,
    getAttachmentContentUrl,
    REQUIREMENT_ATTACHMENT_MAX_COUNT,
    useAttachmentsQuery,
    useDeleteAttachmentsMutation,
    type AttachmentItem,
} from '@/api/attachmentApi';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { showErrorToast } from '@/utils/errorToast';
import {
    isAllowedRequirementAttachmentFile,
    REQUIREMENT_ATTACHMENT_ACCEPT,
    REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES,
    REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB,
    REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION,
    resolveAttachmentFileName,
    resolveRequirementAttachmentKind,
} from '@/views/requirement-lifecycle/requirementAttachmentModel';
import { DetailSectionTitle } from './detailUi';

export const PROJECT_DOCUMENT_ENTITY_TYPE = 'project-document';
export const PROJECT_DOCUMENT_UPLOAD_CATEGORY = 'project-document';

function formatUploadedAt(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    const pad = (part: number) => String(part).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function ProjectDocumentsPanel({
    projectId,
    readOnly = false,
}: {
    projectId: string;
    readOnly?: boolean;
}) {
    const { listView, viewToggle } = useDetailDocumentView();
    const [collapsed, setCollapsed] = useState(false);
    const [uploading, setUploading] = useState(false);
    const [deletingId, setDeletingId] = useState<string | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<AttachmentItem | null>(null);
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const attachmentsQuery = useAttachmentsQuery(PROJECT_DOCUMENT_ENTITY_TYPE, projectId);
    const deleteMutation = useDeleteAttachmentsMutation(PROJECT_DOCUMENT_ENTITY_TYPE, projectId);
    const documents = attachmentsQuery.data?.list ?? [];
    const atLimit = documents.length >= REQUIREMENT_ATTACHMENT_MAX_COUNT;

    const openDocument = (document: AttachmentItem) => {
        if (isProjectLarkDocumentLink(document.fileUrl)) {
            openArtifactLink(document.fileUrl);
            return;
        }
        const fileName = resolveAttachmentFileName(document.fileUrl, document.fileName);
        // 压缩包无预览能力，交给浏览器下载。
        if (resolveRequirementAttachmentKind(fileName) === 'archive') {
            window.open(document.fileUrl, '_blank', 'noopener,noreferrer');
            return;
        }
        openPreviewModal({
            // 文本文档经同源预览接口读取；图片和视频继续使用对象地址，避免 content 接口把二进制拒绝为不支持格式。
            url: resolveRequirementAttachmentKind(fileName) === 'document'
                ? getAttachmentContentUrl(document.id)
                : document.fileUrl,
            fileName,
        });
    };

    const handleFilesSelected = async (files: FileList | null) => {
        if (!files || files.length === 0 || uploading || atLimit) return;

        const remaining = REQUIREMENT_ATTACHMENT_MAX_COUNT - documents.length;
        setUploading(true);
        let uploadedCount = 0;
        try {
            for (const file of Array.from(files).slice(0, remaining)) {
                if (!isAllowedRequirementAttachmentFile(file)) {
                    showNotification({ type: 'warning', message: `仅支持上传 ${REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION} 格式文件` });
                    continue;
                }
                if (file.size > REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES) {
                    showNotification({ type: 'warning', message: `单个文档不能超过 ${REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB} MiB` });
                    continue;
                }
                const uploaded = await uploadProjectMaterial(file, {
                    projectId,
                    category: PROJECT_DOCUMENT_UPLOAD_CATEGORY,
                    entityType: PROJECT_DOCUMENT_ENTITY_TYPE,
                    entityId: projectId,
                });
                await createAttachment({
                    entityType: PROJECT_DOCUMENT_ENTITY_TYPE,
                    entityId: projectId,
                    fileUrl: uploaded.url,
                    fileName: file.name,
                });
                uploadedCount += 1;
            }
            if (uploadedCount > 0) {
                await attachmentsQuery.refetch();
                showNotification({ type: 'success', message: uploadedCount > 1 ? `已上传 ${uploadedCount} 个文档` : '文档已上传' });
            }
        } catch (error) {
            showErrorToast(error, uploadedCount > 0 ? `已上传 ${uploadedCount} 个，后续文档上传失败` : '文档上传失败');
            if (uploadedCount > 0) await attachmentsQuery.refetch();
        } finally {
            setUploading(false);
            if (fileInputRef.current) fileInputRef.current.value = '';
        }
    };

    const handleDelete = async (document: AttachmentItem) => {
        setDeletingId(document.id);
        try {
            await deleteMutation.mutateAsync(document.id);
            showNotification({ type: 'success', message: '文档已删除' });
            setDeleteTarget((current) => (current?.id === document.id ? null : current));
        } catch (error) {
            showErrorToast(error, '删除文档失败');
        } finally {
            setDeletingId((current) => (current === document.id ? null : current));
        }
    };

    return (
        <>
            <section className="flex flex-col gap-4">
                <div className="flex h-8 items-center justify-between gap-4">
                    <DetailSectionTitle
                        collapsed={collapsed}
                        onToggleCollapse={() => setCollapsed((value) => !value)}
                        label="文档"
                        className="flex-1"
                    >
                        文档
                    </DetailSectionTitle>
                    <div className="flex items-center gap-1">
                        {viewToggle}
                        {!readOnly ? (
                            <>
                                <input
                                    ref={fileInputRef}
                                    type="file"
                                    multiple
                                    accept={REQUIREMENT_ATTACHMENT_ACCEPT}
                                    className="hidden"
                                    onChange={(event) => void handleFilesSelected(event.target.files)}
                                />
                                <DocumentAddAction
                                    projectLarkOnly
                                    embeddedPreview
                                    uploading={uploading}
                                    disabled={atLimit || !projectId || !attachmentsQuery.data || attachmentsQuery.isError}
                                    onUpload={() => fileInputRef.current?.click()}
                                    onCreated={() => attachmentsQuery.refetch()}
                                    createLink={(title, url) => createAttachment({
                                        entityType: PROJECT_DOCUMENT_ENTITY_TYPE,
                                        entityId: projectId,
                                        fileUrl: url,
                                        fileName: title || '飞书文档',
                                    })}
                                />
                            </>
                        ) : null}
                    </div>
                </div>
                {!collapsed && <div className="min-w-0">
                    {attachmentsQuery.isLoading ? <DocumentViewSkeleton listView={listView} /> : <>
                        {attachmentsQuery.isError && <div className="mx-[11px] flex items-center gap-3 py-2 text-[12px] text-[var(--color-text-text-secondary)]" role="status">
                            <span>文档加载失败</span>
                            <button type="button" className="detail-load-retry" disabled={attachmentsQuery.isFetching}
                                onClick={() => void attachmentsQuery.refetch()}>重试</button>
                        </div>}
                        {documents.length === 0 ? (
                            !attachmentsQuery.isError && <EmptyState variant="compact" label="暂无文档" className="mx-[11px]" />
                        ) : <DocumentViewList resetKey={projectId} listView={listView}>
                            {documents.map((document) => {
                                const name = resolveAttachmentFileName(document.fileUrl, document.fileName);
                                const deleting = deletingId === document.id;
                                const fullTime = formatUploadedAt(document.createdAt);
                                const isLink = isProjectLarkDocumentLink(document.fileUrl);
                                const openLabel = isLink ? '打开链接' : '预览';
                                return <article key={document.id} className="requirement-document-card" aria-label={name}>
                                    <div role="button" tabIndex={0} className="requirement-document-card-main requirement-document-card-content"
                                        aria-label={`${openLabel} ${name}`} aria-busy={deleting}
                                        onClick={() => openDocument(document)}
                                        onKeyDown={(event) => {
                                            if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
                                                event.preventDefault();
                                                openDocument(document);
                                            }
                                        }}>
                                        <DetailDocumentCardContent compactMeta listRow={listView} title={name} isLink={isLink}
                                            cover={isLink ? { sourceUrl: document.fileUrl } : { remote: { key: ['project-document-cover', projectId, document.id],
                                                load: () => fetchPreviewText(getAttachmentContentUrl(document.id), MAX_COVER_BYTES) } }}
                                            formatLabel={documentFormat(name, undefined, undefined, isLink, 'DOC')}
                                            displayTime={fullTime.match(/^\d{4}-/) ? fullTime.slice(5) : fullTime}
                                            fullTime={fullTime} dateTime={document.createdAt} />
                                    </div>
                                    {!readOnly && <div className="requirement-document-menu" onKeyDown={event => {
                                        // The menu renders in a portal; its Escape must not reach the parent drawer.
                                        if (event.key === 'Escape' && !event.currentTarget.contains(event.target as Node)) event.stopPropagation();
                                    }}>
                                        <PopupMenu>
                                            <PopupMenu.Trigger>
                                                <button type="button" className="requirement-document-more" aria-label={`更多操作：${name}`}>
                                                    {deleting ? <InlineLoading /> : <RequirementMoreActionsIcon size={16} />}
                                                </button>
                                            </PopupMenu.Trigger>
                                            <PopupMenu.Content align="end" styles={{ content: { zIndex: 1200 } }} menu={[
                                                { key: 'preview', label: openLabel, onClick: () => openDocument(document) },
                                                { key: 'delete', label: '删除', disabled: deleting, onClick: () => setDeleteTarget(document) },
                                            ]} />
                                        </PopupMenu>
                                    </div>}
                                </article>;
                            })}
                        </DocumentViewList>}
                    </>}
                </div>}

            </section>
            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                onOpenChange={(open) => {
                    if (!open && !deletingId) setDeleteTarget(null);
                }}
                title="删除文档"
                description={`确定删除文档「${deleteTarget ? resolveAttachmentFileName(deleteTarget.fileUrl, deleteTarget.fileName) : ''}」吗？`}
                loading={Boolean(deleteTarget && deletingId === deleteTarget.id)}
                zIndex={1700}
                onConfirm={() => {
                    if (deleteTarget) void handleDelete(deleteTarget);
                }}
            />
        </>
    );
}
