import '@/ui/detailSectionActionButton.css';
/**
 * @file src/views/project-space/project-manage/detail/components/ProjectDetailOverviewPanel.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情概览 Tab：进展、描述与文档
 * @owner miquel-fe
 */
import { useCallback, useEffect, useState } from 'react';
import { Avatar, showNotification } from '@gate/gate-ui';
import type { Project } from '@/api/requirementApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import {
    useDeleteActivityTopicMutation,
    useUpdateActivityTopicMutation,
    type ActivityMentionUser,
    type ActivityTimelineItem,
} from '@/api/activityApi';
import { ActivityComposer, type ActivityComposerSubmission } from '@/components/activity/ActivityComposer';
import { ActivityContent } from '@/components/activity/activityTimelineShared';
import { ProjectProgressHealthSelector } from '@/components/activity/ProjectProgressHealthSelector';
import { ProjectProgressHealthStatus } from '@/components/activity/ProjectProgressHealthStatus';
import { DetailDescriptionSection } from '@/views/requirement-lifecycle/DetailDescriptionSection';
import '@/components/detailDescription.css';
import { formatCommentTime } from '../detailFormModel';
import { ProjectDescriptionAttachments } from './ProjectDescriptionAttachments';
import { ProjectDocumentsPanel } from './ProjectDocumentsPanel';
import { DangerConfirmDialog, PopupMenu } from '@/ui';

export interface ProjectDetailOverviewPanelProps {
    projectForDisplay: Project;
    latestProgress?: ActivityTimelineItem;
    /** 仅 PMO / 超管可编辑、删除最新项目进展。 */
    canManageProjectProgress?: boolean;
    /** 与项目进展发布权限一致：描述、附件、文档等概览字段。 */
    canEditProjectFields?: boolean;
    onSaveDescription: (description: string) => Promise<unknown>;
}

