import { useCallback, useRef, useState } from 'react';
import { showNotification } from '@gate/gate-ui';
import { InlineDeleteConfirmTooltip, InlineLoading } from '@/ui';
import {
    createAttachment,
    getAttachmentContentUrl,
    REQUIREMENT_ATTACHMENT_ENTITY_TYPE,
    REQUIREMENT_ATTACHMENT_MAX_COUNT,
    REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY,
    useAttachmentsQuery,
    useDeleteAttachmentsMutation,
    type AttachmentItem,
} from '@/api/attachmentApi';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { showErrorToast } from '@/utils/errorToast';
import attachmentCloseIconUrl from '@/assets/svg/bug-attachment-close.svg';
import attachmentVideoIconUrl from '@/assets/svg/bug-attachment-video.svg';
import {
    isAllowedRequirementAttachmentFile,
    REQUIREMENT_ATTACHMENT_ACCEPT,
    REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES,
    REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB,
    REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION,
    resolveAttachmentFileName,
    resolveRequirementAttachmentKind,
    resolveRequirementAttachmentInlinePreviewKind,
    supportsRequirementAttachmentInlinePreview,
} from './requirementAttachmentModel';
import { RequirementDocumentIcon } from './RequirementDocumentIcon';
import { RequirementAttachmentUploadButton } from './RequirementAttachmentUploadButton';
import './requirementDescriptionAttachments.css';


function AttachmentChip({
    name,
    kind,
    canRemove,
    removing,
    active,
    deleteConfirmOpen,
    onOpen,
    onDeleteConfirmOpenChange,
    onRemove,
}: {
    name: string;
    kind: ReturnType<typeof resolveRequirementAttachmentKind>;
    canRemove: boolean;
    removing?: boolean;
    active?: boolean;
    deleteConfirmOpen?: boolean;
    onOpen?: () => void;
    onDeleteConfirmOpenChange?: (open: boolean) => void;
    onRemove?: () => void;
}) {
    return (
        <span
            className="requirement-description-attachment inline-flex max-w-full shrink-0 items-center gap-1 rounded-full border-0 px-2 py-[5px]"
            data-active={active || undefined}
        >
            <button
                type="button"
                className="flex min-w-0 cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-left no-underline"
                title={name}
                onClick={onOpen}
            >
                <span className="flex size-4 shrink-0 items-center justify-center overflow-hidden" aria-hidden>
                    {kind === 'video' ? (
                        <img src={attachmentVideoIconUrl} alt="" className="h-[10.534px] w-[13.201px] opacity-50" />
                    ) : (
                        <RequirementDocumentIcon className="text-[var(--color-text-text-secondary,#84888c)]" />
                    )}
                </span>
                <span className="min-w-0 max-w-[260px] truncate text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]">
                    {name}
                </span>
            </button>
            {canRemove ? (
                <InlineDeleteConfirmTooltip
                    opened={Boolean(deleteConfirmOpen)}
                    onOpenChange={(open) => onDeleteConfirmOpenChange?.(open)}
                    loading={removing}
                    onConfirm={() => onRemove?.()}
                >
                    <button
                        type="button"
                        className="requirement-description-attachment-remove flex size-3 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 disabled:cursor-not-allowed"
                        aria-busy={Boolean(removing)}
                        aria-label={`移除 ${name}`}
                        disabled={removing}
                        onClick={(event) => {
                            event.preventDefault();
                            event.stopPropagation();
                            onDeleteConfirmOpenChange?.(!deleteConfirmOpen);
                        }}
                    >
                        {removing ? <InlineLoading size={8} /> : <img src={attachmentCloseIconUrl} alt="" aria-hidden className="h-[8.064px] w-[8.061px]" />}
                    </button>
                </InlineDeleteConfirmTooltip>
            ) : null}
        </span>
    );
}

export interface RequirementDescriptionAttachmentsProps {
    entityId?: string;
    /** 兼容需求详情页的历史属性名。 */
    requirementId?: string;
    projectId?: string;
    readOnly?: boolean;
    entityType?: string;
    uploadCategory?: string;
    /** 项目附件尚未开放 /content 代理时，使用物料上传返回的公开地址预览。 */
    useAttachmentContentEndpoint?: boolean;
}

