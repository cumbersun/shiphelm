import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { DetailDocumentCardContent } from './DetailDocumentCardContent';
import { DocumentViewList, DocumentViewSkeleton, useDetailDocumentView } from '@/views/requirement-lifecycle/DetailDocumentView';
import { showNotification } from '@gate/gate-ui';
import {
    useDeleteRequirementArtifactMutation,
    useDeleteRequirementDocumentMutation,
    usePatchRequirementArtifactMutation,
    useRequirementArtifactsQuery,
    useUploadRequirementArtifactMutation,
} from '@/api/requirementApi';
import { useRequirementAcceptanceReportsQuery, type AcceptanceReportDocument } from '@/api/acceptanceReportApi';
import { useRequirementDocumentWorkItemsQuery } from '@/api/workItemsApi';
import { ArtifactPreviewModal, ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX } from '@/components/ArtifactPreviewModal';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { ArtifactPreviewSource } from '@/utils/artifactMarkdown';
import {
    getRequirementArtifactFileName,
    getRequirementArtifactMimeType,
    useRequirementArtifactContent,
} from '@/hooks/useRequirementArtifactContent';
import { isArtifactPreviewSupported } from '@/utils/artifactMarkdown';
import { showErrorToast } from '@/utils/errorToast';
import { RequirementConfirmDialogV5 } from './RequirementConfirmDialogV5';
import type { WorkItemArtifact } from '@/types/requirementWorkflow';
import { DocumentPreviewSkeleton } from '@/ui/ContentSkeletons';
import { RequirementDetailV5Section } from './RequirementDetailV5Layout';
import { RequirementDocumentCard } from './RequirementDocumentCard';
import { EmptyState } from '@/ui/EmptyState';
import { RequirementDocumentAddAction } from './RequirementDocumentAddAction';
import {
    ARTIFACT_UPLOAD_ACCEPT,
    ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION,
    MAX_ARTIFACT_UPLOAD_SIZE_BYTES,
    getArtifactUploadFormat,
    isAllowedArtifactUploadFile,
} from './artifactUpload';
import { isArtifactLinkEntry, openArtifactLink } from './artifactLinkUtils';
import { canEditArtifactBody, getArtifactPreviewFormat } from './execution-panel/utils';
import {
    buildWorkItemFinalDocumentEntries,
    canCurrentUserDeleteWorkItemArtifact,
    getWorkItemArtifactPreviewResolveOptions,
    isCurrentUserWorkItemArtifactProducer,
    resolveWorkItemArtifactDeleteTarget,
    resolveWorkItemArtifactId,
    resolveWorkItemArtifactName,
    resolveWorkItemDocumentEntryKey,
    formatWorkItemArtifactTime,
    type DocumentEntry,
} from './taskManagementDocuments';

interface RequirementDocumentsPanelV5Props {
    reqId: string;
    enabled?: boolean;
    embeddedPreview?: boolean;
    readOnly?: boolean;
    onOpenAcceptanceReport?: (workItemId: string) => void;
}

function acceptanceEnvironmentLabel(environment: AcceptanceReportDocument['environment']) {
    return ({ test: '测试', pre_release: '预发', production: '生产' } as const)[environment];
}

function AcceptanceReportDocumentCard({ report, listRow, onOpen }: { report: AcceptanceReportDocument; listRow: boolean; onOpen: () => void }) {
    const title = report.environment === 'production' ? report.title : `${report.title} · ${acceptanceEnvironmentLabel(report.environment)}`;
    const submittedAt = formatWorkItemArtifactTime(report.lastSubmittedAt, 'compact');
    return (
        <article className="requirement-document-card" aria-label={title}>
            <button type="button" className="requirement-document-card-main requirement-document-card-content border-0 bg-transparent text-left"
                aria-label={`打开验收报告 ${title}`} onClick={onOpen}>
                <DetailDocumentCardContent compactMeta listRow={listRow} title={title} formatLabel="验收报告"
                    contextLabel={report.environment === 'production' ? '验收完成' : acceptanceEnvironmentLabel(report.environment)}
                    displayTime={submittedAt} dateTime={report.lastSubmittedAt} />
            </button>
        </article>
    );
}

