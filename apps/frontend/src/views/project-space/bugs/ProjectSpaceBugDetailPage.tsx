import { useDetailArrival, sourcedUrl } from '@/lib/analytics/navigationUsage';
import { appMessage } from '@/utils/appMessage';
import { PropertyTag } from '@/ui/PropertyTag';
import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { SidebarUserOptionCheck } from '@/ui/SidebarUserSelect';
import { EmptyState } from '@/ui/EmptyState';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { propertyMenuProps, propertyPersonName } from '@/ui/propertyPresentation';
import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { DetailPageFrame } from '@/ui/DetailPageFrame';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useDebounce } from 'ahooks';
import { useQuery } from '@tanstack/react-query';
import { useQueryClient } from '@tanstack/react-query';
import { PropertySelect as GateSelect, PropertyMultiSelect } from '@/ui/PropertySelect';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { usePropertySelectionDraft } from '@/ui/usePropertySelectionDraft';
import { Avatar as GateAvatar, SelectItemCheckIcon as GateSelectItemCheckIcon, showNotification, Tooltip as GateTooltip } from '@gate/gate-ui';
import {
    useBugDetailQuery,
    useBugEnumsQuery,
    usePatchBugMutation,
    type BugEnumsMap,
    type PatchBugInput,
} from '@/api/bugApi';
import {
    useUsersQuery,
} from '@/api/requirementApi';
import { createAttachment, deleteAttachment, getAttachmentContentUrl } from '@/api/attachmentApi';
import { resolveAttachmentFileName } from '@/utils/attachmentFileName';
import {
    BUG_ATTACHMENT_ACCEPT,
    BUG_ATTACHMENT_FORMAT_HINT,
    getBugAttachmentKind,
    validateBugAttachmentFile,
} from './bugAttachmentRules';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import { copyText } from '@/utils/clipboard';
import { fetchWorkItem } from '@/api/workItemsApi';
import {
    getEditableBusinessTreeCascaderOptions,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import { BugStatusTransitionPopover } from '@/components/bug/BugStatusTransitionPopover';
import { PaperclipIcon } from '@/components/icons/PaperclipIcon';
import {
    SidebarEditableField,
    SidebarSection,
} from '../detail-sidebar';
import { InlineDeleteConfirmTooltip, InlineLoading, SelectClearButton, SelectChevronIcon, SidebarUserMultiSelect, SidebarUserOptionRow, Tag } from '@/ui';
import { pickAddedUserIds, useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { useMulticaBindingQuery } from '@/api/multicaApi';
import { LocalToolsHeaderButton, MulticaHeaderButton } from '@/views/requirement-lifecycle/work-item-execution-v5';
import { buildBugExecutionPrompt } from './bugExecutionPrompt';
import { useAgentSessionStore } from '@/views/codrive-agent/store/agentSessionStore';
import { useAgentOverlayStore } from '@/views/codrive-agent/store/agentOverlayStore';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import { BugPreviewScope } from './BugPreviewScope';
import {
    REQUIREMENT_ID_QUERY_PARAM,
    readOpenedRequirementId,
    resolveRequirementDetailPreviewAction,
} from '@/views/requirement-lifecycle/requirementDetailPreview';
import { buildAgentRoleSnapshot } from '../../codrive-agent/context/agentRoleSnapshot';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { ActivityTimelinePanel } from '@/components/activity/ActivityTimelinePanel';
import { BugDescriptionEditor } from './BugDescriptionEditor';
import { BugDocumentsPanel } from './BugDocumentsPanel';
import {
    BUG_REPRODUCIBLE_LABEL,
    BUG_STATUS_LABEL,
    type BugAttachment,
    type BugDetail,
    type BugReproducible,
    type BugSeverity,
} from '@/types/bug';
import { WorkItemTagField } from '@/components/work-item-tags/WorkItemTagField';
import { RelatedRequirementsSidebarField } from '@/views/requirement-lifecycle/RelatedRequirementsSidebarField';

import { DetailLoadState } from '@/ui/DetailLoadState';
import { DetailNumberCopy, copyDetailNumber } from '@/views/requirement-lifecycle/DetailNumberCopy';
import { BugDetailSurface, BugPropertiesToggle, useBugProperties } from './BugDetailSurface';
import { BugDetailTitle } from './BugDetailTitle';
import { BugResolutionSidebarFields } from './BugResolutionSidebarFields';
import { isBugDetailNotFound } from './bugDetailError';
import { BugRetrospectiveSection } from './retrospective/BugRetrospectiveSection';
import { isRetrospectiveVisible } from './retrospective/retrospectiveModel';
import { FileArchive, FileText, X, FileVideo } from 'lucide-react';
import '@/components/detailDescription.css';
import '@/views/requirement-lifecycle/requirementDescriptionAttachments.css';
import '@/views/requirement-lifecycle/requirementDocumentCard.css';
import {
    BUG_PROPERTY_SELECT_PROPS,
    BugAutoSourceIcon,
    BugClientTypeIcon,
    BugDiscoveryMethodIcon,
    BugDiscoveryPhaseIcon,
    BugReproducibleFieldIcon,
    BugReproducibleIcon,
    BugSeverityIcon,
    BugStatusIcon,
    BugTypeIcon,
    LEGACY_BUG_TYPE_LABELS,
    lookupEnumLabel,
    toEnumOptions,
    BugAssigneeAvatarStack,
} from './bugSidebarShared';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';




function getPersonAvatarColor(name: string): string {
    const palette = ['#4f46e5', '#0891b2', '#16a34a', '#ca8a04', '#dc2626', '#7c3aed'];
    let hash = 0;
    for (let i = 0; i < name.length; i += 1) {
        hash = (hash * 31 + name.charCodeAt(i)) % palette.length;
    }
    return palette[Math.abs(hash) % palette.length];
}

function areSameIdSet(a: string[], b: string[]): boolean {
    if (a.length !== b.length) return false;
    const set = new Set(a);
    if (set.size !== b.length) return false;
    return b.every((id) => set.has(id));
}

type WatcherValue = NonNullable<BugDetail['watchers']>[number];

function watcherId(watcher: WatcherValue) {
    return typeof watcher === 'string' ? watcher : watcher.id;
}

function watcherName(watcher: WatcherValue) {
    return typeof watcher === 'string' ? '' : watcher.name;
}

function normalizeWatcherIds(watchers: BugDetail['watchers']) {
    return (watchers ?? []).map(watcherId).filter(Boolean);
}

function normalizeWatcherNames(watchers: BugDetail['watchers']) {
    const names = new Map<string, string>();
    for (const watcher of watchers ?? []) {
        const id = watcherId(watcher);
        const name = watcherName(watcher);
        if (id && name) names.set(id, name);
    }
    return names;
}

function normalizeWatcherAvatars(watchers: BugDetail['watchers']) {
    const avatars = new Map<string, string>();
    for (const watcher of watchers ?? []) {
        if (typeof watcher === 'string') continue;
        if (watcher.id && watcher.avatarUrl) avatars.set(watcher.id, watcher.avatarUrl);
    }
    return avatars;
}

function sameStringArray(a: string[] | undefined, b: string[] | undefined) {
    const left = a ?? [];
    const right = b ?? [];
    return left.length === right.length && left.every((value, index) => value === right[index]);
}


function safeInternalReturnPath(value: string | null) {
    const path = value?.trim() ?? '';
    if (!path || !path.startsWith('/') || path.startsWith('//')) return '';
    return path;
}

export type ProjectSpaceBugDetailPageProps = {
    bugId?: string;
    initialCommentId?: string;
    initialParentCommentId?: string;
    embeddedPreview?: boolean;
    previewZIndex?: number;
    onOpenFullPage?: () => void;
    fullscreen?: boolean;
    onToggleFullscreen?: () => void;
    onClosePreview?: () => void;
    spaceId?: string;
};

export function ProjectSpaceBugDetailPage({
    bugId,
    initialCommentId,
    initialParentCommentId,
    embeddedPreview = false,
    previewZIndex = 1002,
    onOpenFullPage,
    fullscreen = false,
    onToggleFullscreen,
    onClosePreview,
    spaceId: providedSpaceId,
}: ProjectSpaceBugDetailPageProps = {}) {
    const { id: routeBugId } = useParams<{ id: string }>();
    const [searchParams, setSearchParams] = useSearchParams();
    const id = bugId ?? routeBugId;
    const spaceId = providedSpaceId ?? searchParams.get('spaceId') ?? '';
    const returnTo = safeInternalReturnPath(searchParams.get('returnTo'));
    const navigate = useNavigate();
    // 嵌入抽屉里 URL 上的 requirementId 属于宿主（需求列表抽屉），不能当成「再开一层需求预览」。
    // 否则会与需求抽屉内的 bugId 深链互相嵌套，触发 Maximum update depth exceeded。
    const [previewRequirementId, setPreviewRequirementId] = useState<string | null>(
        () => (embeddedPreview ? null : readOpenedRequirementId(searchParams)),
    );
    const collapseToDrawerIfHalfOpen = useAgentOverlayStore((state) => state.collapseToDrawerIfHalfOpen);
    const setAgentDetailOpen = useAgentOverlayStore((state) => state.setDetailOpen);

    useEffect(() => {
        // 嵌入式页面本身就位于详情抽屉中，不能因为尚未打开关联需求，
        // 把外层 BUG 抽屉已经写入的 detailOpen=true 覆盖回 false。
        setAgentDetailOpen(embeddedPreview || previewRequirementId !== null);
    }, [embeddedPreview, previewRequirementId, setAgentDetailOpen]);

    useEffect(() => () => {
        setAgentDetailOpen(false);
    }, [setAgentDetailOpen]);

    const syncRequirementPreviewQuery = (requirementId: string | null) => {
        // Embedded previews must not replace or clear their host requirement's URL state.
        if (embeddedPreview) return;
        setSearchParams((prev) => {
            const next = new URLSearchParams(prev);
            next.delete('previewId');
            next.delete('previewRequirementId');
            if (requirementId) next.set(REQUIREMENT_ID_QUERY_PARAM, requirementId);
            else next.delete(REQUIREMENT_ID_QUERY_PARAM);
            return next;
        }, { replace: true });
    };

    useEffect(() => {
        if (embeddedPreview) return;
        const fromUrl = readOpenedRequirementId(searchParams);
        setPreviewRequirementId((current) => (current === fromUrl ? current : fromUrl));
    }, [embeddedPreview, searchParams]);

    const openRequirementPreview = (requirementId: string) => {
        collapseToDrawerIfHalfOpen();
        resolveRequirementDetailPreviewAction({
            requirementId,
            navigate,
            openDrawer: () => {
                setPreviewRequirementId(requirementId);
                syncRequirementPreviewQuery(requirementId);
            },
        });
    };

    const closeRequirementPreview = () => {
        setPreviewRequirementId(null);
        syncRequirementPreviewQuery(null);
    };

    const listUrl = useMemo(() => {
        if (returnTo) return returnTo;
        const sp = new URLSearchParams();
        if (spaceId) sp.set('spaceId', spaceId);
        const qs = sp.toString();
        return `/project-space/bugs${qs ? `?${qs}` : ''}`;
    }, [returnTo, spaceId]);

    const detailQuery = useBugDetailQuery(id);
    const bug = detailQuery.data;
    useDetailArrival('bug', id, Boolean(bug && bug.id === id), detailQuery.error);
    const setAgentContextOverride = useAgentSessionStore((state) => state.setContextOverride);
    const clearAgentContextOverride = useAgentSessionStore((state) => state.clearContextOverride);
    const currentUserRoles = useCurrentUserStore(
        (state) => state.user?.roles,
    );

    useEffect(() => {
        const bugContextId = bug?.id?.trim() || id?.trim();
        if (!bugContextId) return;

        const normalizedSpaceId = spaceId.trim();
        setAgentContextOverride({
            context: {
                page_type: 'bug_detail',
                page_context_id: bugContextId,
                entity: {
                    type: 'bug_detail',
                    id: bugContextId,
                    ...(normalizedSpaceId ? { space_id: normalizedSpaceId } : {}),
                    ...(bug?.title ? { title: bug.title } : {}),
                    ...(bug?.updatedAt ? { version: bug.updatedAt } : {}),
                    ...(bug?.bugNo ? { bug_no: bug.bugNo } : {}),
                    ...(bug?.status ? { status: bug.status } : {}),
                    ...(bug?.projectId ? { project_id: bug.projectId } : {}),
                    ...(bug?.requirementId ? { requirement_id: bug.requirementId } : {}),
                    ...buildAgentRoleSnapshot(currentUserRoles),
                },
            },
            label: bug?.title ? `BUG · ${bug.title}` : 'BUG 详情',
        });

        return () => {
            clearAgentContextOverride('bug_detail', bugContextId);
        };
    }, [
        bug?.bugNo,
        bug?.id,
        bug?.projectId,
        bug?.requirementId,
        bug?.status,
        bug?.title,
        bug?.updatedAt,
        currentUserRoles,
        clearAgentContextOverride,
        id,
        setAgentContextOverride,
        spaceId,
    ]);

    const { data: enumsData } = useBugEnumsQuery();
    const patchBug = usePatchBugMutation(id ?? '');
    const handleClose = () => {
        if (onClosePreview) {
            onClosePreview();
            return;
        }
        navigate(listUrl);
    };

    if (!bug) {
        return <DetailPageFrame embedded={embeddedPreview}><DetailLoadState
            entity="BUG"
            loading={detailQuery.isLoading}
            error={isBugDetailNotFound(detailQuery.error) ? { response: { status: 404 } } : detailQuery.error}
            retrying={detailQuery.isFetching}
            onRetry={() => void detailQuery.refetch()}
            onClose={handleClose}
            fullscreen={fullscreen}
            onToggleFullscreen={embeddedPreview ? onToggleFullscreen ?? onOpenFullPage : undefined}
            headerHeight={40}
        /></DetailPageFrame>;
    }

    return (
        <DetailPageFrame embedded={embeddedPreview}>
            <BugDetailSurface key={bug.id} embeddedPreview={embeddedPreview} header={<HeaderBar
                    bug={bug}
                    embeddedPreview={embeddedPreview}
                    onOpenFullPage={onOpenFullPage}
                    fullscreen={fullscreen}
                    onToggleFullscreen={onToggleFullscreen}
                    spaceId={spaceId}
                    returnTo={returnTo}
                    onPatch={(p) => patchBug.mutateAsync(p)}
                    onClose={handleClose}
                />}>
                {detailQuery.isError && <div className="bug-detail-refresh-error" role="status">
                    刷新失败，正在显示已加载的内容
                    <button type="button" disabled={detailQuery.isFetching} onClick={() => void detailQuery.refetch()}>重试</button>
                </div>}
                <BasicInfoTab
                    bug={bug}
                    previewZIndex={previewZIndex}
                    initialCommentId={initialCommentId}
                    initialParentCommentId={initialParentCommentId}
                    enums={enumsData}
                    spaceId={spaceId}
                    onPatch={(p) => patchBug.mutateAsync(p)}
                    patching={patchBug.isPending}
                    onOpenRequirement={openRequirementPreview}
                />
            </BugDetailSurface>
            <BugPreviewScope.Provider value={previewZIndex + 2}>
                <RequirementDetailPreviewDrawer
                    open={previewRequirementId !== null}
                    requirementId={previewRequirementId}
                    onOpenChange={(open) => {
                        if (!open) closeRequirementPreview();
                    }}
                    onClosePreview={closeRequirementPreview}
                    showNavigation={false}
                    syncFullscreenWithUrl={!embeddedPreview}
                    zIndex={previewZIndex + 2}
                />
            </BugPreviewScope.Provider>
        </DetailPageFrame>
    );
}

function HeaderBar({
    bug,
    embeddedPreview,
    onOpenFullPage,
    fullscreen,
    onToggleFullscreen,
    spaceId,
    returnTo,
    onPatch,
    onClose,
}: {
    bug: BugDetail;
    embeddedPreview: boolean;
    onOpenFullPage?: () => void;
    fullscreen?: boolean;
    onToggleFullscreen?: () => void;
    spaceId: string;
    returnTo?: string;
    onPatch: (p: PatchBugInput) => Promise<unknown>;
    onClose: () => void;
}) {
    return (
        <div data-detail-header="" className={`bug-detail-header ${embeddedPreview ? 'detail-header-compact' : ''}`}>
            <div className="flex min-w-0 flex-1 items-center gap-2">
                <BugDetailTitle key={bug.id} title={bug.title} onSave={title => onPatch({ title })} />
                {bug.bugNo ? <DetailNumberCopy value={bug.bugNo} label="BUG 编号" className="bug-detail-id" />
                    : <Tag variant="status" tone="muted" className="bug-detail-id shrink-0">-</Tag>}
            </div>
            <HeaderActions
                bug={bug}
                embeddedPreview={embeddedPreview}
                onOpenFullPage={onOpenFullPage}
                fullscreen={fullscreen}
                onToggleFullscreen={onToggleFullscreen}
                spaceId={spaceId}
                returnTo={returnTo}
                onClose={onClose}
            />
        </div>
    );
}

function HeaderActions({
    bug,
    embeddedPreview,
    onOpenFullPage,
    fullscreen = false,
    onToggleFullscreen,
    spaceId,
    returnTo,
    onClose,
}: {
    bug: BugDetail;
    embeddedPreview: boolean;
    onOpenFullPage?: () => void;
    fullscreen?: boolean;
    onToggleFullscreen?: () => void;
    spaceId: string;
    returnTo?: string;
    onClose: () => void;
}) {
    const currentUser = useCurrentUserStore((state) => state.user);
    // 新建 / 重新打开 / 处理中 都属于「还需要人去改」的阶段，都可以执行
    const canExecuteByStatus = bug.status === 'new'
        || bug.status === 'reopened'
        || bug.status === 'handling';
    const canCurrentUserExecute = useMemo(() => {
        if (!currentUser?.userId) return false;
        const assigneeIds = new Set<string>();
        for (const id of bug.assigneeUserIds ?? []) {
            const normalized = id?.trim();
            if (normalized) assigneeIds.add(normalized);
        }
        for (const assignee of bug.assignees ?? []) {
            const normalized = assignee.userId?.trim();
            if (normalized) assigneeIds.add(normalized);
        }
        return assigneeIds.has(currentUser.userId);
    }, [bug.assigneeUserIds, bug.assignees, currentUser?.userId]);
    const workItemId = bug.workItemIds?.find((id) => id?.trim())?.trim() ?? '';
    const workItemQuery = useQuery({
        queryKey: ['bug-detail-execute-work-item', bug.id, workItemId],
        queryFn: () => fetchWorkItem(workItemId),
        enabled: Boolean(workItemId),
        retry: 0,
    });
    const workItem = workItemQuery.data;
    const launchPrompt = useMemo(
        () => (workItem ? buildBugExecutionPrompt(bug, workItem, '') : ''),
        [bug, workItem],
    );
    const bugExecuteDisabledReason = !canExecuteByStatus
        ? `当前状态（${BUG_STATUS_LABEL[bug.status] ?? bug.status}）不可执行 Bug`
        : !canCurrentUserExecute
          ? '仅经办人可以执行该 Bug'
          : '';
    const multicaTarget = { type: 'bug' as const, id: bug.id };
    // 完成或转交后仍可从详情打开已有绑定。创建权限由服务端独立校验。
    const priorBinding = useMulticaBindingQuery(multicaTarget, Boolean(bugExecuteDisabledReason));
    const executeDisabledReason = bugExecuteDisabledReason || (!workItemId
            ? '当前 Bug 缺少执行工作项'
            : workItemQuery.isError
              ? '工作项加载失败'
              : workItemQuery.isLoading
                ? '正在加载工作项'
                : '');

    // 全屏优先走抽屉内切换（onToggleFullscreen）；仅当外部只给了 onOpenFullPage 时才回退到跳转独立详情页
    const expandAction = onToggleFullscreen ?? onOpenFullPage;
    const expanded = Boolean(onToggleFullscreen) && fullscreen;

    const detailPath = (() => {
        const sp = new URLSearchParams();
        if (spaceId) sp.set('spaceId', spaceId);
        if (returnTo) sp.set('returnTo', returnTo);
        const query = sp.toString();
        const path = embeddedPreview
            ? `/project-space/bugs/${encodeURIComponent(bug.id)}`
            : `/project-space/bugs/${encodeURIComponent(bug.id)}/detail`;
        return `${path}${query ? `?${query}` : ''}`;
    })();
    const copyDetailLink = async () => {
        const copied = await copyText(sourcedUrl(window.location.origin + detailPath, 'share'));
        showNotification(copied
            ? { type: 'success', message: '链接已复制' }
            : { type: 'error', message: '复制失败' });
    };

    return (
        <div className="bug-detail-toolbar detail-header-toolbar">
            <div className="bug-detail-local-tools"><LocalToolsHeaderButton
                requirementId={workItem?.requirementId ?? bug.requirementId ?? ''}
                workItem={workItem}
                analyticsSurface="bug_detail"
                hideSkillAndCopyPrompt
                launchPrompt={launchPrompt}
                disabledReason={executeDisabledReason}
            /></div>
            <MulticaHeaderButton key={bug.id} target={multicaTarget} disabledReason={priorBinding.data?.state === 'bound' ? '' : bugExecuteDisabledReason} />
            <DetailHeaderActions
                propertiesToggle={<BugPropertiesToggle />}
                numberCopy={bug.bugNo ? { label: '复制 BUG 编号', onClick: () => copyDetailNumber(bug.bugNo!) } : undefined}
                copy={{ onClick: () => void copyDetailLink() }}
                fullscreen={embeddedPreview && expandAction ? { expanded, onToggle: expandAction } : undefined}
                close={{ label: embeddedPreview ? '关闭' : '返回', onClick: onClose }}
            />
        </div>
    );
}

function BugStatusEditor({ bug, enums, zIndex }: { bug: BugDetail; enums?: BugEnumsMap; zIndex: number }) {
    const defectRootCause = bug.status === 'resolved' ? bug.note?.trim() : '';
    const [popoverOpen, setPopoverOpen] = useState(false);
    const [defectRootCauseTooltipOpen, setDefectRootCauseTooltipOpen] = useState(false);

    return (
        <GateTooltip
            opened={defectRootCauseTooltipOpen && !popoverOpen}
            disabled={!defectRootCause || popoverOpen}
            label={<span>缺陷根因：{defectRootCause}</span>}
            multiline
            position="top"
            zIndex={zIndex}
            onMouseEnter={() => {
                if (defectRootCause && !popoverOpen) setDefectRootCauseTooltipOpen(true);
            }}
            onMouseLeave={() => setDefectRootCauseTooltipOpen(false)}
        >
            <div className="w-full">
                <BugStatusTransitionPopover
                    bug={bug}
                    enums={enums}
                    align="end"
                    zIndex={zIndex + 1}
                    onOpenChange={(open) => {
                        setPopoverOpen(open);
                        if (open) setDefectRootCauseTooltipOpen(false);
                    }}
                >
                    <button
                        type="button"
                        className="flex h-6 w-full min-w-0 cursor-pointer items-center gap-1 rounded-full border-0 bg-transparent px-2 text-left transition-colors hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-60"
                    >
                        <BugStatusIcon status={bug.status} />
                        <span className="min-w-0 flex-1 truncate text-[12px] font-normal leading-[1.3] text-[var(--color-icon-icon-secondary,var(--app-text-secondary))]">
                            {BUG_STATUS_LABEL[bug.status] ?? bug.status}
                        </span>
                    </button>
                </BugStatusTransitionPopover>
            </div>
        </GateTooltip>
    );
}

function BugDetailActivityPanel({
    bugId,
    assigneeUserIds,
    initialCommentId,
    initialParentCommentId,
    composerContainer,
}: {
    bugId: string;
    assigneeUserIds: string[];
    initialCommentId?: string;
    initialParentCommentId?: string;
    composerContainer?: HTMLElement | null;
}) {
    return (
        <section className="min-w-0">
            <ActivityTimelinePanel
                dockComposer
                embedded
                emptyVariant="compact"
                composerContainer={composerContainer}
                objectType="bug"
                bugAssigneeUserIds={assigneeUserIds}
                objectId={bugId}
                initialCommentId={initialCommentId}
                initialParentCommentId={initialParentCommentId}
                wrapperPadding={false}
            />
        </section>
    );
}

// ===== 基本信息 Tab =====

function BasicInfoTab({
    bug,
    initialCommentId,
    initialParentCommentId,
    enums,
    spaceId,
    onPatch,
    patching,
    onOpenRequirement,
    previewZIndex,
}: {
    bug: BugDetail;
    initialCommentId?: string;
    initialParentCommentId?: string;
    enums?: BugEnumsMap;
    spaceId?: string;
    onPatch: (p: PatchBugInput) => Promise<unknown>;
    patching: boolean;
    onOpenRequirement: (requirementId: string) => void;
    previewZIndex: number;
}) {
    const properties = useBugProperties();
    const overlayZIndex = Math.max(1300, previewZIndex + 1);
    const propertySelectProps = { ...BUG_PROPERTY_SELECT_PROPS, zIndex: overlayZIndex };
    const [activityComposerDock, setActivityComposerDock] = useState<HTMLDivElement | null>(null);
    const { data: businessTreeData } = useBusinessTreeQuery(spaceId);
    const businessOptions = useMemo(
        () => {
            const options = getEditableBusinessTreeCascaderOptions(businessTreeData?.list ?? []);
            const hasCurrent = Boolean(resolveBusinessLineOptionSelection(options, bug.primaryBusinessId));
            if (bug.primaryBusinessId && !hasCurrent) {
                options.push({
                    value: bug.primaryBusinessId,
                    label: bug.primaryBusinessName || bug.primaryBusinessId,
                    title: bug.primaryBusinessName || bug.primaryBusinessId,
                    disabled: true,
                });
            }
            return options;
        },
        [bug.primaryBusinessId, bug.primaryBusinessName, businessTreeData?.list],
    );
    const primaryBusinessLabel = resolveBusinessLineOptionSelection(
        businessOptions,
        bug.primaryBusinessId,
    )?.label ?? bug.primaryBusinessName ?? bug.primaryBusinessId;
    // Extract only the last level of business line label
    const primaryBusinessLabelParts = primaryBusinessLabel?.split(' / ') ?? [];
    const displayBusinessLabel = primaryBusinessLabelParts[primaryBusinessLabelParts.length - 1] || primaryBusinessLabel;
    const clientSelection = usePropertySelectionDraft<string[]>({
        value: bug.clientType ?? [], equal: sameStringArray, closeOnCommit: true,
        onSave: next => onPatch({ clientType: next }),
    });
    const selectDraftRef = useRef({
        severity: bug.severity,
        bugType: bug.bugType,
        discoveryMethod: bug.discoveryMethod,
        discoveryPhase: bug.discoveryPhase,
        reproducible: bug.reproducible || '',
    });
    useEffect(() => {
        selectDraftRef.current = {
            severity: bug.severity,
            bugType: bug.bugType,
            discoveryMethod: bug.discoveryMethod,
            discoveryPhase: bug.discoveryPhase,
            reproducible: bug.reproducible || '',
        };
    }, [bug.bugType, bug.discoveryMethod, bug.discoveryPhase, bug.reproducible, bug.severity]);
    const [primaryBusinessDraft, setPrimaryBusinessDraft] = useState<string | undefined>(bug.primaryBusinessId || undefined);
    const primaryBusinessDraftRef = useRef<string | undefined>(bug.primaryBusinessId || undefined);
    useEffect(() => {
        const next = bug.primaryBusinessId || undefined;
        setPrimaryBusinessDraft(next);
        primaryBusinessDraftRef.current = next;
    }, [bug.primaryBusinessId]);
    const [autoSourceDraft, setAutoSourceDraft] = useState<string | undefined>(bug.autoSource || undefined);
    const autoSourceDraftRef = useRef<string | undefined>(bug.autoSource || undefined);
    const [autoSourceDropdownOpen, setAutoSourceDropdownOpen] = useState(false);
    useEffect(() => {
        const next = bug.autoSource || undefined;
        setAutoSourceDraft(next);
        autoSourceDraftRef.current = next;
    }, [bug.autoSource]);
    const [sidebarSaveError, setSidebarSaveError] = useState(false);
    const saveClientTypeDraft = async (close: () => void) => {
        close();
        await clientSelection.commit();
    };
    const emptySelectPatch = useMemo<PatchBugInput>(() => ({}), []);
    const selectSelection = usePropertySelectionDraft<PatchBugInput>({ value: emptySelectPatch, onSave: onPatch, closeOnCommit: true });
    const saveSelectDraft = async (
        close: () => void,
        next: string | undefined,
        current: string | null | undefined,
        patch: PatchBugInput,
    ) => {
        if ((next || '') === (current || '')) {
            close();
            return;
        }
        if (selectSelection.savingRef.current) return;
        selectSelection.open();
        selectSelection.updateDraft(patch);
        close();
        await selectSelection.commit(patch);
    };
    return (
        <div className="bug-detail-columns">
            <div className="flex min-h-0 min-w-0 flex-1 flex-col">
                <main className="detail-layout-main bug-detail-main min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto py-6 px-10 [scrollbar-gutter:stable]">
                    <div className="flex min-w-0 flex-col gap-6">
                        <BugDescriptionEditor key={bug.id} ownerId={bug.id} projectId={bug.projectId} html={bug.description} onPatch={onPatch}>
                            <BugAttachments bugId={bug.id} projectId={bug.projectId} attachments={bug.attachments ?? []} />
                        </BugDescriptionEditor>

                        <BugDocumentsPanel bugId={bug.id} overlayZIndex={overlayZIndex} />

                        {isRetrospectiveVisible(bug) ? (
                            <BugRetrospectiveSection
                                bug={bug}
                                enums={enums}
                                patching={patching}
                                zIndex={overlayZIndex}
                                onPatch={onPatch}
                            />
                        ) : null}

                        <BugDetailActivityPanel assigneeUserIds={bug.assigneeUserIds ?? []} composerContainer={activityComposerDock} bugId={bug.id} initialCommentId={initialCommentId} initialParentCommentId={initialParentCommentId} />

                        {patching && (
                            <div className="flex items-center justify-center text-[12px] text-[var(--app-text-muted)]">
                                <InlineLoading />
                                <span className="ml-2">保存中…</span>
                            </div>
                        )}
                    </div>
                </main>
                <div
                    ref={setActivityComposerDock}
                    className="detail-layout-composer bug-detail-composer empty:hidden shrink-0 px-10 pb-6 pt-4"
                    data-activity-composer-dock
                />
            </div>

            {/* 属性面板固定 284px；左侧留白由 detailLayout.css 统一为宽屏 24px / 窄屏 16px
                （scrollbar-gutter:stable 会在内容盒里常驻预留 11px） */}
            <aside ref={properties.propertiesRef} id={properties.id} data-open={properties.open} aria-label="BUG 属性" className="bug-detail-properties box-border flex min-h-0 w-full flex-col gap-6 overflow-x-hidden overflow-y-auto border-y-0 border-r-0 border-l border-solid border-[var(--color-line-border-subtle,var(--app-border))] px-4 py-4 [scrollbar-gutter:stable] [&_[role=button]:hover]:bg-[var(--color-bg-secondary,#fafafa)]">
                <PropertySelectionFeedback saving={clientSelection.localSaving} error={clientSelection.error} onRetry={() => void clientSelection.commit()} />
                <PropertySelectionFeedback saving={selectSelection.localSaving} error={selectSelection.error} onRetry={() => void selectSelection.commit()} />
                {patching && <span role="status" className="text-[11px] text-[var(--app-text-muted)]">保存中…</span>}
                {sidebarSaveError && <span role="alert" className="text-[11px] text-[var(--app-danger)]">保存失败，修改已保留，请重新打开字段重试</span>}
                <SidebarSection title="属性">
                    <div className="flex h-[28px] items-center">
                        <span className="w-[72px] shrink-0 property-label">状态</span>
                        <div className="flex-1">
                            <BugStatusEditor bug={bug} enums={enums} zIndex={overlayZIndex} />
                        </div>
                    </div>
                    <SidebarEditableField
                        readOnly={patching}
                        icon={<BugSeverityIcon severity={bug.severity} />}
                        label="严重程度"
                        placeholder="严重程度"
                        empty={!bug.severity}
                        display={lookupEnumLabel(enums?.severity, bug.severity)}
                    renderEditor={(close) => (
                        <GateSelect
                            {...propertySelectProps}
                            defaultValue={bug.severity}
                            data={toEnumOptions(enums?.severity)}
                            allowDeselect={false}
                            renderOption={({ option, checked }) => {
                                const value = typeof option === 'string' ? option : option.value;
                                const label = typeof option === 'string' ? option : option.label ?? option.value;
                                return (
                                    <span className="flex w-full min-w-0 items-center gap-2">
                                        <BugSeverityIcon severity={value as BugSeverity} />
                                        <OverflowTooltipText className="min-w-0 flex-1 truncate">{label}</OverflowTooltipText>
                                        {checked ? <GateSelectItemCheckIcon checked /> : null}
                                    </span>
                                );
                            }}
                            onChange={(value: string | null) => {
                                if (value) selectDraftRef.current.severity = value as typeof bug.severity;
                            }}
                            onDropdownClose={() => {
                                void saveSelectDraft(
                                    close,
                                    selectDraftRef.current.severity,
                                    bug.severity,
                                    { severity: selectDraftRef.current.severity },
                                );
                            }}
                        />
                    )}
                    />
                    <SidebarEditableField
                        readOnly={patching}
                        icon={<BugTypeIcon />}
                        label="类型"
                        placeholder="缺陷类型"
                        empty={!bug.bugType}
                        display={lookupEnumLabel(enums?.bugType, bug.bugType, LEGACY_BUG_TYPE_LABELS)}
                    renderEditor={(close) => (
                        <GateSelect
                            {...propertySelectProps}
                            defaultValue={bug.bugType || null}
                            data={toEnumOptions(enums?.bugType)}
                            allowDeselect={false}
                            onChange={(value: string | null) => {
                                if (value) selectDraftRef.current.bugType = value;
                            }}
                            onDropdownClose={() => {
                                void saveSelectDraft(
                                    close,
                                    selectDraftRef.current.bugType,
                                    bug.bugType,
                                    { bugType: selectDraftRef.current.bugType },
                                );
                            }}
                        />
                    )}
                    />
                    <SidebarEditableField
                        readOnly={patching}
                        icon={<BugClientTypeIcon />}
                        label="所属端"
                        placeholder="所属端"
                        empty={!bug.clientType?.length}
                        display={<PropertyValueTags label="所属端" values={(bug.clientType ?? []).map(ct => lookupEnumLabel(enums?.clientType, ct))} />}
                    renderEditor={(close) => (
                        <><RunOnMount onMount={clientSelection.open} /><PropertyMultiSelect
                            {...propertySelectProps}
                            className="w-full !bg-transparent !shadow-none [--gui-multiSelect-c:var(--color-icon-icon-secondary,#484b51)] [--gui-multiSelect-fz:12px] [--gui-multiSelect-fw:500] [--gui-multiSelect-h:24px] [--gui-multiSelect-px:0px] [--gui-multiSelect-r:999px] [&_input]:!border-0 [&_input]:!bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
                            value={clientSelection.draft}
                            data={toEnumOptions(enums?.clientType)}
                            searchPlaceholder="搜索所属端"
                            targetComponent={({ onClick, dropdownOpened }) => <button type="button" aria-label="收起所属端选择" aria-expanded={dropdownOpened} onClick={onClick} className="flex h-6 w-full min-w-0 items-center rounded-full border-0 bg-transparent p-0"><PropertyValueTags editing label="所属端" values={clientSelection.draft.map(ct => lookupEnumLabel(enums?.clientType, ct))} /></button>}
                            noDefaultCheckIcon
                            renderOption={({ option, checked }) => (
                                <PropertySelectOption checked={checked}><CascaderOptionLabel text={typeof option === 'string' ? option : option.label || option.value}>{typeof option === 'string' ? option : option.label}</CascaderOptionLabel></PropertySelectOption>
                            )}
                            onChange={(next: string[]) => {
                                if (next.length === 0 && clientSelection.draft.length <= 1) return;
                                clientSelection.updateDraft(next);
                            }}
                            onDropdownClose={() => void saveClientTypeDraft(close)}
                        /></>
                    )}
                    />
                    <SidebarEditableField
                        readOnly={patching}
                        icon={<BugDiscoveryPhaseIcon />}
                        label="发现阶段"
                        placeholder="发现阶段"
                        empty={!bug.discoveryPhase}
                        display={lookupEnumLabel(enums?.discoveryPhase, bug.discoveryPhase)}
                        renderEditor={(close) => (
                            <GateSelect
                                {...propertySelectProps}
                                defaultValue={bug.discoveryPhase || null}
                                data={toEnumOptions(enums?.discoveryPhase)}
                                allowDeselect={false}
                                onChange={(value: string | null) => {
                                    if (value) selectDraftRef.current.discoveryPhase = value;
                                }}
                                onDropdownClose={() => {
                                    void saveSelectDraft(
                                        close,
                                        selectDraftRef.current.discoveryPhase,
                                        bug.discoveryPhase,
                                        { discoveryPhase: selectDraftRef.current.discoveryPhase },
                                    );
                                }}
                            />
                        )}
                    />
                    <BugResolutionSidebarFields bug={bug} resolveResults={enums?.resolveResult} />
                    <SidebarEditableField
                        readOnly={patching}
                        icon={<BugDiscoveryMethodIcon />}
                        label="发现方式"
                        placeholder="发现方式"
                        empty={!bug.discoveryMethod}
                        display={lookupEnumLabel(enums?.discoveryMethod, bug.discoveryMethod)}
                        renderEditor={(close) => (
                            <GateSelect
                                {...propertySelectProps}
                                defaultValue={bug.discoveryMethod || null}
                                data={toEnumOptions(enums?.discoveryMethod)}
                                allowDeselect={false}
                                onChange={(value: string | null) => {
                                    if (value) selectDraftRef.current.discoveryMethod = value;
                                }}
                                onDropdownClose={() => {
                                    void saveSelectDraft(
                                        close,
                                        selectDraftRef.current.discoveryMethod,
                                        bug.discoveryMethod,
                                        { discoveryMethod: selectDraftRef.current.discoveryMethod },
                                    );
                                }}
                            />
                        )}
                    />
                    <SidebarEditableField
                        readOnly={patching}
                        icon={<BugReproducibleFieldIcon reproducible={bug.reproducible as BugReproducible | undefined} />}
                        label="是否必现"
                        placeholder="是否必现"
                        empty={!bug.reproducible}
                        display={BUG_REPRODUCIBLE_LABEL[bug.reproducible as BugReproducible] ?? bug.reproducible}
                        renderEditor={(close) => (
                            <GateSelect
                                {...propertySelectProps}
                                clearable
                                defaultValue={bug.reproducible || null}
                                data={[
                                    { value: 'consistent', label: BUG_REPRODUCIBLE_LABEL.consistent },
                                    { value: 'occasional', label: BUG_REPRODUCIBLE_LABEL.occasional },
                                ]}
                                renderOption={({ option, checked }) => {
                                    const value = typeof option === 'string' ? option : option.value;
                                    const label = typeof option === 'string' ? option : option.label ?? option.value;
                                    return (
                                        <span className="flex w-full min-w-0 items-center gap-2">
                                            <BugReproducibleIcon reproducible={value as BugReproducible} />
                                            <OverflowTooltipText className="min-w-0 flex-1 truncate">{label}</OverflowTooltipText>
                                            {checked ? <GateSelectItemCheckIcon checked /> : null}
                                        </span>
                                    );
                                }}
                                onChange={(value: string | null) => {
                                    selectDraftRef.current.reproducible = value ?? '';
                                }}
                                onDropdownClose={() => {
                                    void saveSelectDraft(
                                        close,
                                        selectDraftRef.current.reproducible,
                                        bug.reproducible,
                                        { reproducible: selectDraftRef.current.reproducible },
                                    );
                                }}
                                placeholder="请选择"
                            />
                        )}
                    />
                    <SidebarEditableField
                        readOnly={patching}
                        icon={<BugAutoSourceIcon muted={!autoSourceDraft} />}
                        label="创建来源"
                        placeholder="请选择"
                        empty={!autoSourceDraft}
                        display={lookupEnumLabel(enums?.autoSource, autoSourceDraft)}
                        renderEditor={(close) => (
                            <GateSelect
                                {...propertySelectProps}
                                value={autoSourceDraft ?? null}
                                data={toEnumOptions(enums?.autoSource)}
                                styles={{ section: { width: 52 } }}
                                rightSection={(
                                    <span className="inline-flex items-center gap-1 pr-1 text-[var(--color-icon-icon-secondary,var(--color-text-text-tertiary,#a0a7b0))]">
                                        <SelectClearButton
                                            visible={Boolean(autoSourceDraft)}
                                            ariaLabel="清除自动化来源"
                                            onClear={() => {
                                                setAutoSourceDraft(undefined);
                                                autoSourceDraftRef.current = undefined;
                                            }}
                                        />
                                        <SelectChevronIcon opened={autoSourceDropdownOpen} />
                                    </span>
                                )}
                                onChange={(value: string | null) => {
                                    const nextAutoSource = value ?? undefined;
                                    setAutoSourceDraft(nextAutoSource);
                                    autoSourceDraftRef.current = nextAutoSource;
                                }}
                                onDropdownOpen={() => setAutoSourceDropdownOpen(true)}
                                onDropdownClose={() => {
                                    setAutoSourceDropdownOpen(false);
                                    void saveSelectDraft(
                                        close,
                                        autoSourceDraftRef.current,
                                        bug.autoSource,
                                        { autoSource: autoSourceDraftRef.current || '' },
                                    );
                                }}
                            />
                        )}
                    />
                    <div className="flex min-h-[28px] items-start">
                        <span className="flex h-[28px] w-[72px] shrink-0 items-center property-label">标签</span>
                        <div className="min-w-0 flex-1">
                    <WorkItemTagField
                        compact
                        readOnly={patching}
                        entity="bug"
                        id={bug.id}
                        spaceId={spaceId ?? ''}
                        tags={bug.tags}
                    />
                        </div>
                    </div>
                </SidebarSection>

                <SidebarSection title="归属关联">
                    <SidebarEditableField
                        readOnly={patching}
                        label="主导业务线"
                        placeholder="选择业务线"
                        empty={!primaryBusinessLabel}
                        display={primaryBusinessLabel ? (
                            <GateTooltip
                                label={primaryBusinessLabel}
                                multiline
                                position="top"
                                zIndex={overlayZIndex}
                            >
                                <PropertyTag variant="mono" tone="brand" className="requirement-business-tag">{displayBusinessLabel}</PropertyTag>
                            </GateTooltip>
                        ) : ''}
                    renderEditor={(close) => (
                        <SidebarBusinessLineSelect
                            defaultOpened
                            renderValue={() => <PropertyTag variant="mono" tone="brand" className="requirement-business-tag">{displayBusinessLabel || '选择业务线'}</PropertyTag>}
                            value={primaryBusinessDraft}
                            options={businessOptions}
                            zIndex={overlayZIndex}
                            onChange={(value) => {
                                setPrimaryBusinessDraft(value);
                                primaryBusinessDraftRef.current = value;
                            }}
                            onDropdownClose={() => {
                                const currentPrimaryBusinessId = bug.primaryBusinessId || undefined;
                                void saveSelectDraft(
                                    close,
                                    primaryBusinessDraftRef.current,
                                    bug.primaryBusinessId,
                                    { primaryBusinessId: primaryBusinessDraftRef.current || '', iterationId: '' },
                                ).catch(() => {
                                    setPrimaryBusinessDraft(currentPrimaryBusinessId);
                                });
                            }}
                        />
                    )}
                />
                    <RelatedRequirementsSidebarField
                        selectedRequirements={bug.requirementId && bug.requirementTitle ? [{
                            id: bug.requirementId,
                            title: bug.requirementTitle,
                            requirementNo: bug.requirementNo,
                        }] : []}
                        readOnly={patching}
                        multiple={false}
                        onOpenRequirement={onOpenRequirement}
                        onChange={async (ids) => {
                            setSidebarSaveError(false);
                            try {
                                await onPatch({ requirementId: ids[0] ?? '' });
                            } catch (error) {
                                setSidebarSaveError(true);
                                showNotification({ type: 'error', message: '保存失败，修改已保留，请重试' });
                                throw error;
                            }
                        }}
                    />
                </SidebarSection>

                <MembersTab bug={bug} onPatch={onPatch} patching={patching} />
            </aside>

        </div>
    );
}

function BugAttachments({ bugId, projectId, attachments }: { bugId: string; projectId?: string; attachments: BugAttachment[] }) {
    const queryClient = useQueryClient();
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const [uploading, setUploading] = useState(false);
    const [deleting, setDeleting] = useState<string | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<BugAttachment | null>(null);
    const deletingIdsRef = useRef<Set<string>>(new Set());

    const supported = attachments
        .map((attachment) => ({ ...attachment, kind: getBugAttachmentKind(attachment.fileUrl) }))
        .filter((attachment) => attachment.kind !== 'unsupported');

    const handleFilesSelected = (files: FileList | null) => {
        const selected = Array.from(files ?? []);
        if (fileInputRef.current) fileInputRef.current.value = '';
        for (const file of selected) {
            const error = validateBugAttachmentFile(file);
            if (error) {
                void appMessage.error(error);
                continue;
            }
            void handleUpload(file);
        }
    };

    const handleUpload = async (file: File) => {
        setUploading(true);
        try {
            const uploaded = await uploadProjectMaterial(file, {
                projectId,
                category: 'bug-attachment',
                entityType: 'bug',
                entityId: bugId,
            });
            await createAttachment({
                entityType: 'bug',
                entityId: bugId,
                fileUrl: uploaded.url,
                fileName: file.name,
            });
            void appMessage.success('附件已上传');
            await queryClient.invalidateQueries({ queryKey: ['bug-detail', bugId] });
        } catch (err) {
            void appMessage.error(err instanceof Error ? err.message : '附件上传失败');
        } finally {
            setUploading(false);
        }
    };

    const handleDelete = async (attachmentId: string) => {
        if (deletingIdsRef.current.has(attachmentId)) return;
        deletingIdsRef.current.add(attachmentId);
        setDeleting(attachmentId);
        try {
            await deleteAttachment(attachmentId);
            void appMessage.success('附件已删除');
            await queryClient.invalidateQueries({ queryKey: ['bug-detail', bugId] });
            setDeleteTarget((current) => (current?.id === attachmentId ? null : current));
        } catch (err) {
            void appMessage.error(err instanceof Error ? err.message : '删除失败');
        } finally {
            deletingIdsRef.current.delete(attachmentId);
            setDeleting((current) => (current === attachmentId ? null : current));
        }
    };

    return (
        <>
            <div className="detail-description-attachments flex min-w-0 flex-col gap-3">
            <div className="flex min-w-0 flex-col gap-2">
                {supported.length > 0 && (
                    <div className="flex min-w-0 flex-wrap items-start gap-2" data-node-id="2310:291631">
                        {supported.map((attachment) => {
                            const name = resolveAttachmentFileName(attachment.fileUrl, attachment.fileName);
                            const isDeleting = deleting === attachment.id;
                            const isArchive = attachment.kind === 'archive';
                            const previewUrl = attachment.kind === 'document'
                                ? getAttachmentContentUrl(attachment.id)
                                : attachment.fileUrl;
                            return (
                                <div
                                    key={attachment.id}
                                    className="requirement-description-attachment bug-detail-attachment"
                                >
                                    <a
                                        href={previewUrl}
                                        className="flex min-w-0 cursor-pointer items-center gap-1 text-left no-underline hover:no-underline"
                                        title={isArchive ? `下载 ${name}` : `预览 ${name}`}
                                        download={isArchive ? name : undefined}
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            // 压缩包无预览能力，走浏览器原生下载。
                                            if (isArchive) return;
                                            event.preventDefault();
                                            openPreviewModal({ url: previewUrl, fileName: name });
                                        }}
                                    >
                                        <span className="flex size-4 shrink-0 items-center justify-center overflow-hidden text-[var(--color-text-text-tertiary)]" aria-hidden>
                                            {attachment.kind === 'video' ? <FileVideo size={14} /> : isArchive ? <FileArchive size={14} /> : <FileText size={14} />}
                                        </span>
                                        <span className="max-w-[260px] truncate text-[13px] font-normal leading-none text-[var(--text-text-primary,var(--app-text))]">
                                            {name}
                                        </span>
                                    </a>
                                    <InlineDeleteConfirmTooltip
                                        opened={deleteTarget?.id === attachment.id}
                                        onOpenChange={(open) => setDeleteTarget(open ? attachment : null)}
                                        loading={isDeleting}
                                        onConfirm={() => void handleDelete(attachment.id)}
                                    >
                                        <button
                                            type="button"
                                            className="requirement-description-attachment-remove bug-detail-attachment-remove"
                                            aria-busy={isDeleting}
                                            aria-label={`删除附件 ${name}`}
                                            disabled={isDeleting}
                                            onClick={() => setDeleteTarget((current) => current?.id === attachment.id ? null : attachment)}
                                        >
                                            {isDeleting ? (
                                                <InlineLoading size={8} />
                                            ) : (
                                                <X size={12} aria-hidden />
                                            )}
                                        </button>
                                    </InlineDeleteConfirmTooltip>
                                </div>
                            );
                        })}
                    </div>
                )}
                <input
                    ref={fileInputRef}
                    type="file"
                    multiple
                    accept={BUG_ATTACHMENT_ACCEPT}
                    className="hidden"
                    disabled={uploading}
                    onChange={(event) => handleFilesSelected(event.target.files)}
                />
                <GateTooltip label={`上传附件（${BUG_ATTACHMENT_FORMAT_HINT}）`} zIndex={1300}>
                    <button
                        type="button"
                        disabled={uploading}
                        aria-label="上传附件"
                        className="requirement-description-upload"
                        onClick={() => fileInputRef.current?.click()}
                    >
                        <span className="requirement-description-upload-icon">{uploading ? <InlineLoading /> : <PaperclipIcon />}</span>
                        <span>上传附件</span>
                    </button>
                </GateTooltip>
            </div>
            </div>
        </>
    );
}

