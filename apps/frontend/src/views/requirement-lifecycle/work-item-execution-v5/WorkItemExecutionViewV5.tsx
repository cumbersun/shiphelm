import { ExecutionSurface } from '@/lib/analytics/executionUsage';
import { WORKFLOW_COMPLETION_TASK_PARAM, WORKFLOW_COMPLETION_NOTICE } from '../../requirement-workflow/taskCompletionEntry';
import { workflowAccessReason } from '../../requirement-workflow/workflowAccess';
import { WorkflowAccessNotice } from '../../requirement-workflow/WorkflowAccessNotice';
import { lazy, Suspense, useCallback, useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { useAnalyticsView } from '@/lib/analytics/AnalyticsRuntime';
import { TASK_EVENTS } from '@/lib/analytics';
import { Tabs, Tooltip, useNotifications } from '@gate/gate-ui';
import { MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES, MANAGEMENT_PRIMARY_TAB_SIZE } from '@/components/advanced-entity/managementListStyles';
import { useSearchParams } from 'react-router-dom';
import { motion, useReducedMotion } from 'framer-motion';
import { ArrowLeft, PanelRight, X } from 'lucide-react';
import './WorkItemExecutionViewV5.css';
import '@/ui/detailDrawerHeader.css';
import { ActivityTimelinePanel } from '@/components/activity/ActivityTimelinePanel';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { DetailDrawerSkeleton } from '@/ui';
import { DetailNumberCopy } from '../DetailNumberCopy';
import { useDocumentTitle } from '@/views/navigation';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { isRequirementTerminated } from '../requirementLifecycle';
import { LocalToolsHeaderButton } from './LocalToolsHeaderButton';
import { MulticaHeaderButton } from './MulticaHeaderButton';
import { WorkItemExecutionDescriptionPanel } from './WorkItemExecutionDescriptionPanel';
import { WorkItemExecutionDocumentsPanel } from './WorkItemExecutionDocumentsPanel';
import { WorkItemRequirementStagePanel } from './WorkItemRequirementStagePanel';
import { WorkItemExecutionSidebarV5 } from './WorkItemExecutionSidebarV5';
import { isReviewWorkItem } from '../requirementReviewFlow';
import { RequirementInfoReviewWorkspace } from './RequirementInfoReviewWorkspace';
import { RequirementCollaborationAssessmentWorkspace } from './RequirementCollaborationAssessmentWorkspace';
import { useRequirementQualityReviewQuery } from '@/api/requirementQualityReviewApi';
import { RequirementQualityReviewWorkspace } from './RequirementQualityReviewWorkspace';
import '../../local-conversation/execution.css';
import { WorkflowLoading } from '../../requirement-workflow/WorkflowLoading';
import { WorkflowManualCompletion } from '../../requirement-workflow/WorkflowManualCompletion';
import { useTaskWorkflow } from '../../requirement-workflow/runtimeApi';
const RequirementWorkflow = lazy(() => import('../../requirement-workflow/ManualWorkflow').then((module) => ({ default: module.ManualWorkflow })));
const ExecutionWorkspace = lazy(() => import('../../local-conversation/ExecutionWorkspace').then((module) => ({ default: module.ExecutionWorkspace })));

/**
 * Figma 2078:369801 里的 icon_chevron_right —— 18×18 图标框内墨迹 7.52×13.68。
 * 原始路径朝左，靠 -scale-x-100 翻成朝右（与设计组件本身的做法一致）。
 */
function ExecutionBreadcrumbArrowIcon() {
    return (
        <svg
            viewBox="0 0 7.51667 13.6829"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            className="h-[13.683px] w-[7.517px] -scale-x-100"
            aria-hidden
            focusable="false"
        >
            <path
                d="M6.56166 0L7.51667 0.955008L1.63021 6.84146L7.51667 12.7279L6.56166 13.6829L0.1977 7.31897C-0.0658975 7.05537 -0.0659021 6.62756 0.197699 6.36396L6.56166 0Z"
                fill="currentColor"
            />
        </svg>
    );
}

export interface WorkItemExecutionViewV5Props {
    requirement: Requirement;
    workItem: WorkItem | undefined;
    workItemLoading?: boolean;
    workItemError?: boolean;
    onRetry?: () => void;
    /** 嵌入需求抽屉时为 true；全屏路由页为 false */
    embeddedPreview?: boolean;
    headerExtra?: ReactNode;
    headerPrompt?: ReactNode;
    initialCommentId?: string;
    initialParentCommentId?: string;
    onReturnToList?: () => void;
    onBackToRequirement: () => void;
    onOpenRelatedRequirement?: (requirementId: string) => void;
    onInformationReviewConfirmed?: () => void;
    onPatchRequirement?: (patch: Partial<Requirement> | Record<string, unknown>) => void;
}

/**
 * 任务执行页 V5 视图。
 * 板块 UI 参照需求详情布局自行实现，不引用需求详情面板组件。
 */
export function WorkItemExecutionViewV5({
    requirement,
    workItem,
    workItemLoading = false,
    workItemError = false,
    onRetry,
    embeddedPreview = false,
    headerExtra,
    headerPrompt,
    initialCommentId,
    initialParentCommentId,
    onReturnToList,
    onBackToRequirement,
    onOpenRelatedRequirement,
    onInformationReviewConfirmed,
    onPatchRequirement,
}: WorkItemExecutionViewV5Props) {
    useAnalyticsView(TASK_EVENTS.OPEN, workItem?.id, { work_item_id: workItem?.id, requirement_id: requirement.id, space_id: requirement.spaceId, project_id: requirement.projectId });
    const reducedMotion = useReducedMotion();
    const [propertiesOpen, setPropertiesOpen] = useState(false);
    const [executionControls, setExecutionControls] = useState<HTMLDivElement | null>(null);
    const [executionParams, setExecutionParams] = useSearchParams();
    const workflowTaskId = workItem && !['review', 'bug'].includes(workItem.workItemType || '') ? workItem.id : undefined;
    const currentUser = useCurrentUserStore((state) => state.user);
    const workflowQuery = useTaskWorkflow(workflowTaskId, { assigneeId: workItem?.assigneeUserId, userId: currentUser?.userId });
    const accessReason = workflowAccessReason(workflowQuery.data, workflowQuery.error, workItem?.assigneeUserId, currentUser?.userId);
    // 未返回绑定信息不等于没有 Workflow；已有数据的后台刷新则保留当前页面。
    const workflowUnresolved = Boolean(workflowTaskId) && workflowQuery.data === undefined;
    const workflowLoadError = workflowUnresolved && workflowQuery.isError;
    const pageReady = Boolean(workItem) && !workItemLoading && !workItemError && !workflowUnresolved && !accessReason;
    const showWorkflow = Boolean(workflowQuery.data?.publication);
    const activeTab = !pageReady ? null : showWorkflow ? 'workflow' : executionParams.get('task_tab') === 'execution' ? 'execution' : 'detail';
    const executionTab = activeTab === 'execution';
    const workflowTab = activeTab === 'workflow';
    const { showNotification: notifyCompletion } = useNotifications();
    const completionNoticeShown = useRef(false);
    const completionTarget = executionParams.get(WORKFLOW_COMPLETION_TASK_PARAM);
    useEffect(() => {
        if (!completionTarget) { completionNoticeShown.current = false; return; }
        if (!pageReady || !workflowTab || completionTarget !== workItem?.id || completionNoticeShown.current) return;
        completionNoticeShown.current = true;
        if (workItem.status !== 'completed' && workflowQuery.data?.instance?.status !== 'COMPLETED') {
            notifyCompletion({ type: 'warning', message: WORKFLOW_COMPLETION_NOTICE });
        }
        setExecutionParams(previous => {
            const next = new URLSearchParams(previous);
            next.delete(WORKFLOW_COMPLETION_TASK_PARAM);
            return next;
        }, { replace: true });
    }, [completionTarget, pageReady, workflowTab, workItem?.id, workItem?.status, workflowQuery.data?.instance?.status, setExecutionParams, notifyCompletion]);

    const setExecutionTab = (active: string) => setExecutionParams((previous) => {
        const next = new URLSearchParams(previous);
        if (active !== 'detail') next.set('task_tab', active);
        else next.delete('task_tab');
        return next;
    }, { replace: true });
    const propertiesId = useId();
    const propertiesToggleRef = useRef<HTMLButtonElement>(null);
    const closeProperties = () => {
        setPropertiesOpen(false);
        propertiesToggleRef.current?.focus();
    };
    const requirementTitle = requirement.title || '需求详情';
    const workItemTitle = workItem?.title || workItem?.nodeTitle || '任务';
    const [composerContainer, setComposerContainer] = useState<HTMLDivElement | null>(null);
    const handleComposerContainerRef = useCallback((node: HTMLDivElement | null) => {
        setComposerContainer(node);
    }, []);
    useDocumentTitle(embeddedPreview ? null : (workItem?.title || workItem?.nodeTitle || requirement.title));
    const backLabel = onReturnToList ? '返回列表' : '返回需求详情';
    const badgeText = requirement.requirementNo?.trim() || '';
    // 属性面板固定 284px；左侧留白由 detailLayout.css 统一为宽屏 24px / 窄屏 16px
    // （aside 是 box-border；scrollbar-gutter:stable 会在内容盒里常驻预留 11px）
    const sidebarWidthClass = 'w-[284px] shrink-0';
    const workItemAssigneeMatch = Boolean(
        workItem?.assigneeUserId
        && currentUser?.userId
        && workItem.assigneeUserId === currentUser.userId,
    );
    const reviewReadOnly = Boolean(workItem && isReviewWorkItem(workItem));
    const isInformationReview = workItem?.review?.reviewType === 'REQUIREMENT_INFO_REVIEW';
    const isQualityReview = workItem?.review?.reviewType === 'REQUIREMENT_QUALITY_REVIEW';
    const qualityReviewQuery = useRequirementQualityReviewQuery(workItem?.id ?? '', isQualityReview);
    const isCollaborationReview = workItem?.review?.reviewType === 'REQUIREMENT_COLLABORATION_ASSESSMENT';
    const collaborationWorkItemId = qualityReviewQuery.data?.collaborationWorkItemId;
    const isTaskCompleted = workItem?.status === 'completed';
    const requirementTerminated = isRequirementTerminated(requirement);
    // 需求已完成后仍允许补完遗留任务；已完成任务不能重新打开。
    const requirementCompleted = requirement.status === 'completed';
    const taskStatusFrozen = requirementCompleted && workItem?.status !== 'pending' && workItem?.status !== 'in_progress';
    // 通用只读原因：有值表示禁止操作，title 展示该文案；undefined 表示可操作。
    // 「任务已完成」不在其中；任务状态和需求完成后的文档权限分别在下方收紧。
    const readOnlyReason = reviewReadOnly
        ? '评审中，无法操作'
        : requirementTerminated
            ? '需求已终止，无法操作'
            : !workItemAssigneeMatch
                ? '非责任人，无法操作'
                : undefined;
    // 状态字段：责任人可继续流转遗留任务；评审、终止需求及完成需求中的已完成任务保持只读。
    const statusEditable = Boolean(workItem) && !reviewReadOnly && workItemAssigneeMatch && !requirementTerminated && !taskStatusFrozen;
    // 状态字段专属只读原因；优先于通用 readOnlyReason 展示。
    const statusReadOnlyReason = reviewReadOnly
        ? 'AI 审查任务状态由系统管理'
        : taskStatusFrozen
            ? '需求已完成，无法修改任务状态'
            : undefined;
    const workItemAllowsAction = Boolean(workItem?.canExecute || (workItem && workItemAssigneeMatch));
    const uploadDisabledReason = reviewReadOnly
        ? '评审中，无法上传'
        : requirementTerminated
            ? '需求已终止，无法上传'
            : !workItem?.requirementNodeId
                    ? '当前任务缺少节点 ID，暂不能上传产物'
                    : workItemAllowsAction
                        ? ''
                        : (workItem?.executeDisabledReason || '当前用户不是该子任务负责人，无法上传产物');
    const canUploadArtifact = Boolean(workItem?.requirementNodeId) && !reviewReadOnly && workItemAllowsAction && !requirementTerminated;
    // 任务完成后仍可维护文档；整个需求完成后按后端冻结规则保持只读。
    const documentsReadOnlyReason = readOnlyReason
        || (requirementCompleted ? '需求已完成，无法操作文档' : undefined);
    const documentsUploadDisabledReason = documentsReadOnlyReason || uploadDisabledReason;
    const canUploadFinalArtifact = canUploadArtifact && !documentsReadOnlyReason;

    return (
        <ExecutionSurface.Provider value={embeddedPreview ? 'requirement_detail' : 'execution_page'}><motion.div className="detail-layout task-detail-view relative flex min-h-0 min-w-0 flex-1 flex-col" initial={{ opacity: reducedMotion ? 1 : 0 }} onKeyDown={(event) => { if (!event.defaultPrevented && event.currentTarget.contains(event.target as Node) && propertiesOpen && event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); closeProperties(); } }} animate={{ opacity: 1 }} transition={{ duration: reducedMotion ? 0 : 0.12 }}>
            <div data-detail-header="" className="task-detail-header detail-header-compact flex shrink-0 items-center gap-3 px-8">
                <Tooltip label={backLabel} position="bottom">
                    <button type="button" aria-label={backLabel} className="task-detail-icon-button" onClick={onReturnToList ?? onBackToRequirement}>
                        <ArrowLeft size={16} aria-hidden />
                    </button>
                </Tooltip>
                <div className="flex min-w-0 flex-1 items-center gap-2">
                    <nav
                        aria-label="任务位置"
                        className="flex min-w-0 items-center gap-1.5 text-[16px] font-semibold leading-6"
                    >
                        <button
                            type="button"
                            className="task-detail-breadcrumb-parent min-w-0 max-w-[min(28vw,280px)] cursor-pointer truncate text-[var(--color-text-text-secondary,#84888c)] transition-colors hover:text-[var(--color-text-text-primary,#070808)]"
                            title={requirementTitle}
                            onClick={onBackToRequirement}
                        >
                            {requirementTitle}
                        </button>
                        <span
                            className="task-detail-breadcrumb-arrow flex size-[18px] shrink-0 items-center justify-center text-[var(--color-text-text-tertiary,#a0a3a7)]"
                            aria-hidden
                        >
                            <ExecutionBreadcrumbArrowIcon />
                        </span>
                        <span
                            className="min-w-0 max-w-[min(40vw,520px)] truncate text-[var(--color-text-text-primary,#070808)]"
                            title={workItemLoading ? undefined : workItemTitle}
                        >
                            {workItemLoading ? <span aria-label="正在加载任务" className="inline-block h-4 w-24 rounded bg-[var(--color-cmpt-button-soft)]" /> : workItemTitle}
                        </span>
                    </nav>
                    {badgeText ? (
                        <DetailNumberCopy
                            key={workItem?.id ?? requirement.id}
                            value={badgeText}
                            label="需求编号"
                            className="task-detail-badge"
                        />
                    ) : null}
                </div>
                <div className="task-detail-toolbar detail-header-toolbar flex shrink-0 items-center">
                    <button ref={propertiesToggleRef} type="button" aria-label="任务属性" aria-controls={propertiesId} aria-expanded={propertiesOpen} className="task-detail-icon-button task-detail-properties-toggle" onClick={() => setPropertiesOpen((value) => !value)}><PanelRight size={16} aria-hidden /></button>
                    {workItem && activeTab === 'detail' ? (
                        <div className="task-detail-local-tools flex items-center gap-[8px]">
                        <LocalToolsHeaderButton
                            requirementId={requirement.id}
                            requirement={requirement}
                            workItem={workItem}
                            disabledReason={reviewReadOnly
                                ? 'AI 审查任务不可使用本地工具'
                                : isTaskCompleted
                                    ? '当前任务已完成禁止操作'
                                    : undefined}
                        />
                        <MulticaHeaderButton
                            requirement={requirement}
                            workItem={workItem}
                            disabledReason={reviewReadOnly
                                ? 'AI 审查任务不可使用 Multica'
                                : isTaskCompleted
                                    ? '当前任务已完成禁止操作'
                                    : undefined}
                        />
                        </div>
                    ) : null}
                    {showWorkflow && workItem && workItemAssigneeMatch && !requirementTerminated && !requirementCompleted && <WorkflowManualCompletion workItem={workItem} projectId={requirement.projectId} onCompleted={onBackToRequirement} />}
                    {workItem && (executionTab || workflowTab) && <div className="task-panel-controls-slot" ref={setExecutionControls} />}
                    {pageReady && !workflowTab && headerPrompt}
                    {headerExtra}
                </div>
            </div>
            <div className="h-px shrink-0 bg-[var(--color-line-divider-strong)]" aria-hidden />

            {pageReady && !showWorkflow && <div className="cli-task-toolbar"><Tabs className="cli-task-tabs" type="primary" size={MANAGEMENT_PRIMARY_TAB_SIZE} removeTabsPx removeAnimation classNames={MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES} value={activeTab} onChange={(value) => { if (value) setExecutionTab(value); }}>
                <Tabs.List aria-label="任务页面">
                    <Tabs.Tab value="detail">详情</Tabs.Tab>
                    <Tabs.Tab value="execution">执行</Tabs.Tab>
                </Tabs.List>
            </Tabs></div>}

            <div className="task-detail-body relative flex min-h-0 min-w-0 flex-1 overflow-hidden">
                {workItemLoading ? (
                    // 标题栏此时已是真实内容，只给下半部分占位（与需求详情同一套几何）
                    <DetailDrawerSkeleton withHeader={false} />
                ) : workItemError || !workItem ? (
                    <div className="flex flex-1 flex-col items-center justify-center gap-3 px-8 text-center">
                        <p className="text-[14px] text-[var(--color-text-text-secondary,#84888c)]">
                            {workItemError ? '任务加载失败' : '未找到对应任务'}
                        </p>
                        {onRetry && workItemError && <button type="button" className="cursor-pointer rounded-full border-0 bg-[var(--color-cmpt-button-soft)] px-4 py-2 text-[var(--color-text-text-primary)]" onClick={onRetry}>重试</button>}
                        <button
                            type="button"
                            className="cursor-pointer text-[13px] text-[var(--color-text-text-primary,#070808)] underline-offset-2 hover:underline"
                            onClick={onBackToRequirement}
                        >
                            返回需求详情
                        </button>
                    </div>
                ) : accessReason ? (
                    <WorkflowAccessNotice reason={accessReason} onBack={onBackToRequirement} />
                ) : workflowLoadError ? (
                    <div role="alert" className="flex flex-1 flex-col items-center justify-center gap-3 px-8 text-center">
                        <p className="text-[14px] text-[var(--color-text-text-secondary,#84888c)]">任务 Workflow 配置加载失败，请重试</p>
                        <button type="button" disabled={workflowQuery.isFetching} className="cursor-pointer rounded-full border-0 bg-[var(--color-cmpt-button-soft)] px-4 py-2 text-[var(--color-text-text-primary)]" onClick={() => void workflowQuery.refetch()}>{workflowQuery.isFetching ? '重试中…' : '重试'}</button>
                    </div>
                ) : workflowUnresolved ? (
                    <div role="status" aria-label="正在加载任务页面" aria-busy="true" className="flex min-h-0 min-w-0 flex-1">
                        <DetailDrawerSkeleton withHeader={false} />
                    </div>
                ) : workflowTab ? (
                    <Suspense fallback={<WorkflowLoading controlsTarget={executionControls} />}><RequirementWorkflow onCompleted={onBackToRequirement} controlsTarget={executionControls} key={workItem.id} workItem={workItem} projectId={requirement.projectId} requirementStatus={requirement.status} /></Suspense>
                ) : executionTab ? (
                    <Suspense fallback={<DetailDrawerSkeleton withHeader={false} />}><ExecutionWorkspace key={workItem.id} requirementID={requirement.id} workItemID={workItem.id} taskTitle={workItemTitle} requirementNo={badgeText} nodeID={workItem.requirementNodeId} canUpload={canUploadFinalArtifact && !documentsReadOnlyReason} uploadDisabledReason={documentsReadOnlyReason || documentsUploadDisabledReason} controlsTarget={executionControls} /></Suspense>
                ) : (
                    <>
                        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
                            <main className="detail-layout-main task-detail-main min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto py-6 px-10 [scrollbar-gutter:stable]">
                                <div className="flex w-full min-w-0 flex-col gap-6">
                                    {isInformationReview ? (
                                        <RequirementInfoReviewWorkspace
                                            requirement={requirement}
                                            workItem={workItem}
                                            onConfirmed={onInformationReviewConfirmed ?? onBackToRequirement}
                                        />
                                    ) : null}
                                    {isQualityReview ? (
                                        <RequirementQualityReviewWorkspace workItem={workItem} />
                                    ) : null}
                                    {isQualityReview && collaborationWorkItemId ? (
                                        <RequirementCollaborationAssessmentWorkspace workItem={{ ...workItem, id: collaborationWorkItemId }} />
                                    ) : null}
                                    {isCollaborationReview ? (
                                        <RequirementCollaborationAssessmentWorkspace workItem={workItem} />
                                    ) : null}
                                    <WorkItemRequirementStagePanel
                                        workItem={workItem}
                                    />
                                    <WorkItemExecutionDescriptionPanel
                                        requirement={requirement}
                                        workItem={workItem}
                                        requirementNodeId={workItem.requirementNodeId}
                                        canUploadDraft={canUploadArtifact}
                                        uploadDisabledReason={uploadDisabledReason}
                                        embeddedPreview={embeddedPreview}
                                        readOnlyReason={readOnlyReason}
                                    />
                                    <WorkItemExecutionDocumentsPanel
                                        requirementId={requirement.id}
                                        workItemId={workItem.id}
                                        requirementNodeId={workItem.requirementNodeId}
                                        projectId={requirement.projectId}
                                        canUploadFinal={canUploadFinalArtifact}
                                        uploadDisabledReason={documentsUploadDisabledReason}
                                        embeddedPreview={embeddedPreview}
                                        readOnlyReason={documentsReadOnlyReason}
                                    />
                                    <ActivityTimelinePanel
                                        composerContainer={composerContainer}
                                        dockComposer
                                        embedded
                                        objectId={workItem.id}
                                        objectType="task"
                                        taskAssigneeUserId={workItem.assigneeUserId}
                                        initialCommentId={initialCommentId}
                                        initialParentCommentId={initialParentCommentId}
                                    />
                                </div>
                            </main>
                            <div
                                ref={handleComposerContainerRef}
                                className="detail-layout-composer task-detail-composer empty:hidden shrink-0 px-10 pt-4 pb-6"
                                data-activity-composer-dock
                            />
                        </div>
                        {propertiesOpen && <button type="button" tabIndex={-1} aria-label="收起任务属性" className="task-detail-properties-backdrop" onClick={closeProperties} />}
                        <aside id={propertiesId} data-open={propertiesOpen}
                            className={`task-detail-properties box-border min-h-0 overflow-x-hidden overflow-y-auto border-y-0 border-r-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-4 py-6 [scrollbar-gutter:stable] ${sidebarWidthClass}`}
                        >
                            <button type="button" aria-label="收起任务属性" className="task-detail-icon-button task-detail-properties-dismiss" onClick={closeProperties}><X size={16} aria-hidden /></button>
                            <WorkItemExecutionSidebarV5
                                requirement={requirement}
                                workItem={workItem}
                                readOnlyReason={reviewReadOnly ? 'AI 审查任务属性由系统管理' : readOnlyReason}
                                statusEditable={statusEditable}
                                statusReadOnlyReason={statusReadOnlyReason}
                                onOpenRequirement={onBackToRequirement}
                                onOpenRelatedRequirement={onOpenRelatedRequirement}
                                onPatchRequirement={onPatchRequirement}
                            />
                        </aside>
                    </>
                )}
            </div>
        </motion.div></ExecutionSurface.Provider>
    );
}
