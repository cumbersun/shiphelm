import { DocumentPreviewSkeleton } from '@/ui/ContentSkeletons';
import { documentFormat } from '@/views/requirement-lifecycle/RequirementDocumentCover';
import '@/ui/detailSectionActionButton.css';
import '@/views/requirement-lifecycle/requirementDocumentCard.css';
import { useMemo, useRef, useState } from 'react';
import { IconPlus } from '@/ui/icons';
import { Button, Input, Modal, showNotification } from '@gate/gate-ui';
import dayjs from 'dayjs';
import {
    getBugDocumentContent,
    useBugDocumentsQuery,
    useCreateBugDocumentLinkMutation,
    useDeleteBugDocumentMutation,
    useUploadBugDocumentMutation,
    type BugDocument,
} from '@/api/bugApi';
import { useUsersQuery } from '@/api/requirementApi';
import { ArtifactPreviewModal } from '@/components/ArtifactPreviewModal';
import { showErrorToast } from '@/utils/errorToast';
import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';
import { DangerConfirmDialog, InlineLoading, PopupMenu, SectionHeaderTitle } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { DocumentViewList, DocumentViewSkeleton, useDetailDocumentView } from '@/views/requirement-lifecycle/DetailDocumentView';
import { DetailDocumentCardContent } from '@/views/requirement-lifecycle/DetailDocumentCardContent';
import { RequirementMoreActionsIcon } from '@/views/requirement-lifecycle/RequirementMoreActionsIcon';
import {
    ARTIFACT_UPLOAD_ACCEPT,
    ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION,
    MAX_ARTIFACT_UPLOAD_SIZE_BYTES,
    getArtifactUploadFormat,
    isAllowedArtifactUploadFile,
} from '@/views/requirement-lifecycle/artifactUpload';
import { resolveWorkItemArtifactFormatBadge } from '@/views/requirement-lifecycle/taskManagementDocuments';
import { validateArtifactLinkURL } from '@/views/requirement-lifecycle/work-item-execution-v5/artifactLinkValidation';

function FileDocIcon() {
    return (
        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path
                d="M12.0168 2.17008C12.1838 2.18623 12.3414 2.25805 12.4635 2.37516L14.4077 4.23877L16.3527 6.10319C16.5001 6.24462 16.5838 6.44007 16.5838 6.64437V17.083C16.5838 17.4972 16.2477 17.8333 15.8335 17.8333H4.16683C3.75262 17.8333 3.4165 17.4972 3.4165 17.083V2.91634C3.4165 2.50213 3.75262 2.16602 4.16683 2.16602H11.9443L12.0168 2.17008ZM4.91715 16.3327H15.0832V6.96338L13.3701 5.32194L11.644 3.66667H4.91715V16.3327ZM11.3047 12.0789H6.66683V10.5783H11.3047V12.0789ZM13.1593 8.81803H6.66683V7.31738H13.1593V8.81803Z"
                fill="currentColor"
            />
        </svg>
    );
}

function LinkIcon() {
    return (
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path d="M6.24 9.76a2.67 2.67 0 0 0 3.78 0l2.12-2.12a2.67 2.67 0 1 0-3.78-3.78L7.7 4.52" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
            <path d="M9.76 6.24a2.67 2.67 0 0 0-3.78 0L3.86 8.36a2.67 2.67 0 1 0 3.78 3.78l.66-.66" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
    );
}

function documentCreatedAtMs(doc: BugDocument): number {
    const value = doc.created_at;
    if (!value) return 0;
    return value > 10_000_000_000 ? value : value * 1000;
}

function formatDocumentSize(sizeBytes?: number): string {
    if (!sizeBytes || sizeBytes <= 0) return '';
    if (sizeBytes < 1024) return `${sizeBytes} B`;
    if (sizeBytes < 1024 * 1024) return `${(sizeBytes / 1024).toFixed(1)} KB`;
    return `${(sizeBytes / 1024 / 1024).toFixed(1)} MB`;
}

function isLinkDocument(doc: BugDocument): boolean {
    return String(doc.kind ?? '').toUpperCase() === 'LINK';
}