// ===== 涉及人员 Tab =====

type BugAssigneeOption = {
    value: string;
    label: string;
    username: string;
    avatarUrl?: string;
};

function MembersTab({
    bug,
    onPatch,
    patching,
}: {
    bug: BugDetail;
    onPatch: (p: PatchBugInput) => Promise<unknown>;
    patching: boolean;
}) {
    const assigneeSelection = usePropertySelectionDraft<string[]>({
        value: bug.assigneeUserIds ?? [], equal: areSameIdSet, closeOnCommit: true,
        saving: patching, onSave: next => onPatch({ assigneeUserIds: next }),
        onClose: () => setAssigneeKeyword(''),
    });
    const assigneeDraft = assigneeSelection.draft;
    const assigneeOptionCacheRef = useRef(new Map<string, BugAssigneeOption>());
    const [assigneeKeyword, setAssigneeKeyword] = useState('');
    const debouncedAssigneeKeyword = useDebounce(assigneeKeyword, { wait: 300 });

// 已在上方声明，此处删除重复代码

    const { data: pagedUsers, isLoading: isLoadingPagedUsers } = useUsersQuery({ status: 'ACTIVE', page: 1, pageSize: 50 });
    const { data: searchedUsers, isFetching: isSearchingUsers } = useUsersQuery(
        { status: 'ACTIVE', keyword: debouncedAssigneeKeyword.trim() },
        { enabled: Boolean(debouncedAssigneeKeyword.trim()) },
    );

    const { orderOptions } = useUserPickerOrder();
    const userOptions = useMemo(() => {
        const source = debouncedAssigneeKeyword.trim() ? searchedUsers?.list : pagedUsers?.list;
        const options: BugAssigneeOption[] = (source ?? []).map((u) => ({
            value: u.id,
            label: `${u.username}${u.userKey ? ` (${u.userKey})` : ''}`,
            username: u.username,
            avatarUrl: u.avatarUrl || undefined,
        }));
        const seen = new Set(options.map((o) => o.value));
        const pushIfMissing = (id: string, name: string, avatarUrl?: string) => {
            if (id && !seen.has(id)) {
                seen.add(id);
                options.push({ value: id, label: name || id, username: name || id, avatarUrl: avatarUrl || undefined });
            }
        };
        for (const a of bug.assignees ?? []) {
            pushIfMissing(a.userId, a.userName, a.avatarUrl);
        }
        for (const w of bug.watchers ?? []) {
            const wid = typeof w === 'string' ? w : w.id;
            const wname = typeof w === 'string' ? '' : w.name;
            const wAvatar = typeof w === 'string' ? undefined : w.avatarUrl;
            pushIfMissing(wid, wname, wAvatar);
        }
        for (const userId of assigneeDraft) {
            const cached = assigneeOptionCacheRef.current.get(userId);
            if (cached && !seen.has(userId)) {
                seen.add(userId);
                options.push(cached);
            }
        }
        // 统一选人规则：屏蔽接口巡检账号，并把最近选过的人补进候选
        // 经办人 / 关注人共用这份候选，各自的「已选置顶」在下拉里单独处理
        const ordered = orderOptions(options, {
            searching: Boolean(debouncedAssigneeKeyword.trim()),
            fromRecent: (recent) => ({ ...recent, username: recent.label }),
        });
        ordered.forEach((option) => assigneeOptionCacheRef.current.set(option.value, option));
        return ordered;
    }, [assigneeDraft, debouncedAssigneeKeyword, orderOptions, pagedUsers?.list, searchedUsers?.list, bug.assignees, bug.watchers]);
    const resolveAssigneeUsers = (ids: string[]) => ids.map((userId) => {
        const assignee = bug.assignees?.find((item) => item.userId === userId);
        const option = userOptions.find((item) => item.value === userId);
        return {
            userId,
            label: assignee?.userName || option?.username || option?.label || userId,
            avatarUrl: assignee?.avatarUrl || option?.avatarUrl,
        };
    });
    const assigneeUsers = resolveAssigneeUsers(
        bug.assigneeUserIds?.length
            ? bug.assigneeUserIds
            : (bug.assignees ?? []).map((assignee) => assignee.userId),
    );
    const watcherIds = useMemo(() => normalizeWatcherIds(bug.watchers), [bug.watchers]);
    const watcherNames = useMemo(() => normalizeWatcherNames(bug.watchers), [bug.watchers]);
    const watcherAvatars = useMemo(() => normalizeWatcherAvatars(bug.watchers), [bug.watchers]);
    const watcherSelection = usePropertySelectionDraft<string[]>({
        value: watcherIds, equal: areSameIdSet, closeOnCommit: true,
        onSave: next => onPatch({ watchers: next }),
        onClose: () => setAssigneeKeyword(''),
    });
    const watcherUsers = watcherIds.map((userId) => {
        const option = userOptions.find((item) => item.value === userId);
        return {
            userId,
            label: option?.username || watcherNames.get(userId) || option?.label || userId,
            avatarUrl: option?.avatarUrl || watcherAvatars.get(userId),
        };
    });
    const handleSaveAssignee = async (next: string[]) => {
        if (!next.length) { assigneeSelection.cancel(); return; }
        assigneeSelection.updateDraft(next);
        await assigneeSelection.commit(next);
    };

    const handleSaveWatchers = async (values: string[]) => {
        watcherSelection.updateDraft(values);
        await watcherSelection.commit(values);
    };

    return (
        <>
            <SidebarSection title="参与人员">
                <div className="flex min-h-[28px] min-w-0 items-start">
                    <span className="flex h-7 w-[72px] shrink-0 items-center property-label">经办人</span>
                    <div className="min-w-0 flex-1">
                        {assigneeSelection.opened ? <BugMembersEditor label="经办人"
                            value={assigneeSelection.draft} options={userOptions}
                            loading={debouncedAssigneeKeyword.trim() ? isSearchingUsers : isLoadingPagedUsers}
                            nameById={new Map(assigneeUsers.map(user => [user.userId, user.label]))}
                            avatarById={new Map(assigneeUsers.filter(user => user.avatarUrl).map(user => [user.userId, user.avatarUrl!]))}
                            onSearch={setAssigneeKeyword} onDraftChange={assigneeSelection.updateDraft} onConfirm={handleSaveAssignee}
                        /> : <PropertyMembersPreview users={assigneeUsers}>
                            <button type="button" aria-label="编辑经办人" onClick={assigneeSelection.open}
                                disabled={patching || assigneeSelection.localSaving}
                                className="property-value-interactive flex h-6 w-full min-w-0 cursor-pointer items-center rounded-full border-0 bg-transparent px-2 text-left hover:bg-[var(--color-cmpt-button-soft)] disabled:cursor-default">
                                {assigneeUsers.length ? <BugAssigneeAvatarStack users={assigneeUsers} /> : <PropertyEmptyValue field="经办人" />}
                            </button>
                        </PropertyMembersPreview>}
                        <PropertySelectionFeedback saving={assigneeSelection.localSaving} error={assigneeSelection.error} onRetry={() => void assigneeSelection.commit()} />
                    </div>
                </div>
                <div className="flex h-[28px] min-w-0 items-center">
                    <span className="w-[72px] shrink-0 property-label">创建人</span>
                    <div className="flex min-w-0 flex-1 items-center gap-1 px-2 py-1">
                        {bug.discovererName ? (
                            <GateTooltip label={bug.discovererName}>
                                <GateAvatar
                                    size={16}
                                    src={bug.discovererAvatarUrl || null}
                                    rounded
                                    className="justify-center !text-[11px] !font-semibold"
                                    style={!bug.discovererAvatarUrl ? { backgroundColor: getPersonAvatarColor(bug.discovererName), color: '#fff' } : undefined}
                                >
                                    {!bug.discovererAvatarUrl && bug.discovererName.slice(0, 1).toUpperCase()}
                                </GateAvatar>
                            </GateTooltip>
                        ) : (
                            <span className="size-5 rounded-full bg-[var(--app-surface-alt)]" />
                        )}
                        {bug.discovererName && <CascaderOptionLabel text={bug.discovererName} alwaysShow className="property-value-text">{propertyPersonName(bug.discovererName)}</CascaderOptionLabel>}
                    </div>
                </div>
                <div className="flex min-h-[28px] min-w-0 items-start">
                    <span className="flex h-7 w-[72px] shrink-0 items-center property-label">关注人</span>
                    <div className="min-w-0 flex-1">
                        {watcherSelection.opened ? (
                            <BugMembersEditor
                                value={watcherSelection.draft}
                                options={userOptions}
                                loading={debouncedAssigneeKeyword.trim() ? isSearchingUsers : isLoadingPagedUsers}
                                nameById={watcherNames}
                                avatarById={watcherAvatars}
                                onSearch={setAssigneeKeyword}
                                onConfirm={handleSaveWatchers}
                            />
                        ) : (
                            <PropertyMembersPreview users={watcherUsers}><button
                                type="button"
                                className="property-value-interactive flex h-6 w-full min-w-0 cursor-pointer items-center rounded-full border-0 bg-transparent px-2 text-left hover:bg-[var(--color-cmpt-button-soft)] disabled:cursor-default disabled:opacity-60"
                                aria-label={watcherUsers.length > 0 ? '编辑关注人' : '添加关注人'}
                                onClick={watcherSelection.open}
                                disabled={patching || watcherSelection.localSaving}
                            >
                                {watcherUsers.length > 0 ? <BugAssigneeAvatarStack users={watcherUsers} /> : <BugWatcherEmptyDisplay />}
                            </button></PropertyMembersPreview>
                        )}
                        <PropertySelectionFeedback saving={watcherSelection.localSaving} error={watcherSelection.error} onRetry={() => void watcherSelection.commit()} />
                    </div>
                </div>
            </SidebarSection>
        </>
    );
}
/** 挂载时执行一次回调（用于编辑器每次进入编辑态时重置状态） */
function RunOnMount({ onMount }: { onMount: () => void }) {
    const onMountRef = useRef(onMount);
    onMountRef.current = onMount;
    useLayoutEffect(() => {
        onMountRef.current();
    }, []);
    return null;
}

