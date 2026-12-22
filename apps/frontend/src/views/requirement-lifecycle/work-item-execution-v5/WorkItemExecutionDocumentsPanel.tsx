import { DocumentPreviewSkeleton } from '@/ui/ContentSkeletons';
import { documentFormat, requirementArtifactCover } from '@/views/requirement-lifecycle/RequirementDocumentCover';
import '@/ui/detailSectionActionButton.css';
import { useCallback, useMemo, useRef, useState } from 'react';
import { IconPlus } from '@/ui/icons';
import {
    Button,
    Input,
    Modal,
    showNotification,
} from '@gate/gate-ui';
import {
    useCreateRequirementArtifactLinkMutation,
    useDeleteRequirementArtifactMutation,
    usePatchRequirementArtifactMutation,
    useRequirementArtifactsQuery,
    useUploadRequirementArtifactMutation,
    type RequirementArtifactItem,
} from '@/api/requirementApi';
import { ArtifactPreviewModal, ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX } from '@/components/ArtifactPreviewModal';
import {
    getRequirementArtifactFileName,
    getRequirementArtifactMimeType,
    useRequirementArtifactContent,
} from '@/hooks/useRequirementArtifactContent';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { CardDetailDocument } from '@/types/requirementWorkflow';
import {
    isDocumentSectionArtifact,
    REQUIREMENT_ARTIFACT_TYPES,
} from '@/types/requirementArtifact';
import { isArtifactPreviewSupported, type ArtifactPreviewSource } from '@/utils/artifactMarkdown';
import { showErrorToast } from '@/utils/errorToast';
import { DangerConfirmDialog, InlineLoading, PopupMenu } from '@/ui';
import {
    ARTIFACT_UPLOAD_ACCEPT,
    ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION,
    MAX_ARTIFACT_UPLOAD_SIZE_BYTES,
    getArtifactUploadFormat,
    isAllowedArtifactUploadFile,
} from '../artifactUpload';
import { canEditArtifactBody, getArtifactPreviewFormat } from '../execution-panel/utils';
import { RequirementMoreActionsIcon } from '../RequirementMoreActionsIcon';
import { formatWorkItemArtifactTime, resolveWorkItemArtifactFormatBadge, resolveWorkItemArtifactProducerName } from '../taskManagementDocuments';
import '../requirementDocumentCard.css';
import { DocumentViewList, DocumentViewSkeleton, useDetailDocumentView } from '@/views/requirement-lifecycle/DetailDocumentView';
import { DetailDocumentCardContent } from '../DetailDocumentCardContent';
import { EmptyState } from '@/ui/EmptyState';
import { validateArtifactLinkURL } from './artifactLinkValidation';
import { WorkItemExecutionSection } from './WorkItemExecutionSection';

interface WorkItemExecutionDocumentsPanelProps {
    requirementId: string;
    workItemId: string;
    requirementNodeId: string;
    projectId?: string;
    canUploadFinal?: boolean;
    uploadDisabledReason?: string;
    embeddedPreview?: boolean;
    /** 外部权限控制：有值表示禁用上传/新增/删除/编辑文档，title 展示该文案 */
    readOnlyReason?: string;
}

const SHOW_FOLDER_UPLOAD = false;

function resolveArtifactId(artifact: RequirementArtifactItem): string {
    return (artifact.artifactId || artifact.id || '').trim();
}

function resolveArtifactName(artifact: RequirementArtifactItem): string {
    return (artifact.name || artifact.fileName || '未命名文档').trim() || '未命名文档';
}

function normalizeUserIdentity(value?: string | null): string {
    return String(value ?? '').trim().toLowerCase();
}

function isCurrentUserArtifactProducer(
    artifact: RequirementArtifactItem,
    currentUser: { userId?: string; user_key?: string; username?: string } | null | undefined,
): boolean {
    if (!currentUser || !artifact.producer) return false;
    const currentIds = [currentUser.userId, currentUser.user_key, currentUser.username]
        .map(normalizeUserIdentity)
        .filter(Boolean);
    const producerIds = [artifact.producer.id, artifact.producer.userKey, artifact.producer.username]
        .map(normalizeUserIdentity)
        .filter(Boolean);
    return producerIds.some((id) => currentIds.includes(id));
}

