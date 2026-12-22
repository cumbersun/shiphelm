/**
 * @file src/views/project-space/project-manage/detail/tabs/ProjectActivityTab.tsx
 * @module project-space/project-manage/detail
 * @description 项目动态页：复用 Moments 时间线，并补充项目进展发布模式。
 * @owner miquel-fe
 */
import { useCallback, useEffect, useState } from 'react';
import { Button, showNotification } from '@gate/gate-ui';
import {
    useActivityTimelineQuery,
    useCreateActivityCommentMutation,
    useCreateActivityTopicMutation,
    type ActivityMentionUser,
} from '@/api/activityApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import { useProjectEnumsQuery } from '@/api/projectEnumApi';
import { ActivityComposer, type ActivityComposerSubmission } from '@/components/activity/ActivityComposer';
import { showActivityCollabPublishFeedback } from '@/components/activity/activityCollabFeedback';
import { ActivityTimelinePanel } from '@/components/activity/ActivityTimelinePanel';
import { ensureActivityAttachmentsAreDraft } from '@/components/activity/activityAttachmentDraft';
import { ProjectProgressHealthSelector } from '@/components/activity/ProjectProgressHealthSelector';
import { toProjectEnumSelectOptions } from '../../projectEnumModel';
import {
    buildProjectActivityCreateInput,
    getProjectActivityComposerValue,
    type ProjectActivityMode,
} from './projectActivityModel';

export function ProjectActivityTab({
    projectId,
    initialCommentId,
    canPublishProgress = false,
}: {
    projectId: string;
    initialCommentId?: string;
    /** 仅当前项目 PMO 与系统管理员可切换并发布项目进展。 */
    canPublishProgress?: boolean;
}) {
    const [mode, setMode] = useState<ProjectActivityMode>('comment');
    const [riskType, setRiskType] = useState<string>();
    const activeUsers = useAllUsersQuery({ status: 'ACTIVE', pageSize: 100 });
    const { data: projectEnums } = useProjectEnumsQuery();
    const healthOptions = toProjectEnumSelectOptions(projectEnums?.healthStatus);
    const selectedHealth = healthOptions.find((option) => option.value === riskType) ?? healthOptions[0];
    const { data: collabTimeline } = useActivityTimelineQuery('project', projectId, {
        includeCollabSyncTargets: true, includeReplyPreview: false, includeSystemEvents: false, pageSize: 1,
    });
    const createComment = useCreateActivityCommentMutation();
    const createTopic = useCreateActivityTopicMutation();
    const submitting = createComment.isPending || createTopic.isPending;
    useEffect(() => {
        if (!canPublishProgress && mode === 'progress') {
            setMode('comment');
        }
    }, [canPublishProgress, mode]);

    const fetchMentions = useCallback(async (query: string): Promise<ActivityMentionUser[]> => {
        const keyword = query.trim().toLocaleLowerCase();
        return (activeUsers.data ?? [])
            .filter((user) => !keyword
                || user.username.toLocaleLowerCase().includes(keyword)
                || user.userKey.toLocaleLowerCase().includes(keyword))
            .map((user) => ({ id: user.id, username: user.username, avatarUrl: user.avatarUrl }));
    }, [activeUsers.data]);

    const submit = async (payload: ActivityComposerSubmission) => {
        try {
            const attachments = payload.collabSync ? payload.attachments : await ensureActivityAttachmentsAreDraft(payload.attachments, {
                objectType: 'project',
                objectId: projectId,
            });
            const input = buildProjectActivityCreateInput(mode, projectId, {
                content: payload.content,
                contentFormat: payload.contentFormat,
                mentionedUserIds: payload.mentionedUserIds,
                attachments,
                riskType: mode === 'progress' ? selectedHealth?.value : undefined,
            });
            if ('title' in input) {
                await createTopic.mutateAsync(input);
                showNotification({ type: 'success', message: '项目进展发布成功' });
                return;
            }
            const result = await createComment.mutateAsync({
                ...input, clientRequestId: payload.clientRequestId, collabSync: payload.collabSync,
            });
            showActivityCollabPublishFeedback(result.item?.collabSync);
            showNotification({ type: 'success', message: '动态发布成功' });
        } catch (error: unknown) {
            showNotification({
                type: 'error',
                message: error instanceof Error ? error.message : '发布失败，请重试',
            });
            throw error;
        }
    };

    return (
        <section className="flex h-full min-h-0 flex-col gap-4" aria-label="项目动态">
            <ActivityTimelinePanel
                embedded
                emptyVariant="compact"
                wrapperPadding={false}
                className="min-h-0 flex-1 overflow-y-auto [&>.activity-composer]:hidden"
                objectType="project"
                objectId={projectId}
                initialCommentId={initialCommentId}
                canManageProjectProgress={canPublishProgress}
            />
            <div className="shrink-0" data-activity-composer-dock>
                <ActivityComposer
                    collabTargets={mode === 'comment' ? collabTimeline?.collabSyncTargets : undefined}
                    compactFooter
                    flush
                    hideAvatar
                    iconOnlySubmit
                    key={`${projectId}:${mode}`}
                    objectType="project"
                    objectId={projectId}
                    fetchMentions={fetchMentions}
                    maxCharacters={1000}
                    submitting={submitting}
                    toolbarLeading={canPublishProgress ? (
                        <div className="flex items-center rounded-full bg-[var(--color-bg-secondary,var(--app-surface-alt,#f5f6f7))] p-0.5" aria-label="发布类型">
                            <Button className={mode === 'comment' ? '!rounded-full !bg-[var(--activity-composer-selection-bg,var(--color-bg-primary))] !px-3 !shadow-sm' : '!rounded-full !bg-transparent !px-3'} size="xs" style={{ height: 28, minHeight: 28 }} type="text" onClick={() => setMode('comment')}>动态</Button>
                            <Button className={mode === 'progress' ? '!rounded-full !bg-[var(--activity-composer-selection-bg,var(--color-bg-primary))] !px-3 !shadow-sm' : '!rounded-full !bg-transparent !px-3'} size="xs" style={{ height: 28, minHeight: 28 }} type="text" onClick={() => setMode('progress')}>项目进展</Button>
                        </div>
                    ) : undefined}
                    editorLeading={mode === 'progress' ? (
                        <ProjectProgressHealthSelector value={riskType} onChange={setRiskType} />
                    ) : undefined}
                    editorGapClassName={mode === 'progress' ? '!gap-1' : undefined}
                    value={getProjectActivityComposerValue(mode)}
                    onSubmit={submit}
                />
            </div>
        </section>
    );
}
