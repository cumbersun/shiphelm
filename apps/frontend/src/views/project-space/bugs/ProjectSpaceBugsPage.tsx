import tableHeaderStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { useCallback, useEffect, useMemo, useState, type MouseEvent } from 'react';
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { BugsWorkspace } from './BugsWorkspace';
import { BugCreateModal } from './BugCreateModal';
import { BugDetailPreviewDrawer } from './BugDetailPreviewDrawer';
import {
    LegacyEntityViewToolbar,
    type LegacyEntityViewState,
} from '@/components/advanced-entity/LegacyEntityViewToolbar';
import { MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import type { EntityView } from '@/components/advanced-entity/advancedEntityTypes';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { useAgentOverlayStore } from '@/views/codrive-agent/store/agentOverlayStore';
import { CreateButton, PageHeader, RightDrawer } from '@/ui';
import { isBlankAreaClick } from '@/utils/blankAreaClick';
import { mergeRequirementDrawerShareSearchParams } from '@/views/requirement-lifecycle/requirementDetailPreview';
import styles from '../ProjectSpaceManagementRenewal.module.css';
import '../RequirementManagementPage.module.css';
import { BUG_DETAIL_FULLSCREEN_PARAM, buildBugDetailFullPagePath } from './bugDetailPreview';

const BUG_DEFAULT_VIEW_ID = 'bug_system_all';
const BUG_SYSTEM_VIEWS: EntityView[] = [
    {
        id: BUG_DEFAULT_VIEW_ID,
        entity: 'bugs',
        name: '全部',
        visibility: 'space',
        isSystem: true,
        config: {
            baseView: 'all',
            sort: [{ field: 'created_at', order: 'desc' }],
        },
    },
];
function safeInternalReturnPath(value: string | null) {
    const path = value?.trim() ?? '';
    if (!path || !path.startsWith('/') || path.startsWith('//')) return '';
    return path;
}

export function ProjectSpaceBugsPage() {
    const [searchParams, setSearchParams] = useSearchParams();
    const { id: detailBugId } = useParams<{ id: string }>();
    const location = useLocation();
    const navigate = useNavigate();
    const currentSpaceId = searchParams.get('spaceId');
    const currentUser = useCurrentUserStore((state) => state.user);
    const [bugEntityView, setBugEntityView] = useState<LegacyEntityViewState | null>(null);
    const [bugViewLoading, setBugViewLoading] = useState(() => {
        const requestedViewId = searchParams.get('viewId');
        return Boolean(requestedViewId && !BUG_SYSTEM_VIEWS.some((view) => view.id === requestedViewId));
    });
    const bugViewContext = useMemo(() => ({
        spaceId: currentSpaceId,
        currentUserId: currentUser?.userId,
        currentUserName: currentUser?.username,
    }), [currentSpaceId, currentUser?.userId, currentUser?.username]);
    const handleBugViewChange = useCallback((state: LegacyEntityViewState) => {
        setBugEntityView(state);
    }, []);
    const [createOpen, setCreateOpen] = useState(false);
    const [visibleBugIds, setVisibleBugIds] = useState<string[]>([]);
    // 关闭详情抽屉后重新拉一次列表：抽屉打开期间他人可能改动了同一批 BUG
    const [listRefreshKey, setListRefreshKey] = useState(0);
    const collapseToDrawerIfHalfOpen = useAgentOverlayStore(
        (state) => state.collapseToDrawerIfHalfOpen,
    );
    const setDetailOpen = useAgentOverlayStore((state) => state.setDetailOpen);
    const detailOpen = Boolean(detailBugId);

    useEffect(() => {
        setDetailOpen(createOpen || detailOpen);
    }, [createOpen, detailOpen, setDetailOpen]);

    // 依赖变化时不能先写 false：从列表进入 /bugs/:id 会先执行旧 effect 的 cleanup，
    // 造成 Abee 展开按钮短暂出现，父子组件写入顺序不同时还会停留在错误状态。
    // 清理只应发生在 BUG 页面真正卸载时。
    useEffect(() => () => {
        setDetailOpen(false);
    }, [setDetailOpen]);

    useEffect(() => {
        if (detailOpen) collapseToDrawerIfHalfOpen();
    }, [collapseToDrawerIfHalfOpen, detailOpen]);

    useEffect(() => {
        if (searchParams.get('create') !== '1' || !currentSpaceId) return;
        setCreateOpen(true);
        const next = new URLSearchParams(searchParams);
        next.delete('create');
        setSearchParams(next, { replace: true });
    }, [currentSpaceId, searchParams, setSearchParams]);

    const openCreateModal = () => setCreateOpen(true);

    const handleVisibleBugIdsChange = useCallback((bugIds: string[]) => {
        setVisibleBugIds((current) => (
            current.length === bugIds.length && current.every((id, index) => id === bugIds[index])
                ? current
                : bugIds
        ));
    }, []);

    const bugListSearchWithoutRequirement = useCallback((search: string) => {
        return mergeRequirementDrawerShareSearchParams(new URLSearchParams(search), {
            previewRequirementId: null,
            workItemId: null,
        });
    }, []);

    const handleBugIdChange = useCallback((bugId: string) => {
        const nextSearchParams = bugListSearchWithoutRequirement(location.search);
        const query = nextSearchParams.toString();
        navigate(`/project-space/bugs/${encodeURIComponent(bugId)}${query ? `?${query}` : ''}`);
    }, [bugListSearchWithoutRequirement, location.search, navigate]);

    const handleOpenDetailPage = useCallback(() => {
        if (!detailBugId) return;
        navigate(buildBugDetailFullPagePath(detailBugId, new URLSearchParams(location.search)));
    }, [detailBugId, location.search, navigate]);

    const handleDetailDrawerOpenChange = useCallback((nextOpen: boolean) => {
        if (nextOpen || !detailBugId) return;

        setListRefreshKey((current) => current + 1);

        const returnTo = safeInternalReturnPath(searchParams.get('returnTo'));
        if (returnTo) {
            navigate(returnTo, { replace: true });
            return;
        }

        const nextSearchParams = bugListSearchWithoutRequirement(location.search);
        nextSearchParams.delete(BUG_DETAIL_FULLSCREEN_PARAM);
        const nextSearch = nextSearchParams.toString();
        navigate(
            { pathname: '/project-space/bugs', search: nextSearch ? `?${nextSearch}` : '' },
            { replace: true },
        );
    }, [bugListSearchWithoutRequirement, detailBugId, location.search, navigate, searchParams]);

    const handlePageClick = useCallback((event: MouseEvent<HTMLDivElement>) => {
        if (!detailBugId) return;
        // 判据走共享的 isBlankAreaClick：它按真实 DOM 归属排掉 Portal 里的点击，
        // 否则关文档预览弹窗（遮罩挂在 body 下）会连详情抽屉一起关掉
        if (!isBlankAreaClick(event)) return;
        handleDetailDrawerOpenChange(false);
    }, [detailBugId, handleDetailDrawerOpenChange]);

    return (
        <div
            className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}
            onClick={handlePageClick}
        >
            <div className={styles.surface}>
                <PageHeader title="BUG管理" showIcon={false} variant="management" className={styles.header} />
                <div className={`${styles.body} ${tableHeaderStyles.container}`}>
                    <section className={`${MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME} !border-0 !px-0 !pt-0 !pb-0 !bg-transparent`}>
                        <BugsWorkspace
                        refreshKey={listRefreshKey}
                        activeBugId={detailBugId}
                        spaceId={currentSpaceId}
                        entityViewState={bugEntityView}
                        entityViewLoading={bugViewLoading}
                        currentUserId={currentUser?.userId}
                        agentDetailOpen={createOpen || detailOpen}
                        onVisibleBugIdsChange={handleVisibleBugIdsChange}
                        viewToolbar={({ leadingActions, trailingActions, saveConfigPatch, queryFeedback }) => (
                            <LegacyEntityViewToolbar
                                queryFeedback={queryFeedback}
                                queryEntity="bug"
                                frontendEntity="bugs"
                                systemViews={BUG_SYSTEM_VIEWS}
                                defaultViewId={BUG_DEFAULT_VIEW_ID}
                                context={bugViewContext}
                                persistTemporaryFilters
                                variant="renewal"
                                density="compact"
                                primaryAction={(
                                    <CreateButton iconSize={14} size="xs" h={32} px={12} radius={99} onClick={openCreateModal}>
                                        新建BUG
                                    </CreateButton>
                                )}
                                saveConfigPatch={saveConfigPatch}
                                leadingActions={leadingActions}
                                trailingActions={trailingActions}
                                onChange={handleBugViewChange}
                                onRequestedViewLoadingChange={setBugViewLoading}
                            />
                        )}
                    />
                    </section>
                </div>
            </div>

            <RightDrawer
                dataNodeId="bug-create-drawer"
                open={createOpen}
                onOpenChange={setCreateOpen}
                width="min(1248px, calc(100vw - 48px))"
                zIndex={1002}
                closeOnClickOutside={false}
            >
                {({ close }) => (
                    <BugCreateModal
                        open={createOpen}
                        spaceId={currentSpaceId}
                        onClose={close}
                    />
                )}
            </RightDrawer>

            <BugDetailPreviewDrawer
                open={Boolean(detailBugId)}
                bugId={detailBugId}
                bugIds={visibleBugIds}
                onBugIdChange={handleBugIdChange}
                onOpenChange={handleDetailDrawerOpenChange}
                spaceId={currentSpaceId ?? undefined}
                onOpenFullPage={handleOpenDetailPage}
                removeScrollLock
            />
        </div>
    );
}