function toEditableDocument(artifact: RequirementArtifactItem): CardDetailDocument {
    const artifactId = resolveArtifactId(artifact);
    return {
        id: artifact.id || artifactId,
        artifactId,
        taskId: artifact.taskId,
        name: resolveArtifactName(artifact),
        body: artifact.body ?? '',
        fileName: artifact.fileName,
        format: artifact.format,
        mimeType: artifact.mimeType,
        previewSource: artifact.previewSource,
        producer: artifact.producer ?? null,
        canCurrentUserEditTitle: artifact.canCurrentUserEditTitle,
    };
}

function formatArtifactTime(value: number | null | undefined, format: 'compact' | 'full'): string {
    if (value == null || !Number.isFinite(value)) return '';
    const ms = value < 1e12 ? value * 1000 : value;
    return formatWorkItemArtifactTime(ms, format);
}

function FileDocIcon({ size = 16 }: { size?: number }) {
    return (
        <svg width={size} height={size} viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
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
            <path
                d="M6.24 9.76a2.67 2.67 0 0 0 3.78 0l2.12-2.12a2.67 2.67 0 1 0-3.78-3.78L7.7 4.52"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinecap="round"
                strokeLinejoin="round"
            />
            <path
                d="M9.76 6.24a2.67 2.67 0 0 0-3.78 0L3.86 8.36a2.67 2.67 0 1 0 3.78 3.78l.66-.66"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinecap="round"
                strokeLinejoin="round"
            />
        </svg>
    );
}

function FolderIcon() {
    return (
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path
                d="M2.5 4.5A1.5 1.5 0 0 1 4 3h2.586a1.5 1.5 0 0 1 1.06.44L8.5 4.5H12A1.5 1.5 0 0 1 13.5 6v6A1.5 1.5 0 0 1 12 13.5H4A1.5 1.5 0 0 1 2.5 12V4.5Z"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinejoin="round"
            />
        </svg>
    );
}