function BugWatcherEmptyDisplay() {
    return <PropertyEmptyValue field="关注人" />;
}


function BugMembersEditor({
    label = '关注人',
    value,
    options,
    loading,
    nameById,
    avatarById,
    onSearch,
    onConfirm,
    onDraftChange,
}: {
    label?: string;
    value: string[];
    options: { value: string; label: string; username?: string; avatarUrl?: string }[];
    loading: boolean;
    nameById: Map<string, string>;
    avatarById: Map<string, string>;
    onSearch: (kw: string) => void;
    onConfirm: (next: string[]) => Promise<void>;
    onDraftChange?: (next: string[]) => void;
}) {
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const optionCache = useRef(new Map<string, (typeof options)[number]>());
    options.forEach(option => optionCache.current.set(option.value, option));
    const [draft, setDraft] = useState<string[]>(value);
    const draftRef = useRef<string[]>(value);
    const savePendingRef = useRef(false);
    useEffect(() => {
        setDraft(value);
        draftRef.current = value;
    }, [value]);
    const saveDraft = async () => {
        if (savePendingRef.current) return;
        savePendingRef.current = true;
        try {
            await onConfirm(draftRef.current);
        } finally {
            savePendingRef.current = false;
        }
    };
    const selectedUsers = draft.map((userId) => {
        const option = optionCache.current.get(userId);
        return {
            userId,
            label: option?.username || nameById.get(userId) || option?.label || userId,
            avatarUrl: option?.avatarUrl || avatarById.get(userId),
        };
    });
    const watcherSelectOptions = orderOptions(
        [
            ...options.map(({ value: optionValue, label, username }) => ({ value: optionValue, label: username || label })),
            ...selectedUsers.map((user) => ({ value: user.userId, label: user.label })),
        ],
        { selectedIds: draft, searching: true },
    );
    return (
        <div onKeyDown={event => { if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); void saveDraft(); } }}><SidebarUserMultiSelect
            value={draft}
            data={watcherSelectOptions}
            defaultDropdownOpened
            searchPlaceholder={`搜索${label}`}
            searchBoxLoading={loading}
            nothingFound={<EmptyState variant="compact" label={loading ? '正在加载...' : '暂无匹配人员'} />}
            {...propertyMenuProps('people')}
            className="w-full max-w-full shrink-0"
            renderOption={({ option, checked }) => {
                const optionValue = typeof option === 'string' ? option : option.value;
                const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                const userOption = optionCache.current.get(optionValue);
                return (
                    <SidebarUserOptionRow
                        avatarUrl={userOption?.avatarUrl}
                        label={optionLabel}
                        trailing={<SidebarUserOptionCheck checked={checked} />}
                    />
                );
            }}
            onSearchChange={onSearch}
            onChange={(ids) => {
                const next = [...new Set(ids.filter(Boolean))];
                rememberPicks(
                    pickAddedUserIds(draftRef.current, next),
                    options.map((option) => ({ ...option, label: option.username || option.label })),
                );
                setDraft(next);
                draftRef.current = next;
                onDraftChange?.(next);
            }}
            onDropdownClose={() => void saveDraft()}
            targetComponent={({ onClick, dropdownOpened }) => (
                <button
                    type="button"
                    className="flex h-6 w-full max-w-full min-w-0 cursor-pointer items-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-2 text-left"
                    aria-expanded={Boolean(dropdownOpened)}
                    aria-label={`编辑${label}`}
                    onClick={onClick}
                >
                    {selectedUsers.length > 0 ? <BugAssigneeAvatarStack users={selectedUsers} /> : <PropertyEmptyValue field={label} />}
                </button>
            )}
        /></div>
    );
}