function toArtifactPreviewFile(artifact: WorkItemArtifact) {
    const name = resolveWorkItemArtifactName(artifact);
    return {
        artifactId: resolveWorkItemArtifactId(artifact),
        name,
        fileName: artifact.fileName || name,
        body: artifact.body,
        format: artifact.format,
        mimeType: artifact.mimeType,
        mime_type: artifact.mime_type,
        source_url: artifact.source_url,
    };
}

export function RequirementDocumentsPanelV5({
    reqId,
    enabled = true,
    embeddedPreview = false,
    readOnly = false,
    onOpenAcceptanceReport,
}: RequirementDocumentsPanelV5Props) {
    const currentUser = useCurrentUserStore((state) => state.user);
    const isSuperAdmin = currentUser?.is_super_admin === true;
    const [collapsed, setCollapsed] = useState(false);
    const { listView, viewToggle } = useDetailDocumentView();
    const [uploading, setUploading] = useState(false);
    const uploadInputRef = useRef<HTMLInputElement>(null);
    const [deleteTarget, setDeleteTarget] = useState<DocumentEntry | null>(null);
    const [deletingEntryKey, setDeletingEntryKey] = useState<string | null>(null);
    const [previewTarget, setPreviewTarget] = useState<{
        entry: DocumentEntry;
        previewKey: string;
        artifactId: string;
        title: string;
        canEditContent: boolean;
        editing: boolean;
        fileName: string;
        body: string;
        format?: string;
        mimeType?: string;
        previewSource: ArtifactPreviewSource;
        loading?: boolean;
        error?: string;
    } | null>(null);

    const workItemsQuery = useRequirementDocumentWorkItemsQuery(reqId, enabled);
    useEffect(() => {
        if (workItemsQuery.hasNextPage && !workItemsQuery.isFetchingNextPage && !workItemsQuery.isError) {
            void workItemsQuery.fetchNextPage();
        }
    }, [workItemsQuery.hasNextPage, workItemsQuery.isFetchingNextPage, workItemsQuery.isError, workItemsQuery.fetchNextPage]);
    const deleteDocumentMutation = useDeleteRequirementDocumentMutation(reqId);
    const deleteArtifactMutation = useDeleteRequirementArtifactMutation(reqId);
    const uploadMutation = useUploadRequirementArtifactMutation(reqId);
    const patchArtifactMutation = usePatchRequirementArtifactMutation(reqId);
    const requirementDocumentsQuery = useRequirementArtifactsQuery(reqId, { scope: 'requirement' }, { enabled });
    const acceptanceReportsQuery = useRequirementAcceptanceReportsQuery(reqId, enabled);
    const canUpload = !readOnly && requirementDocumentsQuery.data?.canUpload === true;
    const { resolveArtifactFile, isArtifactContentLoading, putArtifactContent } = useRequirementArtifactContent(reqId);

    // 正文编辑沿用现有规则（canEditArtifactBody）：仅 md / 纯文本，且为生成人本人；保存走产物接口，缺 artifactId 的不开放。
    const canEditEntry = useCallback((entry: DocumentEntry) => {
        if (readOnly || isArtifactLinkEntry(entry.artifact)) return false;
        const file = toArtifactPreviewFile(entry.artifact);
        if (!file.artifactId?.trim()) return false;
        return canEditArtifactBody(
            { ...file, body: file.body ?? '', previewSource: entry.artifact.previewSource === 'document' ? 'document' : 'task-result' },
            isCurrentUserWorkItemArtifactProducer(entry.artifact, entry.workItem, currentUser),
        );
    }, [currentUser, readOnly]);

    const documentEntries = useMemo(() => {
        const requirementEntries: DocumentEntry[] = (requirementDocumentsQuery.data?.artifacts ?? []).map((artifact) => ({
            artifact: {
                artifactId: artifact.artifactId || artifact.id,
                title: artifact.name,
                fileName: artifact.fileName,
                format: artifact.format,
                mimeType: artifact.mimeType,
                sizeBytes: artifact.sizeBytes,
                body: artifact.body,
                source_url: artifact.source_url,
                previewSource: artifact.previewSource,
                producer: artifact.producer,
                createdAt: artifact.createdAt ? artifact.createdAt * 1000 : undefined,
                updatedAt: artifact.updatedAt ? artifact.updatedAt * 1000 : undefined,
            },
            cardId: 'requirement',
        }));
        const workItems = workItemsQuery.data?.pages.flatMap((page) => page.items) ?? [];
        return [...requirementEntries, ...buildWorkItemFinalDocumentEntries(workItems)];
    }, [requirementDocumentsQuery.data?.artifacts, workItemsQuery.data?.pages]);
    const acceptanceReports = acceptanceReportsQuery.data?.reports ?? [];

    const handleUpload = useCallback(async (files: FileList | null) => {
        if (!files || files.length === 0 || !canUpload || uploading) return;
        const selected = Array.from(files);
        const allowed = selected.filter(isAllowedArtifactUploadFile);
        const uploadable = allowed.filter((file) => file.size <= MAX_ARTIFACT_UPLOAD_SIZE_BYTES);
        const skippedUnsupported = selected.length - allowed.length;
        const skippedOversized = allowed.length - uploadable.length;
        if (uploadable.length === 0) {
            showNotification({ type: 'warning', message: skippedOversized > 0
                ? '文档不能超过 100 MiB'
                : `仅支持上传 ${ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION} 格式文件` });
            return;
        }
        setUploading(true);
        let successCount = 0;
        try {
            for (const file of uploadable) {
                await uploadMutation.mutateAsync({
                    file, title: file.name, format: getArtifactUploadFormat(file.name), artifactType: 'FINAL',
                });
                successCount += 1;
            }
            await requirementDocumentsQuery.refetch();
            const skipped = [
                skippedUnsupported > 0 ? `${skippedUnsupported} 个格式不符` : '',
                skippedOversized > 0 ? `${skippedOversized} 个超过 100 MiB` : '',
            ].filter(Boolean).join('、');
            showNotification({ type: 'success', message: skipped
                ? `已上传 ${successCount} 个文档，已跳过${skipped}`
                : `已上传 ${successCount} 个文档` });
        } catch (error) {
            showErrorToast(error, successCount > 0 ? `已上传 ${successCount} 个，后续文件上传失败` : '文档上传失败');
            if (successCount > 0) await requirementDocumentsQuery.refetch();
        } finally {
            setUploading(false);
            if (uploadInputRef.current) uploadInputRef.current.value = '';
        }
    }, [canUpload, uploading, uploadMutation, requirementDocumentsQuery]);

    const openPreview = useCallback(async (entry: DocumentEntry, editing = false) => {
        const artifact = entry.artifact;
        const file = toArtifactPreviewFile(artifact);
        const previewKey = resolveWorkItemDocumentEntryKey(entry);
        const fileName = getRequirementArtifactFileName(file);
        const mimeType = getRequirementArtifactMimeType(file);
        const previewSource: ArtifactPreviewSource = artifact.previewSource === 'document' ? 'document' : 'task-result';
        const previewSupported = isArtifactPreviewSupported(fileName, {
            previewSource,
            format: artifact.format,
            mimeType,
        });
        const artifactId = file.artifactId?.trim() ?? '';

        // LINK 产物没有存储对象，直接跳转而非拉取 content。
        if (isArtifactLinkEntry(file)) {
            if (!openArtifactLink(file.source_url ?? '')) {
                showNotification({ type: 'warning', message: '链接地址无效' });
            }
            return;
        }

        const canEditContent = canEditEntry(entry);
        if (editing && !canEditContent) return;
        setPreviewTarget({
            entry,
            previewKey,
            artifactId,
            title: file.name,
            canEditContent,
            editing,
            fileName,
            body: previewSupported && !artifactId ? file.body ?? '' : '',
            format: artifact.format,
            mimeType,
            previewSource,
            loading: previewSupported && Boolean(artifactId),
        });

        // 无 artifactId 时没有远程内容可加载（本地内联 body 在 unsupported 场景也拿不到）。
        if (!artifactId) return;

        try {
            const resolved = await resolveArtifactFile(file, getWorkItemArtifactPreviewResolveOptions());
            setPreviewTarget((current) => (
                current?.previewKey === previewKey
                    ? { ...current, ...resolved, previewSource, loading: false }
                    : current
            ));
        } catch (error) {
            setPreviewTarget((current) => (
                current?.previewKey === previewKey
                    ? { ...current, loading: false, error: '文件内容加载失败' }
                    : current
            ));
            showErrorToast(error, '文件内容加载失败');
        }
    }, [canEditEntry, resolveArtifactFile]);

    const handleSaveBody = useCallback(async (body: string) => {
        const target = previewTarget;
        if (!target?.canEditContent || !target.artifactId) throw new Error('当前文档暂不支持在线编辑');
        const format = getArtifactPreviewFormat(target.fileName, target);
        const response = await patchArtifactMutation.mutateAsync({
            artifactId: target.artifactId, content: body, format, title: target.title || target.fileName,
        });
        const next = {
            fileName: response.file_name || target.fileName,
            format: response.format || format,
            mimeType: response.mime_type || target.mimeType,
        };
        // 更新内容缓存，再次预览时直接展示新正文。
        putArtifactContent(target.artifactId, {
            artifactId: target.artifactId, ...next, sizeBytes: response.size_bytes, encoding: 'utf-8', content: body,
        });
        setPreviewTarget((current) => (
            current?.previewKey === target.previewKey ? { ...current, ...next, body } : current
        ));
        await Promise.allSettled([workItemsQuery.refetch(), requirementDocumentsQuery.refetch()]);
    }, [patchArtifactMutation, previewTarget, putArtifactContent, workItemsQuery, requirementDocumentsQuery]);

    const handleDeleteDocument = useCallback((entry: DocumentEntry) => {
        if (readOnly) return;
        const { artifact, workItem } = entry;
        if (!canCurrentUserDeleteWorkItemArtifact(artifact, workItem, currentUser, isSuperAdmin)) {
            return;
        }
        const { artifactId, documentId } = resolveWorkItemArtifactDeleteTarget(artifact);
        if (!artifactId && !documentId) {
            showNotification({ type: 'warning', message: '缺少文档 ID，无法删除' });
            return;
        }
        setDeleteTarget(entry);
    }, [currentUser, isSuperAdmin, readOnly]);

    const handleConfirmDeleteDocument = useCallback(async () => {
        if (!deleteTarget) return;
        const { artifact } = deleteTarget;
        const entryKey = resolveWorkItemDocumentEntryKey(deleteTarget);
        const { artifactId, documentId } = resolveWorkItemArtifactDeleteTarget(artifact);
        if (!artifactId && !documentId) {
            showNotification({ type: 'warning', message: '缺少文档 ID，无法删除' });
            return;
        }

        setDeletingEntryKey(entryKey);
        try {
            if (artifactId) {
                await deleteArtifactMutation.mutateAsync(artifactId);
                showNotification({ type: 'success', message: '文档已删除' });
            } else if (documentId) {
                await deleteDocumentMutation.mutateAsync(documentId);
                showNotification({ type: 'success', message: '文档已删除' });
            }
            setPreviewTarget((current) => (
                current?.previewKey === entryKey ? null : current
            ));
            setDeleteTarget(null);
            await workItemsQuery.refetch();
            await requirementDocumentsQuery.refetch();
        } catch (error) {
            showErrorToast(error, '文档删除失败');
        } finally {
            setDeletingEntryKey(null);
        }
    }, [
        deleteArtifactMutation,
        deleteDocumentMutation,
        deleteTarget,
        workItemsQuery,
        requirementDocumentsQuery,
    ]);

    const hasDocuments = documentEntries.length > 0 || acceptanceReports.length > 0;
    const loadingDocuments = workItemsQuery.isLoading || workItemsQuery.isFetchingNextPage
        || requirementDocumentsQuery.isLoading || acceptanceReportsQuery.isLoading;

    const renderDocument = (entry: DocumentEntry) => {
        const entryKey = resolveWorkItemDocumentEntryKey(entry);
        return <RequirementDocumentCard
            key={entryKey}
            reqId={reqId}
            entry={entry}
            listRow={listView}
            showCardMeta
            loading={isArtifactContentLoading(entry.artifact.artifactId)}
            canDelete={!readOnly && canCurrentUserDeleteWorkItemArtifact(
                entry.artifact, entry.workItem, currentUser, isSuperAdmin,
            )}
            canEdit={canEditEntry(entry)}
            deleting={deletingEntryKey === entryKey}
            onOpenPreview={openPreview}
            onEdit={(target) => void openPreview(target, true)}
            onDelete={handleDeleteDocument}
        />;
    };

    return (
        <>
            <RequirementDetailV5Section
                title="文档"
                dataNodeId="1221:131342"
                collapsed={collapsed}
                collapseLabel="文档"
                onToggleCollapse={() => setCollapsed((value) => !value)}
                actions={<>
                    {viewToggle}
                    {canUpload && <>
                        <input ref={uploadInputRef} type="file" className="hidden" accept={ARTIFACT_UPLOAD_ACCEPT}
                            multiple aria-label="选择要上传的需求文档"
                            onChange={(event) => void handleUpload(event.target.files)} />
                        <RequirementDocumentAddAction reqId={reqId} uploading={uploading}
                            onUpload={() => uploadInputRef.current?.click()}
                            onCreated={() => requirementDocumentsQuery.refetch()}
                            embeddedPreview={embeddedPreview} />
                    </>}
                </>}
            >
                <CollapsibleSectionBody collapsed={collapsed}>
                {loadingDocuments && !hasDocuments ? (
                    <DocumentViewSkeleton listView={listView} />
                ) : workItemsQuery.isError || requirementDocumentsQuery.isError || acceptanceReportsQuery.isError ? (
                    <div className="rounded-xl bg-[var(--app-status-terminated-bg)] px-4 py-6 text-center text-[13px] text-[var(--app-status-terminated-text)]">
                        文档加载失败
                    </div>
                ) : !hasDocuments ? (
                    <div className="requirement-documents-empty">
                        <EmptyState variant="compact" label="暂无文档" />
                    </div>
                ) : (
                    <DocumentViewList resetKey={reqId} listView={listView}>
                        {acceptanceReports.map((report) => (
                            <AcceptanceReportDocumentCard key={`acceptance:${report.id}`} report={report} listRow={listView}
                                onOpen={() => onOpenAcceptanceReport?.(report.workItemId)} />
                        ))}
                        {documentEntries.map(renderDocument)}
                    </DocumentViewList>
                )}
                </CollapsibleSectionBody>
            </RequirementDetailV5Section>

            {previewTarget ? (
                <ArtifactPreviewModal
                    open
                    fileName={previewTarget.fileName}
                    body={previewTarget.body}
                    format={previewTarget.format}
                    mimeType={previewTarget.mimeType}
                    loading={previewTarget.loading}
                    loadingContent={<DocumentPreviewSkeleton />}
                    error={previewTarget.error}
                    onRetry={() => void openPreview(previewTarget.entry, previewTarget.editing)}
                    previewSource={previewTarget.previewSource}
                    canEditContent={previewTarget.canEditContent}
                    startInEditMode={previewTarget.editing}
                    saving={patchArtifactMutation.isPending}
                    onSave={handleSaveBody}

                    zIndex={embeddedPreview ? ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX : undefined}
                    onClose={() => setPreviewTarget(null)}
                />
            ) : null}

            <RequirementConfirmDialogV5
                open={Boolean(deleteTarget)}
                onOpenChange={(open) => {
                    if (!open && !deletingEntryKey) setDeleteTarget(null);
                }}
                title={deleteTarget && isArtifactLinkEntry(deleteTarget.artifact) ? '确认删除链接' : '确认删除文档'}
                description={
                    deleteTarget
                        ? `确认删除「${resolveWorkItemArtifactName(deleteTarget.artifact)}」？删除后不可恢复。`
                        : ''
                }
                confirmText="删除"
                cancelText="取消"
                loading={Boolean(deletingEntryKey)}
                onConfirm={() => void handleConfirmDeleteDocument()}
                zIndex={embeddedPreview ? ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX : undefined}
            />
        </>
    );
}