export function WorkItemExecutionDocumentsPanel({
    requirementId,
    workItemId,
    requirementNodeId,
    projectId,
    canUploadFinal = true,
    uploadDisabledReason,
    embeddedPreview = false,
    readOnlyReason,
}: WorkItemExecutionDocumentsPanelProps) {
    const currentUser = useCurrentUserStore((state) => state.user);
    const { listView, viewToggle } = useDetailDocumentView();
    const [collapsed, setCollapsed] = useState(false);
    const [uploadingGuard, setUploadingGuard] = useState(false);
    const [linkDialogOpen, setLinkDialogOpen] = useState(false);
    const [linkTitle, setLinkTitle] = useState('');
    const [linkURL, setLinkURL] = useState('');
    const [linkError, setLinkError] = useState('');
    const [linkTitleError, setLinkTitleError] = useState('');
    const [deleteTarget, setDeleteTarget] = useState<RequirementArtifactItem | null>(null);
    const [previewTarget, setPreviewTarget] = useState<{
        previewKey: string;
        artifactId: string;
        taskId?: string;
        title: string;
        fileName: string;
        body: string;
        format?: string;
        mimeType?: string;
        previewSource: ArtifactPreviewSource;
        canEditContent: boolean;
        startInEditMode: boolean;
        loading?: boolean;
    } | null>(null);
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const folderInputRef = useRef<HTMLInputElement | null>(null);

    const artifactsQuery = useRequirementArtifactsQuery(
        requirementId,
        { workItemId },
        { enabled: Boolean(requirementId && workItemId) },
    );
    const uploadMutation = useUploadRequirementArtifactMutation(requirementId);
    const createLinkMutation = useCreateRequirementArtifactLinkMutation(requirementId);
    const patchArtifact = usePatchRequirementArtifactMutation(requirementId);
    const deleteMutation = useDeleteRequirementArtifactMutation(requirementId);
    const { resolveArtifactFile, putArtifactContent, isArtifactContentLoading } = useRequirementArtifactContent(requirementId);
    const artifacts = useMemo(
        () => (artifactsQuery.data?.artifacts ?? [])
            .filter((artifact: RequirementArtifactItem) => isDocumentSectionArtifact(artifact))
            .sort((a: RequirementArtifactItem, b: RequirementArtifactItem) => (
                (b.updatedAt ?? b.createdAt ?? 0) - (a.updatedAt ?? a.createdAt ?? 0)
            )),
        [artifactsQuery.data?.artifacts],
    );
    const uploading = uploadingGuard || uploadMutation.isPending;
    const readOnly = Boolean(readOnlyReason);

    const handleCreateLink = async () => {
        if (!canUploadFinal || !requirementNodeId || readOnly) {
            showNotification({ type: 'warning', message: uploadDisabledReason || '当前无法添加链接' });
            return;
        }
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
            await createLinkMutation.mutateAsync({
                nodeId: requirementNodeId,
                workItemId,
                artifactType: 'FINAL',
                title,
                url: validation.url,
            });
            await artifactsQuery.refetch();
            setLinkDialogOpen(false);
            setLinkTitle('');
            setLinkURL('');
            setLinkError('');
            setLinkTitleError('');
            showNotification({ type: 'success', message: '链接已添加为最终产物' });
        } catch (error) {
            showErrorToast(error, '添加链接失败');
        }
    };

    const openArtifactLink = (artifact: RequirementArtifactItem) => {
        const sourceURL = artifact.source_url?.trim() || '';
        try {
            const parsedURL = new URL(sourceURL);
            if (parsedURL.protocol !== 'http:' && parsedURL.protocol !== 'https:') throw new Error('unsupported scheme');
            window.open(parsedURL.toString(), '_blank', 'noopener,noreferrer');
        } catch {
            showNotification({ type: 'warning', message: '链接地址无效' });
        }
    };

    const resolveCanEdit = useCallback((artifact: RequirementArtifactItem, fileName?: string, format?: string, mimeType?: string) => {
        const editableFile = {
            ...toEditableDocument(artifact),
            fileName: fileName || artifact.fileName,
            format: format || artifact.format,
            mimeType: mimeType || artifact.mimeType,
        };
        return canEditArtifactBody(editableFile, isCurrentUserArtifactProducer(artifact, currentUser));
    }, [currentUser]);

    const openPreview = useCallback(async (
        artifact: RequirementArtifactItem,
        options: { mode?: 'preview' | 'edit' } = {},
    ) => {
        const mode = options.mode ?? 'preview';
        const artifactId = resolveArtifactId(artifact);
        const title = resolveArtifactName(artifact);
        const fileName = getRequirementArtifactFileName({
            name: title,
            fileName: artifact.fileName,
            format: artifact.format,
            mimeType: artifact.mimeType,
        });
        const mimeType = getRequirementArtifactMimeType({
            name: title,
            fileName: artifact.fileName,
            format: artifact.format,
            mimeType: artifact.mimeType,
        });
        const previewSource: ArtifactPreviewSource = artifact.previewSource === 'document' ? 'document' : 'task-result';
        const previewSupported = isArtifactPreviewSupported(fileName, {
            previewSource,
            format: artifact.format,
            mimeType,
        });
        const previewKey = `${mode}:${artifactId || title}`;
        const canEditContent = mode === 'edit' && resolveCanEdit(artifact, fileName, artifact.format, mimeType);

        if (mode === 'edit' && !canEditContent) {
            showNotification({ type: 'warning', message: '当前文档暂不支持在线编辑' });
            return;
        }

        setPreviewTarget({
            previewKey,
            artifactId,
            taskId: artifact.taskId,
            title,
            fileName,
            body: previewSupported && !artifactId ? artifact.body ?? '' : '',
            format: artifact.format,
            mimeType,
            previewSource,
            canEditContent,
            startInEditMode: mode === 'edit',
            loading: previewSupported && Boolean(artifactId),
        });

        // 无 artifactId 时没有远程内容可加载（本地内联 body 在 unsupported 场景也拿不到）。
        if (!artifactId) {
            if (mode === 'edit') {
                showNotification({ type: 'warning', message: '当前文档暂不支持在线编辑' });
                setPreviewTarget(null);
            }
            return;
        }

        try {
            const resolved = await resolveArtifactFile(
                {
                    artifactId,
                    name: title,
                    fileName: artifact.fileName || title,
                    body: artifact.body,
                    format: artifact.format,
                    mimeType: artifact.mimeType,
                },
                { forceRefresh: true, preferRemoteContent: true },
            );
            const nextCanEdit = mode === 'edit' && resolveCanEdit(
                artifact,
                resolved.fileName || fileName,
                resolved.format || artifact.format,
                resolved.mimeType || mimeType,
            );
            if (mode === 'edit' && !nextCanEdit) {
                setPreviewTarget(null);
                showNotification({ type: 'warning', message: '当前文档暂不支持在线编辑' });
                return;
            }
            setPreviewTarget((current) => (
                current?.previewKey === previewKey
                    ? {
                        ...current,
                        ...resolved,
                        previewSource,
                        canEditContent: nextCanEdit,
                        startInEditMode: mode === 'edit',
                        loading: false,
                    }
                    : current
            ));
        } catch (error) {
            setPreviewTarget((current) => (
                current?.previewKey === previewKey
                    ? { ...current, loading: false }
                    : current
            ));
            showErrorToast(error, '文件内容加载失败');
        }
    }, [resolveArtifactFile, resolveCanEdit]);

    // 整行和右侧首个按钮共用同一个打开动作：链接跳转、文档预览
    const openEntry = (artifact: RequirementArtifactItem, isLink: boolean) => {
        if (isLink) {
            openArtifactLink(artifact);
            return;
        }
        void openPreview(artifact, { mode: 'preview' });
    };

    const handleSaveArtifactBody = useCallback(async (body: string) => {
        const preview = previewTarget;
        const artifactId = preview?.artifactId?.trim();
        if (!preview || !artifactId) {
            throw new Error('当前文档缺少保存标识，暂不支持保存正文');
        }
        if (!preview.canEditContent) {
            throw new Error('只能编辑本人生成的文档正文');
        }
        const patchFormat = getArtifactPreviewFormat(preview.fileName, {
            previewSource: preview.previewSource,
            format: preview.format,
            mimeType: preview.mimeType,
        });
        const response = await patchArtifact.mutateAsync({
            artifactId,
            content: body,
            format: patchFormat,
            title: preview.title || preview.fileName,
        });
        const nextFileName = response.file_name || preview.fileName;
        const nextFormat = response.format || patchFormat;
        const nextMimeType = response.mime_type || preview.mimeType;
        putArtifactContent(artifactId, {
            artifactId,
            taskId: preview.taskId,
            fileName: nextFileName,
            format: nextFormat,
            mimeType: nextMimeType,
            sizeBytes: response.size_bytes,
            encoding: 'utf-8',
            content: body,
        });
        setPreviewTarget((current) => (
            current?.previewKey === preview.previewKey
                ? {
                    ...current,
                    fileName: nextFileName,
                    title: preview.title || nextFileName,
                    body,
                    format: nextFormat,
                    mimeType: nextMimeType,
                    loading: false,
                }
                : current
        ));
        await artifactsQuery.refetch();
    }, [artifactsQuery, patchArtifact, previewTarget, putArtifactContent]);

    const uploadFinalFiles = async (files: FileList | null, options?: { fromFolder?: boolean }) => {
        if (!files || files.length === 0) return;
        if (!canUploadFinal || !requirementNodeId || readOnly) {
            showNotification({ type: 'warning', message: uploadDisabledReason || '当前无法上传文档' });
            return;
        }
        if (uploading) return;

        const selected = Array.from(files);
        const allowed = selected.filter(isAllowedArtifactUploadFile);
        const oversized = allowed.filter((file) => file.size > MAX_ARTIFACT_UPLOAD_SIZE_BYTES);
        const uploadable = allowed.filter((file) => file.size <= MAX_ARTIFACT_UPLOAD_SIZE_BYTES);
        const skippedUnsupported = selected.length - allowed.length;

        if (uploadable.length === 0) {
            if (oversized.length > 0) {
                showNotification({ type: 'warning', message: '本地产物不能超过 100 MiB' });
            } else {
                showNotification({
                    type: 'warning',
                    message: options?.fromFolder
                        ? `文件夹内没有符合格式的文件（支持 ${ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION}）`
                        : `仅支持上传 ${ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION} 格式文件`,
                });
            }
            return;
        }

        setUploadingGuard(true);
        let successCount = 0;
        try {
            for (const file of uploadable) {
                await uploadMutation.mutateAsync({
                    file,
                    nodeId: requirementNodeId,
                    title: file.name,
                    format: getArtifactUploadFormat(file.name),
                    workItemId,
                    artifactType: REQUIREMENT_ARTIFACT_TYPES.FINAL,
                });
                successCount += 1;
            }
            await artifactsQuery.refetch();
            const skipHints: string[] = [];
            if (skippedUnsupported > 0) skipHints.push(`${skippedUnsupported} 个格式不符`);
            if (oversized.length > 0) skipHints.push(`${oversized.length} 个超过 100 MiB`);
            showNotification({
                type: 'success',
                message: skipHints.length > 0
                    ? `已上传 ${successCount} 个最终产物，已跳过${skipHints.join('、')}`
                    : successCount > 1
                        ? `已上传 ${successCount} 个最终产物`
                        : '已上传为最终产物',
            });
        } catch (error) {
            showErrorToast(
                error,
                successCount > 0 ? `已上传 ${successCount} 个，后续文件上传失败` : '本地产物上传失败',
            );
            if (successCount > 0) await artifactsQuery.refetch();
        } finally {
            setUploadingGuard(false);
            if (fileInputRef.current) fileInputRef.current.value = '';
            if (folderInputRef.current) folderInputRef.current.value = '';
        }
    };

    const handleDelete = async () => {
        if (!deleteTarget) return;
        const artifactId = resolveArtifactId(deleteTarget);
        if (!artifactId) {
            showNotification({ type: 'warning', message: '缺少文档 ID，无法删除' });
            return;
        }
        try {
            await deleteMutation.mutateAsync(artifactId);
            showNotification({ type: 'success', message: '文档已删除' });
            setDeleteTarget(null);
        } catch (error) {
            showErrorToast(error, '删除文档失败');
        }
    };

    return (
        <>
            <WorkItemExecutionSection
                title="文档"
                collapsed={collapsed}
                collapseLabel="文档"
                onToggleCollapse={() => setCollapsed((value) => !value)}
                actions={(
                    <div className="flex items-center gap-1">
                        {viewToggle}
                        <input
                            ref={fileInputRef}
                            type="file"
                            multiple
                            accept={ARTIFACT_UPLOAD_ACCEPT}
                            className="hidden"
                            onChange={(event) => {
                                void uploadFinalFiles(event.target.files);
                            }}
                        />
                        <input
                            ref={folderInputRef}
                            type="file"
                            multiple
                            className="hidden"
                            onChange={(event) => {
                                void uploadFinalFiles(event.target.files, { fromFolder: true });
                            }}
                            {...({ webkitdirectory: 'true', directory: 'true' } as Record<string, string>)}
                        />
                        <PopupMenu>
                            <PopupMenu.Trigger>
                                <button
                                    type="button"
                                    className="detail-section-action-button"
                                    aria-label="文档操作"
                                    title={uploading ? '正在上传...' : (readOnlyReason || '文档操作')}
                                    disabled={uploading || readOnly}
                                >
                                    {uploading ? <InlineLoading /> : <IconPlus size={14} stroke={1.5} aria-hidden />}
                                </button>
                            </PopupMenu.Trigger>
                            <PopupMenu.Content
                                size="sm"
                                classNames={{
                                    content: "z-[1600] w-[220px] rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-2 shadow-[0_4px_14px_rgba(0,0,0,0.08)] after:mt-2 after:block after:border-0 after:border-t after:border-solid after:border-[var(--color-line-divider-strong,#f2f3f4)] after:px-0 after:pb-1 after:pt-4 after:text-[12px] after:font-normal after:leading-4 after:text-[var(--color-text-text-tertiary,#a0a3a7)] after:content-['资源挂在本任务上，由人手动添加']",
                                    item: 'flex h-10 w-full items-center gap-3 rounded-[6px] px-2 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] hover:bg-[var(--color-cmpt-input,#f5f6f7)] disabled:cursor-not-allowed disabled:opacity-40',
                                    icon: 'inline-flex size-5 shrink-0 items-center justify-center text-[var(--color-text-text-primary,#070808)] [&>svg]:size-5',
                                }}
                                menu={[
                                    {
                                        key: 'upload-file',
                                        label: '上传文档',
                                        icon: <FileDocIcon size={16} />,
                                        disabled: uploading || readOnly,
                                        onClick: () => {
                                            if (!canUploadFinal || !requirementNodeId || readOnly) {
                                                showNotification({
                                                    type: 'warning',
                                                    message: uploadDisabledReason || '当前无法上传文档',
                                                });
                                                return;
                                            }
                                            fileInputRef.current?.click();
                                        },
                                    },
                                    {
                                        key: 'add-link',
                                        label: '添加链接',
                                        icon: <LinkIcon />,
                                        disabled: uploading || createLinkMutation.isPending || readOnly,
                                        onClick: () => {
                                            if (!canUploadFinal || !requirementNodeId || readOnly) {
                                                showNotification({
                                                    type: 'warning',
                                                    message: uploadDisabledReason || '当前无法添加链接',
                                                });
                                                return;
                                            }
                                            setLinkError('');
                                            setLinkTitleError('');
                                            setLinkDialogOpen(true);
                                        },
                                    },
                                    ...(SHOW_FOLDER_UPLOAD
                                        ? [{
                                            key: 'upload-folder',
                                            label: '上传文件夹',
                                            icon: <FolderIcon />,
                                            disabled: uploading || readOnly,
                                            onClick: () => {
                                                if (!canUploadFinal || !requirementNodeId || readOnly) {
                                                    showNotification({
                                                        type: 'warning',
                                                        message: uploadDisabledReason || '当前无法上传文件夹',
                                                    });
                                                    return;
                                                }
                                                folderInputRef.current?.click();
                                            },
                                        }]
                                        : []),
                                ]}
                            />
                        </PopupMenu>
                    </div>
                )}
            >
                {artifactsQuery.isLoading ? (
                    <DocumentViewSkeleton listView={listView} />
                ) : artifactsQuery.isError ? (
                    <div className="rounded-xl bg-[var(--app-status-terminated-bg)] px-4 py-6 text-center text-[13px] text-[var(--app-status-terminated-text)]">
                        文档加载失败
                    </div>
                ) : artifacts.length === 0 ? (
                    <EmptyState variant="compact" label="暂无文档" className="mx-[11px] h-8" />
                ) : (
                    <DocumentViewList resetKey={workItemId} listView={listView}>
                        {artifacts.map((artifact) => {
                            const artifactId = resolveArtifactId(artifact);
                            const title = resolveArtifactName(artifact);
                            const isLink = String(artifact.artifact_kind ?? '').toUpperCase() === 'LINK';
                            const artifactTime = artifact.updatedAt ?? artifact.createdAt;
                            const canEdit = resolveCanEdit(artifact);
                            return (
                                <article key={artifactId || title} className="requirement-document-card" aria-label={title}>
                                    <div
                                        role={isLink ? 'link' : 'button'}
                                        tabIndex={0}
                                        className="requirement-document-card-main requirement-document-card-content"
                                        aria-label={`${isLink ? '打开' : '预览'} ${title}`}
                                        aria-busy={isArtifactContentLoading(artifactId)}
                                        onClick={() => openEntry(artifact, isLink)}
                                        onKeyDown={(event) => {
                                            if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
                                                event.preventDefault();
                                                openEntry(artifact, isLink);
                                            }
                                        }}
                                    >
                                        <DetailDocumentCardContent listRow={listView}
                                            cover={requirementArtifactCover(requirementId, artifactId, artifact)}
                                            compactMeta
                                            title={title}
                                            formatLabel={documentFormat(artifact.fileName || title, artifact.format, artifact.mimeType, isLink, resolveWorkItemArtifactFormatBadge(artifact))}
                                            isLink={isLink}
                                            producerName={resolveWorkItemArtifactProducerName(artifact)}
                                            avatarUrl={artifact.producer?.avatarUrl || undefined}
                                            userKey={artifact.producer?.userKey || undefined}
                                            displayTime={formatArtifactTime(artifactTime, 'compact')}
                                            fullTime={formatArtifactTime(artifactTime, 'full')}
                                            loading={isArtifactContentLoading(artifactId)}
                                        />
                                    </div>
                                    <div className="requirement-document-menu">
                                        <PopupMenu>
                                            <PopupMenu.Trigger>
                                                <button type="button" className="requirement-document-more" aria-label={`更多操作：${title}`}>
                                                    <RequirementMoreActionsIcon size={16} />
                                                </button>
                                            </PopupMenu.Trigger>
                                            <PopupMenu.Content align="end" styles={{ content: { zIndex: 1600 } }} menu={[
                                                { key: 'preview', label: isLink ? '打开链接' : '预览', onClick: () => openEntry(artifact, isLink) },
                                                ...(canEdit && !isLink ? [{
                                                    key: 'edit', label: '编辑正文', disabled: readOnly,
                                                    onClick: () => { if (!readOnly) void openPreview(artifact, { mode: 'edit' }); },
                                                }] : []),
                                                { key: 'delete', label: '删除', disabled: readOnly,
                                                    onClick: () => { if (!readOnly) setDeleteTarget(artifact); } },
                                            ]} />
                                        </PopupMenu>
                                    </div>
                                </article>
                            );
                        })}
                    </DocumentViewList>
                )}
            </WorkItemExecutionSection>

            {previewTarget ? (
                <ArtifactPreviewModal
                    open
                    fileName={previewTarget.fileName}
                    body={previewTarget.body}
                    format={previewTarget.format}
                    mimeType={previewTarget.mimeType}
                    loadingContent={<DocumentPreviewSkeleton />}
                    loading={previewTarget.loading}
                    previewSource={previewTarget.previewSource}
                    canEditContent={previewTarget.canEditContent}
                    startInEditMode={previewTarget.startInEditMode}
                    saving={patchArtifact.isPending}
                    onSave={handleSaveArtifactBody}

                    projectId={projectId}
                    zIndex={embeddedPreview ? ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX : undefined}
                    onClose={() => setPreviewTarget(null)}
                />
            ) : null}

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
                zIndex={embeddedPreview ? 1100 : undefined}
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
                            <span
                                role="alert"
                                className="text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]"
                            >
                                {linkTitleError}
                            </span>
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
                            <span
                                role="alert"
                                className="text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]"
                            >
                                {linkError}
                            </span>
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
                description={deleteTarget ? `确认删除「${resolveArtifactName(deleteTarget)}」？` : ''}
                confirmText="删除"
                cancelText="取消"
                loading={deleteMutation.isPending}
                onConfirm={() => void handleDelete()}
                zIndex={embeddedPreview ? 1100 : undefined}
            />
        </>
    );
}