export function RequirementDescriptionAttachments({
    entityId,
    requirementId,
    projectId,
    readOnly = false,
    entityType = REQUIREMENT_ATTACHMENT_ENTITY_TYPE,
    uploadCategory = REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY,
    useAttachmentContentEndpoint = true,
}: RequirementDescriptionAttachmentsProps) {
    const resolvedEntityId = entityId ?? requirementId ?? '';
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const deletingIdsRef = useRef<Set<string>>(new Set());
    const [uploadingGuard, setUploadingGuard] = useState(false);
    const [deletingId, setDeletingId] = useState<string | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<AttachmentItem | null>(null);
    const attachmentsQuery = useAttachmentsQuery(entityType, resolvedEntityId);
    const deleteMutation = useDeleteAttachmentsMutation(entityType, resolvedEntityId);
    const attachments = attachmentsQuery.data?.list ?? [];
    const uploading = uploadingGuard;
    const atLimit = attachments.length >= REQUIREMENT_ATTACHMENT_MAX_COUNT;
    const canUpload = !readOnly && Boolean(resolvedEntityId) && !atLimit;

    const openAttachment = useCallback((attachment: AttachmentItem) => {
        const fileUrl = attachment.fileUrl?.trim();
        if (!fileUrl) return;

        const fileName = resolveAttachmentFileName(fileUrl, attachment.fileName);
        if (resolveRequirementAttachmentKind(fileUrl) === 'document') {
            openPreviewModal({
                url: useAttachmentContentEndpoint ? getAttachmentContentUrl(attachment.id) : fileUrl,
                fileName,
            });
            return;
        }
        if (!supportsRequirementAttachmentInlinePreview(fileUrl)) {
            window.open(fileUrl, '_blank', 'noopener,noreferrer');
            return;
        }

        const previewKind = resolveRequirementAttachmentInlinePreviewKind(fileUrl);
        if (!previewKind) {
            window.open(fileUrl, '_blank', 'noopener,noreferrer');
            return;
        }

        openPreviewModal({
            url: fileUrl,
            fileName,
            kind: previewKind,
        });
    }, [useAttachmentContentEndpoint]);

    const handleRemove = async (attachment: AttachmentItem) => {
        if (deletingIdsRef.current.has(attachment.id)) return;
        deletingIdsRef.current.add(attachment.id);
        setDeletingId(attachment.id);
        try {
            await deleteMutation.mutateAsync(attachment.id);
            showNotification({ type: 'success', message: '附件已删除' });
            setDeleteTarget((current) => (current?.id === attachment.id ? null : current));
        } catch (error) {
            showErrorToast(error, '删除附件失败');
        } finally {
            deletingIdsRef.current.delete(attachment.id);
            setDeletingId((current) => (current === attachment.id ? null : current));
        }
    };

    const handleFilesSelected = async (files: FileList | null) => {
        if (!files || files.length === 0 || !canUpload) return;

        const selected = Array.from(files);
        const remaining = REQUIREMENT_ATTACHMENT_MAX_COUNT - attachments.length;
        if (remaining <= 0) {
            showNotification({ type: 'warning', message: `最多上传 ${REQUIREMENT_ATTACHMENT_MAX_COUNT} 个附件` });
            return;
        }

        setUploadingGuard(true);
        let successCount = 0;
        try {
            for (const file of selected.slice(0, remaining)) {
                if (!isAllowedRequirementAttachmentFile(file)) {
                    showNotification({
                        type: 'warning',
                        message: `仅支持上传 ${REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION} 格式文件`,
                    });
                    continue;
                }
                if (file.size > REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES) {
                    showNotification({ type: 'warning', message: `单个附件不能超过 ${REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB} MiB` });
                    continue;
                }
                const uploaded = await uploadProjectMaterial(file, {
                    projectId,
                    category: uploadCategory,
                    entityType,
                    entityId: resolvedEntityId,
                });
                await createAttachment({
                    entityType,
                    entityId: resolvedEntityId,
                    fileUrl: uploaded.url,
                    fileName: file.name,
                });
                successCount += 1;
            }
            if (successCount > 0) {
                await attachmentsQuery.refetch();
                showNotification({
                    type: 'success',
                    message: successCount > 1 ? `已上传 ${successCount} 个附件` : '附件已上传',
                });
            }
        } catch (error) {
            showErrorToast(error, successCount > 0 ? `已上传 ${successCount} 个，后续附件上传失败` : '附件上传失败');
            if (successCount > 0) await attachmentsQuery.refetch();
        } finally {
            setUploadingGuard(false);
            if (fileInputRef.current) fileInputRef.current.value = '';
        }
    };

    if (readOnly && attachments.length === 0 && !attachmentsQuery.isLoading) {
        return null;
    }

    return (
        <>
            <div className="detail-description-attachments flex flex-col gap-2">
                {attachmentsQuery.isLoading ? (
                <div className="flex items-center gap-2 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                    <InlineLoading />
                    <span>正在加载附件…</span>
                </div>
            ) : attachments.length > 0 ? (
                <div className="flex flex-wrap items-center gap-2">
                    {attachments.map((attachment) => {
                        const name = resolveAttachmentFileName(attachment.fileUrl, attachment.fileName);
                        return (
                            <AttachmentChip
                                key={attachment.id}
                                name={name}
                                kind={resolveRequirementAttachmentKind(attachment.fileUrl)}
                                canRemove={!readOnly}
                                removing={deletingId === attachment.id}
                                onOpen={() => openAttachment(attachment)}
                                deleteConfirmOpen={deleteTarget?.id === attachment.id}
                                onDeleteConfirmOpenChange={(open) => setDeleteTarget(open ? attachment : null)}
                                onRemove={() => void handleRemove(attachment)}
                            />
                        );
                    })}
                </div>
                ) : null}

                {!readOnly ? (
                <>
                    <input
                        ref={fileInputRef}
                        type="file"
                        multiple
                        accept={REQUIREMENT_ATTACHMENT_ACCEPT}
                        className="hidden"
                        onChange={(event) => {
                            void handleFilesSelected(event.target.files);
                        }}
                    />
                    <RequirementAttachmentUploadButton
                        atLimit={atLimit}
                        uploading={uploading}
                        disabled={!canUpload || uploading}
                        onClick={() => fileInputRef.current?.click()}
                    />
                </>
                ) : null}
            </div>
        </>
    );
}
