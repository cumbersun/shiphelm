import { useCallback, useRef, useState } from 'react';
import { InlineLoading } from '@/ui';
import { DetailDescriptionSection } from '@/views/requirement-lifecycle/DetailDescriptionSection';
import '../requirementDescriptionAttachments.css';
import attachmentCloseIconUrl from '@/assets/svg/bug-attachment-close.svg';
import { RequirementDocumentIcon } from '../RequirementDocumentIcon';
import { showNotification, Tooltip } from '@gate/gate-ui';
import { ArtifactPreviewModal, ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX } from '@/components/ArtifactPreviewModal';
import {
    useDeleteRequirementArtifactMutation,
    useRequirementArtifactsQuery,
    useUploadRequirementArtifactMutation,
    type RequirementArtifactItem,
} from '@/api/requirementApi';
import { usePatchWorkItemMutation } from '@/api/workItemsApi';
import {
    getRequirementArtifactFileName,
    getRequirementArtifactMimeType,
    useRequirementArtifactContent,
} from '@/hooks/useRequirementArtifactContent';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { REQUIREMENT_ARTIFACT_TYPES } from '@/types/requirementArtifact';
import { isArtifactPreviewSupported, type ArtifactPreviewSource } from '@/utils/artifactMarkdown';
import { showErrorToast } from '@/utils/errorToast';
import {
    ARTIFACT_UPLOAD_ACCEPT,
    ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION,
    MAX_ARTIFACT_UPLOAD_SIZE_BYTES,
    getArtifactUploadFormat,
    isAllowedArtifactUploadFile,
} from '../artifactUpload';
import { isRequirementTerminated } from '../requirementLifecycle';
import { isArtifactLinkEntry, openArtifactLink } from '../artifactLinkUtils';

function resolveArtifactId(artifact: RequirementArtifactItem): string {
    return (artifact.artifactId || artifact.id || '').trim();
}

function resolveArtifactName(artifact: RequirementArtifactItem): string {
    return (artifact.name || artifact.fileName || '未命名附件').trim() || '未命名附件';
}