export function ProjectDetailOverviewPanel({
    projectForDisplay,
    latestProgress,
    canManageProjectProgress = false,
    canEditProjectFields = false,
    onSaveDescription,
}: ProjectDetailOverviewPanelProps) {
    const descriptionSource = projectForDisplay.description || projectForDisplay.background || '';
    const [progressEditing, setProgressEditing] = useState(false);
    const [progressRiskType, setProgressRiskType] = useState<string>();
    const [progressDeleteOpen, setProgressDeleteOpen] = useState(false);
    const activeUsers = useAllUsersQuery({ status: 'ACTIVE', pageSize: 100 });
    const updateProgress = useUpdateActivityTopicMutation();
    const deleteProgress = useDeleteActivityTopicMutation();

    const fetchMentions = useCallback(async (query: string): Promise<ActivityMentionUser[]> => {
        const keyword = query.trim().toLocaleLowerCase();
        return (activeUsers.data ?? [])
            .filter((user) => !keyword
                || user.username.toLocaleLowerCase().includes(keyword)
                || user.userKey.toLocaleLowerCase().includes(keyword))
            .map((user) => ({ id: user.id, username: user.username, avatarUrl: user.avatarUrl }));
    }, [activeUsers.data]);

    useEffect(() => {
        setProgressEditing(false);
        setProgressRiskType(undefined);
        setProgressDeleteOpen(false);
    }, [latestProgress?.id]);

    const isLatestProjectProgress = latestProgress?.itemType === 'topic' && latestProgress.subType === 'progress';
    const canEditProgress = isLatestProjectProgress && canManageProjectProgress;
    const canDeleteProgress = isLatestProjectProgress && canManageProjectProgress;

    const saveLatestProgress = async (payload: ActivityComposerSubmission) => {
        if (!latestProgress || !payload.canSubmit) return;
        try {
            await updateProgress.mutateAsync({
                id: latestProgress.id,
                objectType: 'project',
                objectId: projectForDisplay.id,
                content: payload.content,
                contentFormat: payload.contentFormat,
                mentionedUserIds: payload.mentionedUserIds,
                riskType: progressRiskType,
            });
            setProgressEditing(false);
            setProgressRiskType(undefined);
            showNotification({ type: 'success', message: '项目进展已更新' });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '项目进展更新失败' });
            throw error;
        }
    };

    const confirmDeleteLatestProgress = async () => {
        if (!latestProgress) return;
        try {
            await deleteProgress.mutateAsync({
                id: latestProgress.id,
                objectType: 'project',
                objectId: projectForDisplay.id,
            });
            setProgressDeleteOpen(false);
            showNotification({ type: 'success', message: '项目进展已删除' });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '项目进展删除失败' });
        }
    };

    return (
        <div className="flex flex-col gap-6">
            <section className="flex flex-col gap-4 rounded-xl border border-solid border-[var(--color-line-border-subtle)] bg-[linear-gradient(180deg,rgba(0,217,255,0.06)_0%,rgba(0,217,255,0)_100%)] px-4 py-3">
                <div className="flex h-8 items-center text-[14px] font-semibold text-[var(--app-text)]">最新进展</div>
                {latestProgress ? (
                    <div className="flex flex-col gap-2">
                        <div className="flex h-8 items-center justify-between gap-2">
                            <div className="flex min-w-0 items-center gap-1">
                                <Avatar
                                    autoContrast
                                    name={(latestProgress.author ?? latestProgress.actor)?.name || '项目成员'}
                                    rounded
                                    size={20}
                                    src={(latestProgress.author ?? latestProgress.actor)?.avatarUrl || undefined}
                                />
                                <span className="truncate text-[14px] font-medium leading-[1.3] text-[var(--app-text)]">{(latestProgress.author ?? latestProgress.actor)?.name || '项目成员'}</span>
                                <span className="shrink-0 text-[12px] leading-[1.3] text-[var(--app-text-muted)]">{formatCommentTime(latestProgress.createdAt)}</span>
                                {!progressEditing ? (
                                    <ProjectProgressHealthStatus riskType={latestProgress.detail?.riskType} />
                                ) : null}
                            </div>
                            {canEditProgress || canDeleteProgress ? (
                                <PopupMenu>
                                    <PopupMenu.Trigger>
                                        <button aria-label="项目进展更多操作" className="detail-section-action-button" type="button">
                                            <svg aria-hidden height="14" width="14" viewBox="0 0 14 14" fill="none" xmlns="http://www.w3.org/2000/svg">
                                                <path d="M0.875 6.125H2.625V7.875H0.875V6.125Z" fill="currentColor" />
                                                <path d="M6.125 6.125H7.875V7.875H6.125V6.125Z" fill="currentColor" />
                                                <path d="M11.375 6.125H13.125V7.875H11.375V6.125Z" fill="currentColor" />
                                            </svg>
                                        </button>
                                    </PopupMenu.Trigger>
                                    <PopupMenu.Content
                                        align="end"
                                        menu={[
                                            ...(canEditProgress ? [{
                                                key: 'edit',
                                                label: '编辑进展',
                                                onClick: () => {
                                                    setProgressRiskType(latestProgress.detail?.riskType);
                                                    setProgressEditing(true);
                                                },
                                            }] : []),
                                            ...(canDeleteProgress ? [{ key: 'delete', label: '删除进展', onClick: () => setProgressDeleteOpen(true) }] : []),
                                        ]}
                                    />
                                </PopupMenu>
                            ) : null}
                        </div>
                        {progressEditing ? (
                            <ActivityComposer
                                compact
                                editing
                                editorGapClassName="!gap-1"
                                editorLeading={(
                                    <ProjectProgressHealthSelector
                                        value={progressRiskType}
                                        onChange={setProgressRiskType}
                                    />
                                )}
                                fetchMentions={fetchMentions}
                                objectId={projectForDisplay.id}
                                objectType="project"
                                submitting={updateProgress.isPending}
                                value={latestProgress.content?.raw ?? ''}
                                onCancel={() => {
                                    setProgressEditing(false);
                                    setProgressRiskType(undefined);
                                }}
                                onSubmit={saveLatestProgress}
                            />
                        ) : (
                            <ActivityContent
                                className="activity-timeline__content"
                                content={latestProgress.content}
                                mentionedUsers={latestProgress.mentionedUsers}
                            />
                        )}
                    </div>
                ) : (
                    <div className="text-[13px] text-[var(--app-text-muted)]">暂无项目进展</div>
                )}
                <DangerConfirmDialog
                    cancelText="取消"
                    confirmText="删除"
                    description="确定删除这条项目进展吗？"
                    loading={deleteProgress.isPending}
                    open={progressDeleteOpen}
                    title="删除项目进展"
                    onConfirm={() => void confirmDeleteLatestProgress()}
                    onOpenChange={setProgressDeleteOpen}
                />
            </section>

            <DetailDescriptionSection
                ownerId={projectForDisplay.id}
                value={descriptionSource}
                readOnly={!canEditProjectFields}
                placeholder="请输入项目描述"
                ariaLabel="编辑项目描述"
                emptyLabel="暂无项目描述"
                normalize={html => html.trim()}
                projectId={projectForDisplay.id}
                persist={onSaveDescription}
            >
                <ProjectDescriptionAttachments projectId={projectForDisplay.id} readOnly={!canEditProjectFields} />
            </DetailDescriptionSection>

            <ProjectDocumentsPanel projectId={projectForDisplay.id} readOnly={!canEditProjectFields} />
        </div>
    );
}