function resolveDocumentName(doc: BugDocument): string {
    return doc.title || doc.file_name || '文档';
}

export function BugDocumentsPanel({
    bugId,
    overlayZIndex,
}: {
    bugId: string;
    overlayZIndex?: number;
}) {
    const { listView, viewToggle } = useDetailDocumentView();
    const [collapsed, setCollapsed] = useState(false);
    const [uploadingGuard, setUploadingGuard] = useState(false);
    const [linkDialogOpen, setLinkDialogOpen] = useState(false);
    const [linkTitle, setLinkTitle] = useState('');
    const [linkURL, setLinkURL] = useState('');
    const [linkError, setLinkError] = useState('');
    const [linkTitleError, setLinkTitleError] = useState('');
    const [deleteTarget, setDeleteTarget] = useState<BugDocument | null>(null);
    const [preview, setPreview] = useState<{
        id: string;
        fileName: string;
        body: string;
        format?: string;
        mimeType?: string;
        loading: boolean;
    } | null>(null);
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const documentsQuery = useBugDocumentsQuery(bugId);
    const uploadMutation = useUploadBugDocumentMutation(bugId);
    const createLinkMutation = useCreateBugDocumentLinkMutation(bugId);
    const deleteMutation = useDeleteBugDocumentMutation(bugId);
    const documents = documentsQuery.data ?? [];
    const loading = documentsQuery.isFetching;
    const error = documentsQuery.isError;
    const uploading = uploadingGuard || uploadMutation.isPending;

    const creatorIds = useMemo(
        () => Array.from(new Set(documents.map((doc) => doc.created_by?.trim()).filter(Boolean) as string[])),
        [documents],
    );
    const { data: usersData } = useUsersQuery(
        { page: 1, pageSize: 500 },
        { enabled: creatorIds.length > 0, staleTime: 60_000 },
    );
    const userNameById = useMemo(() => {
        const map = new Map<string, string>();
        for (const user of usersData?.list ?? []) {
            if (user.id) map.set(user.id, user.username || user.userKey || user.id);
            if (user.userKey) map.set(user.userKey, user.username || user.userKey);
        }
        return map;
    }, [usersData?.list]);

    const openDocumentLink = (doc: BugDocument) => {
        const sourceURL = doc.source_url?.trim() || '';
        try {
            const parsedURL = new URL(sourceURL);
            if (parsedURL.protocol !== 'http:' && parsedURL.protocol !== 'https:') throw new Error('unsupported scheme');
            window.open(parsedURL.toString(), '_blank', 'noopener,noreferrer');
        } catch {
            showNotification({ type: 'warning', message: '链接地址无效' });
        }
    };

    const openPreview = async (doc: BugDocument) => {
        setPreview({
            id: doc.id,
            fileName: resolveDocumentName(doc),
            body: '',
            format: doc.format,
            mimeType: doc.mime_type,
            loading: true,
        });
        try {
            const body = await getBugDocumentContent(bugId, doc.id);
            setPreview((current) => (current?.id === doc.id ? { ...current, body, loading: false } : current));
        } catch (previewError) {
            setPreview((current) => (current?.id === doc.id ? { ...current, loading: false } : current));
            showErrorToast(previewError, '文件内容加载失败');
        }
    };

    const openEntry = (doc: BugDocument) => {
        if (isLinkDocument(doc)) {
            openDocumentLink(doc);
            return;
        }
        void openPreview(doc);
    };

    const handleCreateLink = async () => {
        const title = linkTitle.trim();
        if (!title) {
            setLinkTitleError('请输入链接名称');
            return;
        }
        const validation = validateArtifactLinkURL(linkURL);
        if (!validation.ok) {
            setLinkError(validation.message);
            return;
        }
        setLinkError('');
        setLinkTitleError('');
        try {
            await createLinkMutation.mutateAsync({ title, url: validation.url });
            setLinkDialogOpen(false);
            setLinkTitle('');
            setLinkURL('');
            showNotification({ type: 'success', message: '链接已添加' });
        } catch (createError) {
            showErrorToast(createError, '添加链接失败');
        }
    };

    const uploadFiles = async (files: FileList | null) => {
        if (!files || files.length === 0 || uploading) return;
        const selected = Array.from(files);
        const allowed = selected.filter(isAllowedArtifactUploadFile);
        const oversized = allowed.filter((file) => file.size > MAX_ARTIFACT_UPLOAD_SIZE_BYTES);
        const uploadable = allowed.filter((file) => file.size <= MAX_ARTIFACT_UPLOAD_SIZE_BYTES);
        const skippedUnsupported = selected.length - allowed.length;
        if (uploadable.length === 0) {
            showNotification({
                type: 'warning',
                message: oversized.length > 0
                    ? '本地文档不能超过 100 MiB'
                    : `仅支持上传 ${ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION} 格式文件`,
            });
            return;
        }
        setUploadingGuard(true);
        let successCount = 0;
        try {
            for (const file of uploadable) {
                await uploadMutation.mutateAsync({
                    file,
                    title: file.name,
                    format: getArtifactUploadFormat(file.name),
                });
                successCount += 1;
            }
            const skipHints: string[] = [];
            if (skippedUnsupported > 0) skipHints.push(`${skippedUnsupported} 个格式不符`);
            if (oversized.length > 0) skipHints.push(`${oversized.length} 个超过 100 MiB`);
            showNotification({
                type: 'success',
                message: skipHints.length > 0
                    ? `已上传 ${successCount} 个文档，已跳过${skipHints.join('、')}`
                    : successCount > 1
                        ? `已上传 ${successCount} 个文档`
                        : '已上传文档',
            });
        } catch (uploadError) {
            showErrorToast(uploadError, successCount > 0 ? `已上传 ${successCount} 个，后续文件上传失败` : '文档上传失败');
        } finally {
            setUploadingGuard(false);
            if (fileInputRef.current) fileInputRef.current.value = '';
        }
    };

    const handleDelete = async () => {
        if (!deleteTarget) return;
        try {
            await deleteMutation.mutateAsync(deleteTarget.id);
            showNotification({ type: 'success', message: '文档已删除' });
            setDeleteTarget(null);
        } catch (deleteError) {
            showErrorToast(deleteError, '删除文档失败');
        }
    };

    return (
        <>
            <section className="requirement-collapsible-section flex min-w-0 flex-col">
                <div className="requirement-section-header flex h-8 items-center justify-between gap-4">
                    <SectionHeaderTitle title="文档" label="文档" collapsed={collapsed} onToggleCollapse={() => setCollapsed((value) => !value)} />
                    <div className="flex items-center gap-1">
                        {viewToggle}
                        <input
                            ref={fileInputRef}
                            type="file"
                            multiple
                            accept={ARTIFACT_UPLOAD_ACCEPT}
                            className="hidden"
                            onChange={(event) => {
                                void uploadFiles(event.target.files);
                            }}
                        />
                        <PopupMenu>
                            <PopupMenu.Trigger>
                                <button
                                    type="button"
                                    className="detail-section-action-button"
                                    aria-label="文档操作"
                                    title={uploading ? '正在上传...' : '文档操作'}
                                    disabled={uploading}
                                >
                                    {uploading ? <InlineLoading /> : <IconPlus size={14} stroke={1.5} aria-hidden />}
                                </button>
                            </PopupMenu.Trigger>
                            <PopupMenu.Content
                                size="sm"
                                classNames={{
                                    content: "z-[1600] w-[220px] rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-2 shadow-[0_4px_14px_rgba(0,0,0,0.08)] after:mt-2 after:block after:border-0 after:border-t after:border-solid after:border-[var(--color-line-divider-strong,#f2f3f4)] after:px-0 after:pb-1 after:pt-4 after:text-[12px] after:font-normal after:leading-4 after:text-[var(--color-text-text-tertiary,#a0a3a7)] after:content-['资源挂在本缺陷上，由人手动添加']",
                                    item: 'flex h-10 w-full items-center gap-3 rounded-[6px] px-2 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] hover:bg-[var(--color-cmpt-input,#f5f6f7)] disabled:cursor-not-allowed disabled:opacity-40',
                                    icon: 'inline-flex size-5 shrink-0 items-center justify-center text-[var(--color-text-text-primary,#070808)] [&>svg]:size-5',
                                }}
                                menu={[
                                    {
                                        key: 'upload-file',
                                        label: '上传文档',
                                        icon: <FileDocIcon />,
                                        disabled: uploading,
                                        onClick: () => fileInputRef.current?.click(),
                                    },
                                    {
                                        key: 'add-link',
                                        label: '添加链接',
                                        icon: <LinkIcon />,
                                        disabled: uploading || createLinkMutation.isPending,
                                        onClick: () => {
                                            setLinkError('');
                                            setLinkTitleError('');
                                            setLinkDialogOpen(true);
                                        },
                                    },
                                ]}
                            />
                        </PopupMenu>
                    </div>
                </div>
                <CollapsibleSectionBody collapsed={collapsed}>
                    {error && (
                        <div className="bug-detail-document-error" role="status">
                            文档加载失败
                            <button type="button" disabled={loading} aria-label="重新加载文档" onClick={() => void documentsQuery.refetch()}>{loading ? '重试中…' : '重试'}</button>
                        </div>
                    )}
                    {loading && documents.length === 0 ? (
                        <DocumentViewSkeleton listView={listView} />
                    ) : documents.length === 0 ? (
                        error ? null : <EmptyState variant="compact" label="当前暂无文档" className="mx-[11px] h-8" />
                    ) : (
                        <DocumentViewList resetKey={bugId} listView={listView}>
                            {documents.map((doc) => {
                                const displayName = resolveDocumentName(doc);
                                const producerName = (doc.created_by && userNameById.get(doc.created_by)) || '';
                                const producer = doc.created_by
                                    ? usersData?.list.find((user) => user.id === doc.created_by || user.userKey === doc.created_by)
                                    : undefined;
                                const createdAt = documentCreatedAtMs(doc);
                                const isLink = isLinkDocument(doc);
                                return (
                                    <article key={doc.id} className="requirement-document-card" aria-label={displayName}>
                                        <div
                                            role={isLink ? 'link' : 'button'}
                                            tabIndex={0}
                                            aria-label={`${isLink ? '打开' : '预览'} ${displayName}`}
                                            className="requirement-document-card-main requirement-document-card-content bug-detail-document-card"
                                            onKeyDown={(event) => {
                                                if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
                                                    event.preventDefault();
                                                    openEntry(doc);
                                                }
                                            }}
                                            onClick={() => openEntry(doc)}
                                            title={displayName}
                                        >
                                            <DetailDocumentCardContent listRow={listView}
                                                cover={{ sourceUrl: doc.source_url, sizeBytes: doc.size_bytes,
                                                    remote: { key: ['bug-document-cover', bugId, doc.id], load: () => getBugDocumentContent(bugId, doc.id) } }}
                                                compactMeta
                                                title={displayName}
                                                formatLabel={documentFormat(doc.file_name || displayName, doc.format, doc.mime_type, isLink, resolveWorkItemArtifactFormatBadge({ fileName: doc.file_name, format: doc.format }))}
                                                isLink={isLink}
                                                detailLabel={formatDocumentSize(doc.size_bytes)}
                                                producerName={producerName}
                                                avatarUrl={producer?.avatarUrl || undefined}
                                                userKey={producer?.userKey}
                                                displayTime={createdAt ? dayjs(createdAt).format('MM-DD HH:mm') : undefined}
                                                fullTime={createdAt ? dayjs(createdAt).format('YYYY-MM-DD HH:mm:ss') : undefined}
                                                dateTime={createdAt ? new Date(createdAt).toISOString() : undefined}
                                            />
                                        </div>
                                        <div className="requirement-document-menu">
                                            <PopupMenu>
                                                <PopupMenu.Trigger>
                                                    <button type="button" className="requirement-document-more" aria-label={`更多操作：${displayName}`}>
                                                        <RequirementMoreActionsIcon size={16} />
                                                    </button>
                                                </PopupMenu.Trigger>
                                                <PopupMenu.Content align="end" styles={{ content: { zIndex: overlayZIndex ?? 1600 } }} menu={[
                                                    { key: 'preview', label: isLink ? '打开链接' : '预览', onClick: () => openEntry(doc) },
                                                    { key: 'delete', label: '删除', onClick: () => setDeleteTarget(doc) },
                                                ]} />
                                            </PopupMenu>
                                        </div>
                                    </article>
                                );
                            })}
                        </DocumentViewList>
                    )}
                </CollapsibleSectionBody>
            </section>

            <Modal
                opened={linkDialogOpen}
                title="添加链接"
                type="sm"
                onClose={() => {
                    if (!createLinkMutation.isPending) {
                        setLinkDialogOpen(false);
                        setLinkError('');
                        setLinkTitleError('');
                    }
                }}
                closeOnClickOutside={!createLinkMutation.isPending}
                closeOnEscape={!createLinkMutation.isPending}
                zIndex={overlayZIndex}
            >
                <div className="flex flex-col gap-4">
                    <label className="flex flex-col gap-1">
                        <span className="text-[14px] text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="mr-1 text-[var(--function-error,var(--app-danger))]">*</span>
                            链接名称
                        </span>
                        <Input
                            value={linkTitle}
                            maxLength={512}
                            invalid={Boolean(linkTitleError)}
                            error={Boolean(linkTitleError)}
                            aria-invalid={Boolean(linkTitleError)}
                            placeholder="请输入链接名称"
                            onChange={(event) => {
                                setLinkTitle(event.currentTarget.value);
                                if (linkTitleError) setLinkTitleError('');
                            }}
                        />
                        {linkTitleError ? (
                            <span role="alert" className="text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]">{linkTitleError}</span>
                        ) : null}
                    </label>
                    <label className="flex flex-col gap-1">
                        <span className="text-[14px] text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="mr-1 text-[var(--function-error,var(--app-danger))]">*</span>
                            链接地址
                        </span>
                        <Input
                            autoFocus
                            value={linkURL}
                            maxLength={2048}
                            invalid={Boolean(linkError)}
                            error={Boolean(linkError)}
                            aria-invalid={Boolean(linkError)}
                            placeholder="https://example.com/document"
                            onChange={(event) => {
                                setLinkURL(event.currentTarget.value);
                                if (linkError) setLinkError('');
                            }}
                            onKeyDown={(event) => {
                                if (event.key === 'Enter' && !createLinkMutation.isPending) void handleCreateLink();
                            }}
                        />
                        {linkError ? (
                            <span role="alert" className="text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]">{linkError}</span>
                        ) : null}
                    </label>
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-3">
                        <Button
                            type="secondary"
                            disabled={createLinkMutation.isPending}
                            onClick={() => {
                                setLinkDialogOpen(false);
                                setLinkError('');
                                setLinkTitleError('');
                            }}
                        >
                            取消
                        </Button>
                        <Button
                            type="primary"
                            loading={createLinkMutation.isPending}
                            disabled={!linkURL.trim() || !linkTitle.trim()}
                            onClick={() => void handleCreateLink()}
                        >
                            添加
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>

            <DangerConfirmDialog
                open={Boolean(deleteTarget)}
                onOpenChange={(open) => {
                    if (!open && !deleteMutation.isPending) setDeleteTarget(null);
                }}
                title="删除文档"
                description={deleteTarget ? `确认删除「${resolveDocumentName(deleteTarget)}」？` : ''}
                confirmText="删除"
                cancelText="取消"
                loading={deleteMutation.isPending}
                onConfirm={() => void handleDelete()}
                zIndex={overlayZIndex}
            />

            <ArtifactPreviewModal
                open={preview !== null}
                fileName={preview?.fileName ?? ''}
                body={preview?.body ?? ''}
                previewSource="task-result"
                format={preview?.format}
                mimeType={preview?.mimeType}
                loadingContent={<DocumentPreviewSkeleton />}
                loading={preview?.loading}
                zIndex={overlayZIndex}
                closeOnClickOutside
                onClose={() => setPreview(null)}
            />
        </>
    );
}