function PaperclipIcon() {
    return (
        <svg width="20" height="20" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path
                d="M13.7584 1.7549C14.6413 1.79701 15.6364 2.11205 16.3691 2.84458C17.019 3.49453 17.3399 4.3881 17.4042 5.20135C17.4659 5.98133 17.301 6.87421 16.7369 7.44908L16.7377 7.44989L9.62348 14.9198C9.61929 14.9242 9.61476 14.9285 9.61046 14.9328C8.18987 16.3534 6.37147 15.8352 5.63423 14.8522C4.87186 13.8353 5.14624 12.2957 6.05985 11.3822L11.7516 5.69045L12.812 6.75165L7.12023 12.4426C6.61081 12.9519 6.61715 13.6631 6.83459 13.953C7.07724 14.2762 7.83294 14.5843 8.5452 13.8765L15.6513 6.41555L15.6643 6.40171C15.8013 6.26453 15.954 5.88522 15.9093 5.31936C15.8667 4.78075 15.6539 4.25109 15.3087 3.90578C14.9033 3.50035 14.2978 3.28221 13.6868 3.25311C13.042 3.2224 12.5999 3.40591 12.4563 3.54934L5.34207 10.6644C5.32605 10.6804 5.30902 10.6955 5.29162 10.71C5.05393 10.9081 4.51106 11.5812 4.24018 12.4841C3.98049 13.3499 3.98407 14.3724 4.71056 15.3893C5.23918 16.1293 6.10531 16.5805 7.02908 16.7224C7.94654 16.8632 8.79548 16.6803 9.30692 16.3163L15.6643 9.95966L16.1949 10.4894L16.7247 11.02L10.3217 17.423C10.2967 17.4481 10.2695 17.4718 10.2412 17.493C9.32564 18.1794 8.0182 18.3917 6.80203 18.2051C5.57154 18.0162 4.30327 17.4002 3.48986 16.2617C2.43759 14.7888 2.44104 13.2619 2.80382 12.0528C3.14295 10.9225 3.80898 10.0203 4.28087 9.60321L11.3959 2.48895C11.9639 1.92112 12.9094 1.71447 13.7584 1.7549Z"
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

function DraftArtifactChip({
    name,
    isLink,
    canRemove,
    removing,
    loadingPreview,
    onPreview,
    onRemove,
}: {
    name: string;
    isLink?: boolean;
    canRemove: boolean;
    removing?: boolean;
    loadingPreview?: boolean;
    onPreview?: () => void;
    onRemove?: () => void;
}) {
    // 与需求详情的 AttachmentChip 保持同一形态（Figma 2310:291652）
    return (
        <span className="requirement-description-attachment inline-flex max-w-full shrink-0 items-center gap-1 rounded-full border-0 px-2 py-[5px]">
            <button
                type="button"
                className="flex min-w-0 cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-left no-underline"
                title={name}
                onClick={onPreview}
            >
                <span
                    className="flex size-4 shrink-0 items-center justify-center overflow-hidden text-[var(--color-icon-icon-secondary,#84888c)]"
                    aria-hidden
                >
                    {isLink ? <LinkIcon /> : <RequirementDocumentIcon />}
                </span>
                <span className="min-w-0 max-w-[260px] truncate text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]">
                    {loadingPreview ? '加载中…' : name}
                </span>
            </button>
            {canRemove ? (
                <button
                    type="button"
                    className="requirement-description-attachment-remove flex size-3 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 disabled:cursor-not-allowed disabled:opacity-60"
                    aria-label={`移除 ${name}`}
                    disabled={removing}
                    aria-busy={removing || undefined}
                    onClick={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        onRemove?.();
                    }}
                >
                    {removing ? (
                        <InlineLoading size={8} />
                    ) : (
                        <img src={attachmentCloseIconUrl} alt="" aria-hidden className="h-[8.064px] w-[8.061px]" />
                    )}
                </button>
            ) : null}
        </span>
    );
}

export interface WorkItemExecutionDescriptionPanelProps {
    requirement: Requirement;
    workItem: WorkItem;
    requirementNodeId: string;
    canUploadDraft?: boolean;
    uploadDisabledReason?: string;
    embeddedPreview?: boolean;
    /** 外部权限控制：有值表示描述/附件只读，title 展示该文案 */
    readOnlyReason?: string;
}

export function WorkItemExecutionDescriptionPanel({
    requirement,
    workItem,
    requirementNodeId,
    canUploadDraft = true,
    uploadDisabledReason,
    embeddedPreview = false,
    readOnlyReason,
}: WorkItemExecutionDescriptionPanelProps) {
    const workItemId = workItem.id;
    const requirementTerminated = isRequirementTerminated(requirement);
    const panelReadOnly = Boolean(readOnlyReason) || requirementTerminated;
    const [deletingId, setDeletingId] = useState<string | null>(null);
    const [uploadingGuard, setUploadingGuard] = useState(false);
    const [previewTarget, setPreviewTarget] = useState<{
        previewKey: string;
        fileName: string;
        body: string;
        format?: string;
        mimeType?: string;
        previewSource: ArtifactPreviewSource;
        loading?: boolean;
    } | null>(null);
    const fileInputRef = useRef<HTMLInputElement | null>(null);

    const inputArtifactsQuery = useRequirementArtifactsQuery(
        requirement.id,
        { workItemId, artifactType: REQUIREMENT_ARTIFACT_TYPES.WORK_ITEM_INPUT },
        { enabled: Boolean(requirement.id && workItemId) },
    );
    const uploadMutation = useUploadRequirementArtifactMutation(requirement.id);
    const deleteMutation = useDeleteRequirementArtifactMutation(requirement.id);
    const patchWorkItem = usePatchWorkItemMutation();
    const { resolveArtifactFile, isArtifactContentLoading } = useRequirementArtifactContent(requirement.id);
    const inputArtifacts = inputArtifactsQuery.data?.artifacts ?? [];


    const canUpload = !panelReadOnly && canUploadDraft && Boolean(requirementNodeId) && !uploadMutation.isPending;


    const openPreview = useCallback(async (artifact: RequirementArtifactItem) => {
        // LINK 产物没有存储对象，直接跳转而非拉取 content。
        if (isArtifactLinkEntry(artifact)) {
            if (!openArtifactLink(artifact.source_url ?? '')) {
                showNotification({ type: 'warning', message: '链接地址无效' });
            }
            return;
        }
        const artifactId = resolveArtifactId(artifact);
        const fileName = getRequirementArtifactFileName({
            name: resolveArtifactName(artifact),
            fileName: artifact.fileName,
            format: artifact.format,
            mimeType: artifact.mimeType,
        });
        const mimeType = getRequirementArtifactMimeType({
            name: resolveArtifactName(artifact),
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
        const previewKey = artifactId || resolveArtifactName(artifact);

        setPreviewTarget({
            previewKey,
            fileName,
            body: previewSupported && !artifactId ? artifact.body ?? '' : '',
            format: artifact.format,
            mimeType,
            previewSource,
            loading: previewSupported && Boolean(artifactId),
        });

        // 无 artifactId 时没有远程内容可加载（本地内联 body 在 unsupported 场景也拿不到）。
        if (!artifactId) return;

        try {
            const resolved = await resolveArtifactFile(
                {
                    artifactId,
                    name: resolveArtifactName(artifact),
                    fileName: artifact.fileName || resolveArtifactName(artifact),
                    body: artifact.body,
                    format: artifact.format,
                    mimeType: artifact.mimeType,
                },
                { forceRefresh: true, preferRemoteContent: true },
            );
            setPreviewTarget((current) => (
                current?.previewKey === previewKey
                    ? { ...current, ...resolved, previewSource, loading: false }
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
    }, [resolveArtifactFile]);

    const handleFilesSelected = async (files: FileList | null) => {
        if (!files || files.length === 0 || !canUpload) return;
        if (!requirementNodeId) {
            showNotification({ type: 'warning', message: uploadDisabledReason || '当前任务缺少节点 ID，暂不能上传' });
            return;
        }

        const selected = Array.from(files);
        setUploadingGuard(true);
        try {
            for (const file of selected) {
                if (!isAllowedArtifactUploadFile(file)) {
                    showNotification({
                        type: 'warning',
                        message: `仅支持上传 ${ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION} 格式文件`,
                    });
                    continue;
                }
                if (file.size > MAX_ARTIFACT_UPLOAD_SIZE_BYTES) {
                    showNotification({ type: 'warning', message: '本地产物不能超过 100 MiB' });
                    continue;
                }
                await uploadMutation.mutateAsync({
                    file,
                    nodeId: requirementNodeId,
                    title: file.name,
                    format: getArtifactUploadFormat(file.name),
                    workItemId,
                    artifactType: REQUIREMENT_ARTIFACT_TYPES.WORK_ITEM_INPUT,
                });
            }
            await inputArtifactsQuery.refetch();
            showNotification({ type: 'success', message: '本地物料已上传' });
        } catch (error) {
            showErrorToast(error, '本地产物上传失败');
        } finally {
            setUploadingGuard(false);
            if (fileInputRef.current) fileInputRef.current.value = '';
        }
    };

    const uploading = uploadingGuard || uploadMutation.isPending;

    const handleRemoveArtifact = async (artifact: RequirementArtifactItem) => {
        const artifactId = resolveArtifactId(artifact);
        if (!artifactId) {
            showNotification({ type: 'warning', message: '缺少附件 ID，无法删除' });
            return;
        }
        setDeletingId(artifactId);
        try {
            await deleteMutation.mutateAsync(artifactId);
            showNotification({ type: 'success', message: '附件已删除' });
        } catch (error) {
            showErrorToast(error, '删除附件失败');
        } finally {
            setDeletingId(null);
        }
    };

    return (
        <>
            <DetailDescriptionSection
                ownerId={workItem.id}
                value={workItem.description ?? ''}
                readOnly={panelReadOnly}
                placeholder="请输入描述"
                ariaLabel="编辑任务描述"
                projectId={requirement.projectId}
                persist={html => patchWorkItem.mutateAsync({ id: workItem.id, patch: { description: html } })}
            >
                <div className="detail-description-attachments flex flex-col gap-2">
                    {inputArtifactsQuery.isError ? (
                        <div role="status" className="flex min-h-8 items-center gap-2 text-[12px] text-[var(--color-text-text-secondary)]">
                            <span>附件加载失败</span>
                            <button
                                type="button"
                                aria-label="重新加载附件"
                                disabled={inputArtifactsQuery.isFetching}
                                className="cursor-pointer rounded border-0 bg-transparent px-1 py-1 text-[12px] text-[var(--color-text-text-brand)] hover:underline disabled:cursor-not-allowed disabled:opacity-50"
                                onClick={() => void inputArtifactsQuery.refetch()}
                            >
                                {inputArtifactsQuery.isFetching ? '重试中…' : '重试'}
                            </button>
                        </div>
                    ) : null}
                    {inputArtifactsQuery.isLoading ? (
                        <div className="flex items-center gap-2 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                            <InlineLoading />
                            <span>正在加载附件…</span>
                        </div>
                    ) : inputArtifacts.length > 0 ? (
                        <div className="flex flex-wrap items-center gap-2">
                            {inputArtifacts.map((artifact) => {
                                const artifactId = resolveArtifactId(artifact);
                                const name = resolveArtifactName(artifact);
                                return (
                                    <DraftArtifactChip
                                        key={artifactId || name}
                                        name={name}
                                        isLink={isArtifactLinkEntry(artifact)}
                                        canRemove={!panelReadOnly}
                                        removing={deletingId === artifactId}
                                        loadingPreview={isArtifactContentLoading(artifactId)}
                                        onPreview={() => void openPreview(artifact)}
                                        onRemove={() => void handleRemoveArtifact(artifact)}
                                    />
                                );
                            })}
                        </div>
                    ) : null}

                    <input
                        ref={fileInputRef}
                        type="file"
                        multiple
                        accept={ARTIFACT_UPLOAD_ACCEPT}
                        className="hidden"
                        onChange={(event) => {
                            void handleFilesSelected(event.target.files);
                        }}
                    />
                    {/* 禁用按钮收不到悬停，提示挂在外层 span 上，禁用原因同样可见 */}
                    <Tooltip
                        zIndex={1300}
                        multiline
                        w={320}
                        events={{ hover: true, focus: true, touch: false }}
                        label={
                            panelReadOnly
                                ? (readOnlyReason || '当前无法上传本地物料')
                                : !canUpload
                                    ? (uploadDisabledReason || '当前无法上传本地物料')
                                    : `上传本地物料（${ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION}）`
                        }
                    >
                        <span className="inline-flex self-start">
                            <button
                                type="button"
                                className="requirement-description-upload"
                                aria-label="上传本地物料"
                                disabled={panelReadOnly || !canUpload || uploading}
                                onClick={() => {
                                    if (panelReadOnly) return;
                                    fileInputRef.current?.click();
                                }}
                            >
                                <span className="requirement-description-upload-icon">{uploading ? <InlineLoading /> : <PaperclipIcon />}</span>
                                <span>上传附件</span>
                            </button>
                        </span>
                    </Tooltip>
                </div>
            </DetailDescriptionSection>

            {previewTarget ? (
                <ArtifactPreviewModal
                    open
                    fileName={previewTarget.fileName}
                    body={previewTarget.body}
                    format={previewTarget.format}
                    mimeType={previewTarget.mimeType}
                    loading={previewTarget.loading}
                    previewSource={previewTarget.previewSource}
                    zIndex={embeddedPreview ? ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX : undefined}
                    onClose={() => setPreviewTarget(null)}
                />
            ) : null}
        </>
    );
}
