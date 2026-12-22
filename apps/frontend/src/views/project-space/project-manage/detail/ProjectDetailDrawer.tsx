import { ProjectStatisticsSkeleton } from '@/ui/ContentSkeletons';
import { useDetailArrival } from '@/lib/analytics/navigationUsage';
import { canAssignRequirementToProject } from '@/api/projectRequirementAssignment';
import { DetailPageFrame } from '@/ui/DetailPageFrame';
import { DetailPreviewNavigation } from '@/ui/DetailPreviewNavigation';
import { drawerNavigationRight } from '@/ui/useDrawerResize';
import { RightDrawer } from '@/ui';
/**
 * @file src/views/project-space/project-manage/detail/ProjectDetailDrawer.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情抽屉/整页主壳：导航、概览与 Tab 编排
 * @owner miquel-fe
 */
import { lazy, Suspense, useRef, useCallback, useEffect, useMemo, useState, type CSSProperties, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Tabs, showNotification } from '@gate/gate-ui';
import { Form } from 'antd';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import {
    fetchDashboardRequirements,
} from '@/api/dashboardApi';
import {
    useDeleteProjectMutation,
    fetchProjectRelatedProjects,
    useProjectDetailQuery,
    useProjectsQuery,
    type Project,
} from '@/api/requirementApi';
import { useActivityTimelineQuery } from '@/api/activityApi';
import { useProjectEnumsQuery } from '@/api/projectEnumApi';
import { useReplaceWorkItemTagsMutation } from '@/api/tagApi';
import {
    getEditableBusinessTreeCascaderOptions,
    resolveBusinessLineOptionLabels,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import {
    BUG_ID_QUERY_PARAM,
    readOpenedRequirementId,
    REQUIREMENT_ID_QUERY_PARAM,
    resolveRequirementDetailPreviewAction,
} from '@/views/requirement-lifecycle/requirementDetailPreview';
import { useAgentOverlayStore } from '@/views/codrive-agent/store/agentOverlayStore';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { useAgentSessionStore } from '@/views/codrive-agent/store/agentSessionStore';
import {
    buildProjectAgentContextOverride,
    isProjectAgentContextOverride,
} from '../../projectAgentContext';
import {
    DEFAULT_PROJECT_DETAIL_TAB,
    PROJECT_DETAIL_PRIMARY_TAB_CLASS_NAMES,
    attachProjectReturnTo,
    buildProjectDeleteConfirm,
    buildProjectDetailNavigationPath,
    buildProjectDetailTabs,
    getProjectDetailDrawerLayoutMeta,
    PROJECT_DETAIL_PREVIEW_NAVIGATION_RIGHT,
    type ProjectDetailTabKey,
    getProjectDetailStatusMeta,
    mergeProjectFullscreenParams,
    readProjectFullscreen,
    safeProjectReturnPath,
    valueOrPending,
} from './ProjectDetailDrawerModel';
import {
    canDeleteProject as canUserDeleteProject,
    canEditProjectDetailFields,
    canEditProjectParticipantMembers,
    canManageProjectAsPmoOrAdmin,
    canManageProjectParticipantRoles,
} from './projectDetailPermissions';
import {
    projectToDetailFormValues,
    type ProjectDetailFormValues,
} from './detailFormModel';
import { ProjectDetailDrawerHeader } from './components/ProjectDetailDrawerHeader';
import { ProjectScheduleTab } from './gantt/projectGanttView';
import { ProjectDetailOverviewPanel } from './components/ProjectDetailOverviewPanel';
import { ProjectRequirementsTab } from './tabs/ProjectRequirementsTab';
import { ProjectMembersPanel } from './tabs/ProjectMembersPanel';
import { ProjectActivityTab } from './tabs/ProjectActivityTab';
import { ProjectDetailSidebar } from './ProjectDetailSidebar';
import { useProjectDetailFieldEdit } from './useProjectDetailFieldEdit';
import {
    buildProjectEnumLabelMap,
    toProjectEnumSelectOptions,
    toProjectLevelSelectOptions,
} from '../projectEnumModel';
import { DetailLoadState } from '@/ui/DetailLoadState';
import { RequirementConfirmDialogV5 } from '@/views/requirement-lifecycle/RequirementConfirmDialogV5';
import { ProjectDetailLayout, shouldDismissProjectDetail } from './components/ProjectDetailLayout';
import './ProjectDetailDrawer.css';

const DEFAULT_PROJECT_NAVIGATION_RIGHT = `calc(${PROJECT_DETAIL_PREVIEW_NAVIGATION_RIGHT} + 10px)`;

function ProjectPreviewNavigation({ previewIndex, projectIds, onProjectIdChange, style }: {
    previewIndex: number;
    projectIds: string[];
    onProjectIdChange?: (projectId: string) => void;
    style?: CSSProperties;
}) {
    return <DetailPreviewNavigation
        previousLabel="上一个项目" nextLabel="下一个项目"
        previousDisabled={previewIndex <= 0}
        nextDisabled={previewIndex < 0 || previewIndex >= projectIds.length - 1}
        onPrevious={() => onProjectIdChange?.(projectIds[previewIndex - 1])}
        onNext={() => onProjectIdChange?.(projectIds[previewIndex + 1])}
        style={style ?? { right: DEFAULT_PROJECT_NAVIGATION_RIGHT }}
    />;
}

const ProjectStatistics = lazy(() => import('./statistics/ProjectStatistics'));

function ProjectDetailShell({
    open,
    onClose,
    width,
    fullscreen,
    navigation,
    children,
}: {
    open: boolean;
    onClose: () => void;
    width: string;
    fullscreen: boolean;
    navigation?: (drawerWidth: string) => ReactNode;
    children: ReactNode;
}) {
    return (
        <RightDrawer
            open={open}
            onOpenChange={(nextOpen) => {
                if (!nextOpen) onClose();
            }}
            width={fullscreen ? 'calc(100vw - 20px)' : width}
            minWidth={fullscreen ? '0' : 'min(960px, calc(100vw - 20px))'}
            animateResize
            resize={{ storageKey: 'project-detail', minWidth: 960, disabled: fullscreen }}
            withOverlay={false}
            removeScrollLock
            closeOnClickOutside={false}
            trapped={false}
            className="project-detail-drawer"
            zIndex={1000}
            navigation={navigation}
        >
            <div className="flex h-full min-h-0 min-w-0 flex-col" aria-label="项目详情">
                {children}
            </div>
        </RightDrawer>
    );
}

export interface ProjectDetailDrawerProps {
    open?: boolean;
    onClose?: () => void;
    project?: Project | null;
    projectId?: string | null;
    mode?: 'drawer' | 'page';
    initialCommentId?: string;
    initialParentCommentId?: string;
    /** 嵌入工作台、查询视图等非项目列表路由时，由宿主接管项目切换。 */
    onOpenProject?: (projectId: string) => void;
    projectIds?: string[];
    onProjectIdChange?: (projectId: string) => void;
    showNavigation?: boolean;
}

export function ProjectDetailDrawer({
    open = true,
    onClose,
    project = null,
    projectId,
    mode = 'drawer',
    initialCommentId,
    onOpenProject,
    projectIds = [],
    onProjectIdChange,
    showNavigation = true,
}: ProjectDetailDrawerProps) {
    const navigate = useNavigate();
    const location = useLocation();
    const [searchParams, setSearchParams] = useSearchParams();
    const statisticsRequested = searchParams.get('projectTab') === 'statistics';
    const isPageMode = mode === 'page';
    const effectiveProjectId = project?.id ?? projectId ?? null;
    const isActive = isPageMode ? Boolean(effectiveProjectId) : open;
    const statisticsLeave = useRef<((proceed: () => void) => void) | null>(null);
    const [activeTab, setActiveTab] = useState<ProjectDetailTabKey>(DEFAULT_PROJECT_DETAIL_TAB);
    const [detailTags, setDetailTags] = useState<string[]>([]);
    const [healthValue, setHealthValue] = useState<string | null>(null);
    const [benefitValue, setBenefitValue] = useState<string | null>(null);
    const [relatedProjectIds, setRelatedProjectIds] = useState<string[]>([]);
    const [deleteProjectOpen, setDeleteProjectOpen] = useState(false);
    const [deleteRelatedRequirementCount, setDeleteRelatedRequirementCount] = useState(0);
    const [deleteRelatedProjects, setDeleteRelatedProjects] = useState<Project[]>([]);
    const isFullscreen = !isPageMode && readProjectFullscreen(searchParams);
    const syncFullscreenQuery = useCallback((next: boolean) => {
        setSearchParams(
            (current) => mergeProjectFullscreenParams(current, next),
            { replace: true },
        );
    }, [setSearchParams]);
    const [optimisticProject, setOptimisticProject] = useState<Project | null>(null);
    const [detailForm] = Form.useForm<ProjectDetailFormValues>();
    const queryClient = useQueryClient();
    const { data: detail, isLoading: isDetailLoading, error: detailError, isFetching: isDetailFetching, refetch: refetchDetail } = useProjectDetailQuery(
        effectiveProjectId,
        { enabled: isActive && Boolean(effectiveProjectId) },
    );
    const projectFromQuery = detail && detail.id === effectiveProjectId ? detail : null;
    useDetailArrival('project', isActive ? effectiveProjectId : undefined, Boolean(projectFromQuery), detailError);
    const projectForDisplay = useMemo(() => {
        if (!optimisticProject || optimisticProject.id !== effectiveProjectId) return projectFromQuery;
        if (!projectFromQuery || projectFromQuery.businessIds === optimisticProject.businessIds) return optimisticProject;
        return { ...optimisticProject, businessIds: projectFromQuery.businessIds };
    }, [effectiveProjectId, optimisticProject, projectFromQuery]);
    const spaceId = projectForDisplay?.spaceId
        ?? (project?.id === effectiveProjectId ? project.spaceId : undefined)
        ?? searchParams.get('spaceId')
        ?? undefined;
    const currentUser = useCurrentUserStore((state) => state.user);
    const currentUserRoles = currentUser?.roles;
    const { data: projectEnums } = useProjectEnumsQuery({ enabled: isActive, showAll: true });
    const statusLabels = useMemo(
        () => buildProjectEnumLabelMap(projectEnums?.status),
        [projectEnums?.status],
    );
    const statusOptions = useMemo(
        () => toProjectEnumSelectOptions(projectEnums?.status),
        [projectEnums?.status],
    );
    const projectTypeOptions = useMemo(
        () => toProjectEnumSelectOptions(projectEnums?.projectType),
        [projectEnums?.projectType],
    );
    const projectLevelOptions = useMemo(
        () => toProjectLevelSelectOptions(projectEnums?.projectLevel),
        [projectEnums?.projectLevel],
    );
    const healthOptions = useMemo(
        () => toProjectEnumSelectOptions(projectEnums?.healthStatus),
        [projectEnums?.healthStatus],
    );
    const benefitOptions = useMemo(
        () => toProjectEnumSelectOptions(projectEnums?.benefitAchievement),
        [projectEnums?.benefitAchievement],
    );
    const setAgentContextOverride = useAgentSessionStore((state) => state.setContextOverride);
    const { data: businessesData, isLoading: isBusinessesLoading } = useBusinessTreeQuery(
        spaceId,
        { enabled: isActive && Boolean(spaceId) },
    );
    const relatedProjectsQuery = useProjectsQuery(
        { spaceId },
        { enabled: isActive && Boolean(spaceId) },
    );
    const [requirementsTotal, setRequirementsTotal] = useState(0);
    const [previewRequirementId, setPreviewRequirementId] = useState<string | null>(
        () => readOpenedRequirementId(searchParams),
    );
    const [previewRequirementIds, setPreviewRequirementIds] = useState<string[]>([]);
    const collapseToDrawerIfHalfOpen = useAgentOverlayStore((state) => state.collapseToDrawerIfHalfOpen);
    const setAgentDetailOpen = useAgentOverlayStore((state) => state.setDetailOpen);
    const { data: requirementsCountData } = useQuery({
        queryKey: ['project-related-requirements-count', effectiveProjectId],
        queryFn: () => fetchDashboardRequirements({ mine: false, projectId: effectiveProjectId ?? undefined, page: 1, pageSize: 1 }),
        enabled: isActive && Boolean(effectiveProjectId),
    });
    const { data: progressTimeline } = useActivityTimelineQuery('project', isActive ? effectiveProjectId ?? '' : '', {
        includeSystemEvents: false,
        includeReplyPreview: false,
        itemTypes: ['topic'],
        pageSize: 50,
    });
    const replaceProjectTags = useReplaceWorkItemTagsMutation({
        entity: 'project',
        id: effectiveProjectId ?? '',
        spaceId: spaceId ?? '',
    });
    const deleteProjectMutation = useDeleteProjectMutation();

    const businessLineOptions = getEditableBusinessTreeCascaderOptions(businessesData?.list ?? []);

    const {
        savingDetailField,
        detailSaveError,
        detailSaveErrorField,
        editingDetailField,
        editingDetailEditorRef,
        handleStartDetailFieldEdit,
        handleCancelDetailFieldEdit,
        handleSaveDetailField,
        retryDetailFieldSave,
        handleSaveProjectDescription,
        handleSaveProjectPatch,
        resetFieldEdit,
    } = useProjectDetailFieldEdit({
        projectForDisplay: projectForDisplay ?? null,
        detailForm,
        businessLineOptions,
        setOptimisticProject,
        effectiveProjectId,
    });

    useEffect(() => {
        const total = projectForDisplay?.requirementCount ?? requirementsCountData?.total;
        if (total != null) setRequirementsTotal(total);
    }, [projectForDisplay?.requirementCount, requirementsCountData?.total]);

    useEffect(() => {
        if (isPageMode) {
            setAgentDetailOpen(previewRequirementId !== null);
            return;
        }
        setAgentDetailOpen(previewRequirementId !== null || open);
    }, [isPageMode, open, previewRequirementId, setAgentDetailOpen]);

    useEffect(() => () => {
        setAgentDetailOpen(false);
    }, [setAgentDetailOpen]);

    const syncPreviewQuery = (id: string | null) => {
        setSearchParams((prev) => {
            const next = new URLSearchParams(prev);
            const previousRequirementId = next.get(REQUIREMENT_ID_QUERY_PARAM);
            next.delete('previewId');
            next.delete('previewRequirementId');
            if (id) next.set(REQUIREMENT_ID_QUERY_PARAM, id);
            else next.delete(REQUIREMENT_ID_QUERY_PARAM);
            if (!id || previousRequirementId !== id) {
                next.delete(BUG_ID_QUERY_PARAM);
                next.delete('previewBugId');
            }
            return next;
        }, { replace: true });
    };

    useEffect(() => {
        const fromUrl = readOpenedRequirementId(searchParams);
        setPreviewRequirementId((current) => (current === fromUrl ? current : fromUrl));
    }, [searchParams]);

    const openRequirementPreview = (requirementId: string, requirementIds: string[]) => {
        collapseToDrawerIfHalfOpen();
        resolveRequirementDetailPreviewAction({
            requirementId,
            navigate,
            openDrawer: () => {
                setPreviewRequirementIds(requirementIds);
                setPreviewRequirementId(requirementId);
                syncPreviewQuery(requirementId);
            },
        });
    };

    const openRelatedProject = useCallback((targetProjectId: string) => {
        if (!targetProjectId || targetProjectId === effectiveProjectId) return;
        if (onOpenProject) {
            onOpenProject(targetProjectId);
            return;
        }
        collapseToDrawerIfHalfOpen();
        const currentPath = `${location.pathname}${searchParams.toString() ? `?${searchParams.toString()}` : ''}`;
        const targetPath = buildProjectDetailNavigationPath(targetProjectId, searchParams);
        navigate(attachProjectReturnTo(targetPath, currentPath), { replace: true });
    }, [collapseToDrawerIfHalfOpen, effectiveProjectId, location.pathname, navigate, onOpenProject, searchParams]);

    const closeRequirementPreview = () => {
        setPreviewRequirementId(null);
        setPreviewRequirementIds([]);
        syncPreviewQuery(null);
    };

    const handlePreviewRequirementIdChange = (id: string | null) => {
        setPreviewRequirementId(id);
        syncPreviewQuery(id);
    };

    useEffect(() => {
        if (!isActive || !effectiveProjectId) return;

        setAgentContextOverride(
            buildProjectAgentContextOverride({
                projectId: effectiveProjectId,
                name: projectForDisplay?.name,
                spaceId: projectForDisplay?.spaceId,
                spaceName: projectForDisplay?.spaceName,
                updatedAt: projectForDisplay?.updatedAt,
                currentUserRoles,
            }),
        );

        return () => {
            const currentOverride = useAgentSessionStore.getState().contextOverride;
            if (isProjectAgentContextOverride(currentOverride, effectiveProjectId)) {
                setAgentContextOverride(null);
            }
        };
    }, [
        effectiveProjectId,
        isActive,
        projectForDisplay?.name,
        projectForDisplay?.spaceId,
        projectForDisplay?.spaceName,
        projectForDisplay?.updatedAt,
        currentUserRoles,
        setAgentContextOverride,
    ]);

    useEffect(() => {
        if (!isActive || !effectiveProjectId) return;
        setActiveTab(initialCommentId ? 'activity' : statisticsRequested ? 'statistics' : DEFAULT_PROJECT_DETAIL_TAB);
        setDetailTags([]);
        resetFieldEdit();
        setHealthValue(null);
        setBenefitValue(null);
        setRelatedProjectIds([]);
        setDeleteProjectOpen(false);
        setDeleteRelatedProjects([]);
        setOptimisticProject(null);
    }, [effectiveProjectId, initialCommentId, isActive, isPageMode, open, resetFieldEdit, statisticsRequested]);

    useEffect(() => {
        if (!open && !isPageMode && isFullscreen) syncFullscreenQuery(false);
    }, [isFullscreen, isPageMode, open, syncFullscreenQuery]);

    const projectFormSyncKey = projectForDisplay
        ? `${projectForDisplay.id}:${projectForDisplay.updatedAt ?? 0}`
        : '';

    useEffect(() => {
        if (!isActive || !projectForDisplay || !projectFormSyncKey) return;
        if (!editingDetailField) detailForm.setFieldsValue(projectToDetailFormValues(projectForDisplay));
        setDetailTags(projectForDisplay.tags?.map((tag) => tag.name) ?? []);
        setHealthValue(projectForDisplay.healthStatus ?? null);
        setBenefitValue(projectForDisplay.benefitAchievement ?? null);
        setRelatedProjectIds([...new Set([
            ...(projectForDisplay.relatedProjectIds ?? []),
            ...(projectForDisplay.relatedProjects?.map((item) => item.id) ?? []),
        ])]);
    }, [detailForm, isActive, projectFormSyncKey, projectForDisplay, editingDetailField]);

    const leaveStatistics = (next: () => void) => {
        if (statisticsLeave.current) statisticsLeave.current(next);
        else next();
    };
    const selectDetailTab = (tab: ProjectDetailTabKey) => {
        if (tab !== activeTab) leaveStatistics(() => setActiveTab(tab));
    };
    const handleClose = (event?: { type: string; target: EventTarget | null; defaultPrevented: boolean }) => {
        if (!shouldDismissProjectDetail(event)) return;
        leaveStatistics(closeProject);
    };
    const closeProject = () => {
        closeRequirementPreview();
        const returnTo = safeProjectReturnPath(searchParams.get('returnTo'));
        if (returnTo) {
            navigate(returnTo, { replace: true });
            return;
        }
        if (isPageMode) {
            navigate(`/project-space/projects${spaceId ? `?spaceId=${encodeURIComponent(spaceId)}` : ''}`);
            return;
        }
        syncFullscreenQuery(false);
        void queryClient.refetchQueries({ queryKey: ['projects'] });
        onClose?.();
    };

    const layoutMeta = getProjectDetailDrawerLayoutMeta(isFullscreen);
    const canManageProject = useMemo(
        () => canManageProjectAsPmoOrAdmin(projectForDisplay, currentUser),
        [currentUser, projectForDisplay],
    );
    const canEditProjectFields = useMemo(
        () => canEditProjectDetailFields(projectForDisplay, currentUser),
        [currentUser, projectForDisplay],
    );
    const canEditParticipantMembers = useMemo(
        () => canEditProjectParticipantMembers(projectForDisplay, currentUser),
        [currentUser, projectForDisplay],
    );
    const canManageParticipantRoles = useMemo(
        () => canManageProjectParticipantRoles(projectForDisplay, currentUser),
        [currentUser, projectForDisplay],
    );
    const canDeleteProject = useMemo(
        () => canUserDeleteProject(currentUser),
        [currentUser],
    );
    const activeProjectId = projectForDisplay?.id ?? effectiveProjectId;
    const previewIndex = activeProjectId ? projectIds.indexOf(activeProjectId) : -1;
    const canNavigate = !isPageMode
        && open
        && showNavigation
        && !isFullscreen
        && previewIndex >= 0
        && projectIds.length > 1;
    const projectNavigation = canNavigate
        ? (drawerWidth: string) => (
            <ProjectPreviewNavigation
                previewIndex={previewIndex}
                projectIds={projectIds}
                onProjectIdChange={(id) => leaveStatistics(() => onProjectIdChange?.(id))}
                style={{ right: drawerNavigationRight(drawerWidth) }}
            />
        )
        : undefined;

    const drawerLoadingContent = (
        <DetailLoadState entity="项目" loading={isDetailLoading} error={detailError}
            retrying={isDetailFetching} onRetry={() => void refetchDetail()} onClose={handleClose}
            headerHeight={40} fullscreen={isFullscreen}
            onToggleFullscreen={isPageMode ? undefined : () => syncFullscreenQuery(!isFullscreen)} />
    );

    if (!projectForDisplay) {
        if (isPageMode) {
            return (
                <DetailPageFrame>{drawerLoadingContent}</DetailPageFrame>
            );
        }
        if (!open || !effectiveProjectId) {
            return null;
        }
        return (
            <>
                <ProjectDetailShell
                    open={open}
                    onClose={() => handleClose()}
                    width={layoutMeta.width}
                    fullscreen={isFullscreen}
                    navigation={projectNavigation}
                >
                    {drawerLoadingContent}
                </ProjectDetailShell>
                <RequirementDetailPreviewDrawer
                    open={previewRequirementId !== null}
                    requirementId={previewRequirementId}
                    onOpenChange={(nextOpen) => {
                        if (!nextOpen) closeRequirementPreview();
                    }}
                    onClosePreview={closeRequirementPreview}
                    requirementIds={previewRequirementIds}
                    onRequirementIdChange={handlePreviewRequirementIdChange}
                    zIndex={1002}
                />
            </>
        );
    }

    const primaryBusinessId = projectForDisplay.leadBusinessId;
    const primaryBusinessLine = resolveBusinessLineOptionSelection(businessLineOptions, primaryBusinessId);
    const primaryBusinessLabel = primaryBusinessLine?.label ?? primaryBusinessId ?? '待填';
    const collaborationBusinessLabels = resolveBusinessLineOptionLabels(businessLineOptions, projectForDisplay.businessIds ?? []);
    const statusMeta = getProjectDetailStatusMeta(projectForDisplay.status, statusLabels);
    const detailTabs = buildProjectDetailTabs({
        requirements: requirementsTotal,
        comments: progressTimeline?.items.length,
    });
    const detailPath = `/project-space/projects/${projectForDisplay.id}${spaceId ? `?spaceId=${encodeURIComponent(spaceId)}` : ''}`;
    const detailUrl = `${window.location.origin}${detailPath}`;

    const deleteConfirmState = buildProjectDeleteConfirm({
        projectName: projectForDisplay.name,
        relatedRequirementCount: deleteRelatedRequirementCount,
        relatedProjectNames: deleteRelatedProjects.map((item) => item.name),
    });

    const handleDeleteProject = async () => {
        if (!canDeleteProject || deleteConfirmState.confirmDisabled) return;
        await deleteProjectMutation.mutateAsync({ id: projectForDisplay.id, spaceId });
        showNotification({ type: 'success', message: '项目已删除' });
        setDeleteProjectOpen(false);
        handleClose();
    };

    const openDeleteProjectConfirm = async () => {
        if (!canDeleteProject) return;
        try {
            const [relatedProjects, requirements] = await Promise.all([
                fetchProjectRelatedProjects(projectForDisplay.id),
                fetchDashboardRequirements({
                    mine: false,
                    projectId: projectForDisplay.id,
                    page: 1,
                    pageSize: 1,
                }),
            ]);
            setDeleteRelatedProjects(relatedProjects.list);
            setDeleteRelatedRequirementCount(Math.max(
                projectForDisplay.requirementCount ?? 0,
                requirements.total ?? 0,
            ));
            setDeleteProjectOpen(true);
        } catch (error) {
            showNotification({
                type: 'error',
                message: error instanceof Error ? error.message : '删除前关联检查失败，请重试',
            });
        }
    };

    const optionLabel = (options: Array<{ value: string; label: string }>, value?: string) => (
        options.find((item) => item.value === value)?.label ?? valueOrPending(value)
    );

    const latestProgress = progressTimeline?.items.find((item) => item.subType === 'progress');

    const handleTagsChange = async (tags: string[]) => {
        const previous = detailTags;
        setDetailTags(tags);
        try { await replaceProjectTags.mutateAsync(tags); }
        catch (error) { setDetailTags(previous); throw error; }
    };

    const handleHealthChange = async (value: string | null) => {
        const previous = healthValue;
        setHealthValue(value);
        try { await handleSaveProjectPatch({ healthStatus: value ?? undefined }); }
        catch (error) { setHealthValue(previous); throw error; }
    };

    const handleBenefitChange = async (value: string | null) => {
        const previous = benefitValue;
        setBenefitValue(value);
        try { await handleSaveProjectPatch({ benefitAchievement: value ?? undefined }); }
        catch (error) { setBenefitValue(previous); throw error; }
    };

    const handleRelatedProjectChange = async (value: string[]) => {
        const previous = relatedProjectIds;
        const nextIds = [...new Set(value)];
        setRelatedProjectIds(nextIds);
        try { await handleSaveProjectPatch({ relatedProjectIds: nextIds }); }
        catch (error) { setRelatedProjectIds(previous); throw error; }
    };

    const detailContent = (
        <ProjectDetailLayout key={projectForDisplay.id} activity={activeTab === 'activity'}
            header={<ProjectDetailDrawerHeader
                projectForDisplay={projectForDisplay}
                isPageMode={isPageMode}
                isFullscreen={isFullscreen}
                isDetailLoading={isDetailLoading}
                detailUrl={detailUrl}
                onSaveTitle={title => handleSaveProjectPatch({ name: title })}
                onSyncFullscreen={syncFullscreenQuery}
                onClose={handleClose}
                canEditProjectFields={canEditProjectFields}
                canDeleteProject={canDeleteProject}
                onDeleteProject={() => void openDeleteProjectConfirm()}
            />}
            navigation={<Tabs
                type="primary"
                size="sm"
                value={activeTab}
                removeTabsPx
                removeAnimation
                classNames={PROJECT_DETAIL_PRIMARY_TAB_CLASS_NAMES}
                onChange={(value) => {
                    if (value) selectDetailTab(value as ProjectDetailTabKey);
                }}
            >
                <Tabs.List>
                    {detailTabs.map((tab) => (
                        <Tabs.Tab key={tab.key} value={tab.key}>
                            {tab.label}
                        </Tabs.Tab>
                    ))}
                </Tabs.List>
            </Tabs>}
            sidebar={<ProjectDetailSidebar
                saving={savingDetailField || replaceProjectTags.isPending}
                saveError={detailSaveError}
                saveErrorField={detailSaveErrorField}
                onMilestoneChange={milestone => handleSaveProjectPatch({ milestone })}
                detailForm={detailForm}
                projectForDisplay={projectForDisplay}
                spaceId={spaceId}
                businessLineOptions={businessLineOptions}
                isBusinessesLoading={isBusinessesLoading}
                primaryBusinessLabel={primaryBusinessLabel}
                collaborationBusinessLabels={collaborationBusinessLabels}
                statusMeta={statusMeta}
                statusOptions={statusOptions}
                projectTypeOptions={projectTypeOptions}
                projectLevelOptions={projectLevelOptions}
                healthOptions={healthOptions}
                benefitOptions={benefitOptions}
                requirementsTotal={requirementsTotal}
                detailTags={detailTags}
                onDetailTagsChange={handleTagsChange}
                healthValue={healthValue}
                onHealthValueChange={handleHealthChange}
                benefitValue={benefitValue}
                onBenefitValueChange={handleBenefitChange}
                relatedProjectIds={relatedProjectIds}
                onRelatedProjectIdsChange={handleRelatedProjectChange}
                relatedProjectOptions={(relatedProjectsQuery.data?.list ?? [])
                    .filter((item) => item.id !== projectForDisplay.id)
                    .map((item) => ({ value: item.id, label: item.name }))}
                canManageRelatedProjects={canManageProject}
                canEditProjectFields={canEditProjectFields}
                canEditCoreMembers={canManageProject}
                editingDetailField={editingDetailField}
                editingDetailEditorRef={editingDetailEditorRef}
                onStartFieldEdit={handleStartDetailFieldEdit}
                onCancelFieldEdit={handleCancelDetailFieldEdit}
                onRetryFieldSave={retryDetailFieldSave}
                onSaveField={(fieldNames) => void handleSaveDetailField(fieldNames)}
                onOpenRequirementsTab={() => selectDetailTab('related')}
                optionLabel={optionLabel}
            />}>
            {activeTab === 'overview' ? (
                <ProjectDetailOverviewPanel
                    projectForDisplay={projectForDisplay}
                    latestProgress={latestProgress}
                    canManageProjectProgress={canManageProject}
                    canEditProjectFields={canEditProjectFields}
                    onSaveDescription={handleSaveProjectDescription}
                />
            ) : null}
            {activeTab === 'gantt' && (
                <ProjectScheduleTab project={projectForDisplay} active onOpenRequirement={openRequirementPreview} />
            )}
            <div className={activeTab === 'related' ? undefined : 'hidden'}>
                <ProjectRequirementsTab
                    canAddRequirements={canAssignRequirementToProject(projectForDisplay)}
                    projectId={projectForDisplay.id}
                    spaceId={spaceId}
                    active={activeTab === 'related'}
                    onOpenRequirement={openRequirementPreview}
                    onOpenProject={openRelatedProject}
                    canManageRelatedProjects={canManageProject}
                />
            </div>
            {activeTab === 'statistics' && <Suspense fallback={<ProjectStatisticsSkeleton />}>
                <ProjectStatistics key={projectForDisplay.id} project={projectForDisplay.id} leaveGuard={statisticsLeave} />
            </Suspense>}
            {activeTab === 'activity' ? (
                <ProjectActivityTab
                    projectId={projectForDisplay.id}
                    initialCommentId={initialCommentId}
                    canPublishProgress={canManageProject}
                />
            ) : null}
            {activeTab === 'members' ? (
                <ProjectMembersPanel
                    projectId={projectForDisplay.id}
                    spaceId={spaceId}
                    active
                    canEditMembers={canEditParticipantMembers}
                    canManageRoles={canManageParticipantRoles}
                    canEditCoreMembers={canManageProject}
                    detailMembers={projectForDisplay.members}
                />
            ) : null}
        </ProjectDetailLayout>
    );

    const deleteConfirm = (
        <RequirementConfirmDialogV5
            open={deleteProjectOpen}
            onOpenChange={(nextOpen) => {
                if (!nextOpen && !deleteProjectMutation.isPending) setDeleteProjectOpen(false);
            }}
            title="确定删除项目"
            description={deleteConfirmState.description}
            confirmText="删除"
            confirmDisabled={deleteConfirmState.confirmDisabled}
            loading={deleteProjectMutation.isPending}
            zIndex={1600}
            onConfirm={() => void handleDeleteProject()}
        />
    );

    if (isPageMode) {
        return (
            <>
                <DetailPageFrame>{detailContent}</DetailPageFrame>
                <RequirementDetailPreviewDrawer
                    open={previewRequirementId !== null}
                    requirementId={previewRequirementId}
                    onOpenChange={(nextOpen) => {
                        if (!nextOpen) closeRequirementPreview();
                    }}
                    onClosePreview={closeRequirementPreview}
                    requirementIds={previewRequirementIds}
                    onRequirementIdChange={handlePreviewRequirementIdChange}
                    zIndex={1002}
                />
                {deleteConfirm}
            </>
        );
    }

    return (
        <>
            <ProjectDetailShell
                open={open}
                onClose={() => handleClose()}
                width={layoutMeta.width}
                fullscreen={isFullscreen}
                navigation={projectNavigation}
            >
                {detailContent}
            </ProjectDetailShell>
            <RequirementDetailPreviewDrawer
                open={previewRequirementId !== null}
                requirementId={previewRequirementId}
                onOpenChange={(nextOpen) => {
                    if (!nextOpen) closeRequirementPreview();
                }}
                onClosePreview={closeRequirementPreview}
                requirementIds={previewRequirementIds}
                onRequirementIdChange={handlePreviewRequirementIdChange}
                zIndex={1002}
            />
            {deleteConfirm}
        </>
    );
}
