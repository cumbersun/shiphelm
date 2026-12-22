import { useContext, useMemo } from 'react';
import { NoticeDestination, useDetailArrival } from '@/lib/analytics/navigationUsage';
import { lazy, Suspense, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { NotificationGroup } from '@/api/notificationsApi';
import { fetchWorkItem } from '@/api/workItemsApi';
import { resolveWorkItemFlowNodeId } from '@/views/requirement-lifecycle/requirementReviewFlow';
import { useTaskContext } from '@/views/project-space/task-management/taskManagementRuntime';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { RightDrawer } from '@/ui';
import { DetailLoadState } from '@/ui/DetailLoadState';
import { REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH, REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH } from '@/views/requirement-lifecycle/requirementDetailPreview';
import feedbackStyles from '@/views/project-space/feedback/FeedbackDetail.module.css';

const RequirementDetail = lazy(() => import('@/views/requirement-lifecycle/RequirementDetailPreviewDrawer').then(m => ({ default: m.RequirementDetailPreviewDrawer })));
const BugDetail = lazy(() => import('@/views/project-space/bugs/BugDetailPreviewDrawer').then(m => ({ default: m.BugDetailPreviewDrawer })));
const ProjectDetail = lazy(() => import('@/views/project-space/project-manage/detail/ProjectDetailDrawer').then(m => ({ default: m.ProjectDetailDrawer })));
const TaskDetail = lazy(() => import('@/views/project-space/task-management/TaskDrawer').then(m => ({ default: m.TaskDrawer })));
const FeedbackDetail = lazy(() => import('@/views/project-space/feedback/FeedbackDetailPanel').then(m => ({ default: m.FeedbackDetailPanel })));

/** Keep the inbox mounted; reuse the workbench's drawers and activity focus contract. */
export function NotificationObjectDetail({ group, completeTask = false, onClose }: { group: NotificationGroup; completeTask?: boolean; onClose: () => void }) {
    const user = useCurrentUserStore(s => s.user);
    const context = useTaskContext(group.spaceId);
    const [fullscreen, setFullscreen] = useState(false);
    const [showRequirement, setShowRequirement] = useState(false);
    const workItem = useQuery({ queryKey: ['work-item', group.objectId], queryFn: () => fetchWorkItem(group.objectId), enabled: group.objectType === 'task', retry: false });
    const focus = group.kind === 'task_urge' ? {} : { initialCommentId: group.latestId || undefined, initialParentCommentId: group.rootId && group.rootId !== group.latestId ? group.rootId : undefined };
    const loading = <RightDrawer open width={REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH} onOpenChange={open => !open && onClose()}><DetailLoadState entity="详情" loading onRetry={() => {}} onClose={onClose} /></RightDrawer>;
    const notice = useContext(NoticeDestination);
    const nodeTask = workItem.data?.taskKind === 'operation' || completeTask;
    const nodeId = nodeTask && workItem.data ? resolveWorkItemFlowNodeId(workItem.data) : undefined;
    const scopedNotice = useMemo(() => notice && nodeTask ? { ...notice, nodeRequirement: group.requirementId } : notice, [notice, nodeTask, group.requirementId]);
    const missingNode = workItem.data?.taskKind === 'operation' && !nodeId;
    useDetailArrival('task', group.objectType === 'task' && (workItem.isError || missingNode) ? group.objectId : undefined, false, workItem.error ?? (missingNode || undefined));
    if (group.objectType === 'task' && (workItem.isPending || workItem.isError)) return <RightDrawer open width={REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH} onOpenChange={open => !open && onClose()}><DetailLoadState entity="任务" loading={workItem.isPending} error={workItem.error} onRetry={() => void workItem.refetch()} onClose={onClose} /></RightDrawer>;
    const operation = workItem.data?.taskKind === 'operation';
    if (operation && !nodeId) return <RightDrawer open width={REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH} onOpenChange={open => !open && onClose()}><DetailLoadState entity="任务" error={new Error('该操作任务缺少节点信息，无法定位需求节点')} onRetry={() => void workItem.refetch()} onClose={onClose} /></RightDrawer>;
    return <NoticeDestination.Provider value={scopedNotice}><Suspense fallback={loading}>
        {(group.objectType === 'requirement' || group.objectType === 'task') && <RequirementDetail open requirementId={group.objectType === 'task' ? group.requirementId : group.objectId}
            initialWorkItemId={group.objectType === 'task' && !completeTask && !operation && !showRequirement ? group.objectId : undefined} initialSelectedCardId={nodeId}
            initialCompleteWorkItemId={completeTask && group.kind === 'task_urge' ? group.objectId : undefined}
            {...(!operation && !showRequirement ? focus : {})} closeInitialWorkItemOnExit onInitialWorkItemBackToRequirement={() => setShowRequirement(true)}
            syncFullscreenWithUrl={false} showNavigation={false} width={REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH} withOverlay closeOnClickOutside overlayStyle={{ background: 'transparent' }} onOpenChange={open => !open && onClose()} />}
        {group.objectType === 'bug' && <BugDetail open bugId={group.objectId} {...focus} showNavigation={false} width={REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH} withOverlay closeOnClickOutside overlayStyle={{ background: 'transparent' }} onOpenChange={open => !open && onClose()} />}
        {group.objectType === 'project' && <ProjectDetail open projectId={group.objectId} {...focus} onClose={onClose} />}
        {group.objectType === 'mission' && <TaskDetail context={context} taskId={group.objectId} {...focus} onClose={onClose} />}
        {group.objectType === 'feedback' && user?.userId && <RightDrawer open onOpenChange={open => !open && onClose()} width={fullscreen ? 'calc(100vw - 20px)' : REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH} resize={{ storageKey: 'feedback-detail', minWidth: REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, disabled: fullscreen }} className={feedbackStyles.drawer} dataNodeId="feedback-detail-drawer">
            <FeedbackDetail id={group.objectId} currentUserId={user.userId} {...focus} onClose={onClose} fullscreen={fullscreen} onToggleFullscreen={() => setFullscreen(!fullscreen)} />
        </RightDrawer>}
    </Suspense></NoticeDestination.Provider>;
}
