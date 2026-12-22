import tableHeaderStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { useCallback, useEffect, useMemo, useState, type MouseEvent as ReactMouseEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert, Button } from 'antd';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { AdvancedEntityListPage } from '@/components/advanced-entity/AdvancedEntityListPage';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { CreateButton, ManagementListCardSkeleton, PageHeader, RightDrawer } from '@/ui';
import { WINDOW_TOP_BAR_HEIGHT, isDesktopClient } from '@/components/WindowTopBar';
import { CreateRequirementPage } from '@/views/requirement-create/CreateRequirementPage';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import {
    buildRequirementDetailFullPagePath,
    mergeRequirementDrawerShareSearchParams,
    readRequirementDrawerShareParams,
    resolveRequirementDetailPreviewAction,
} from '@/views/requirement-lifecycle/requirementDetailPreview';
import { useAgentOverlayStore } from '@/views/codrive-agent/store/agentOverlayStore';
import { isBlankAreaClick } from '@/utils/blankAreaClick';
import { createRequirementManagementConfig } from './requirementManagementConfig';
import { loadRequirementManagementMetadata } from './requirementManagementQueryAdapter';
import styles from './RequirementManagementPage.module.css';

export function RequirementManagementPageV5() {
    const navigate = useNavigate();
    const [searchParams, setSearchParams] = useSearchParams();
    const drawerShare = readRequirementDrawerShareParams(searchParams);
    const [createDrawerOpen, setCreateDrawerOpen] = useState(false);
    const [previewRequirementId, setPreviewRequirementId] = useState<string | null>(
        drawerShare.previewRequirementId,
    );
    const [previewNodeId, setPreviewNodeId] = useState<string>();
    const [previewParticipantRole, setPreviewParticipantRole] = useState<string>();
    const [previewRequirementIds, setPreviewRequirementIds] = useState<string[]>([]);
    const [listRefreshKey, setListRefreshKey] = useState(0);
    const currentSpaceId = searchParams.get('spaceId');
    const initialCommandSearch = useMemo(() => searchParams.get('source') === 'cmdk' ? {
        keyword: searchParams.get('keyword') ?? '',
        statuses: searchParams.get('status')?.split(',').filter(Boolean) ?? [],
        priorities: searchParams.get('priority')?.split(',').filter(Boolean) ?? [],
        personId: searchParams.get('participantUserId') ?? undefined,
        personName: searchParams.get('personName') ?? undefined,
    } : undefined, []);
    const currentUser = useCurrentUserStore((state) => state.user);
    const collapseToDrawerIfHalfOpen = useAgentOverlayStore(
        (state) => state.collapseToDrawerIfHalfOpen,
    );
    const setDetailOpen = useAgentOverlayStore((state) => state.setDetailOpen);

    useEffect(() => {
        const handler = () => setListRefreshKey((key) => key + 1);
        window.addEventListener('aicp:list-refresh', handler);
        return () => window.removeEventListener('aicp:list-refresh', handler);
    }, []);

    useEffect(() => {
        if (searchParams.get('create') !== '1' || !currentSpaceId) return;
        setCreateDrawerOpen(true);
        const next = new URLSearchParams(searchParams);
        next.delete('create');
        setSearchParams(next, { replace: true });
    }, [currentSpaceId, searchParams, setSearchParams]);

    // URL → 抽屉：支持复制链接打开需求抽屉 / 直进任务
    useEffect(() => {
        const { previewRequirementId: fromUrl } = readRequirementDrawerShareParams(searchParams);
        setPreviewRequirementId((current) => (current === fromUrl ? current : fromUrl));
    }, [searchParams]);

    const patchDrawerShareParams = (next: {
        previewRequirementId?: string | null;
        workItemId?: string | null;
    }) => {
        const currentShare = readRequirementDrawerShareParams(searchParams);
        const merged = mergeRequirementDrawerShareSearchParams(searchParams, {
            previewRequirementId:
                next.previewRequirementId === undefined
                    ? currentShare.previewRequirementId
                    : next.previewRequirementId,
            workItemId:
                next.workItemId === undefined ? currentShare.workItemId : next.workItemId,
        });
        if (merged.toString() === searchParams.toString()) return;
        setSearchParams(merged, { replace: true });
    };

    const metadataQuery = useQuery({
        queryKey: ['query-platform', 'schema', 'lazy-filter-options-v1', 'requirement', currentSpaceId],
        queryFn: () => loadRequirementManagementMetadata(currentSpaceId),
        staleTime: 5 * 60_000,
    });
    // ⌘/Ctrl/中键点击需求行时在新标签页打开的需求详情整页
    const getRequirementHref = useCallback(
        (row: { id: string }) => buildRequirementDetailFullPagePath(row.id, {
            searchParams: { spaceId: currentSpaceId },
        }),
        [currentSpaceId],
    );

    const config = useMemo(
        () => metadataQuery.data ? createRequirementManagementConfig(metadataQuery.data) : null,
        [metadataQuery.data],
    );
    const closePreviewRequirement = () => {
        setPreviewNodeId(undefined);
        setPreviewParticipantRole(undefined);
        setPreviewRequirementId(null);
        setPreviewRequirementIds([]);
        patchDrawerShareParams({ previewRequirementId: null, workItemId: null });
        setListRefreshKey((current) => current + 1);
    };

    const handlePageClick = (event: ReactMouseEvent<HTMLDivElement>) => {
        if (!previewRequirementId) return;
        if (!isBlankAreaClick(event)) return;
        closePreviewRequirement();
    };

    useEffect(() => {
        setDetailOpen(previewRequirementId !== null || createDrawerOpen);
        return () => setDetailOpen(false);
    }, [createDrawerOpen, previewRequirementId, setDetailOpen]);

    return (
        <div
            className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page}`}
            onClick={handlePageClick}
        >
            <div className={styles.surface}>
                <PageHeader
                    title="需求管理"
                    showIcon={false}
                    variant="management"
                    className={styles.header}
                />

                <div className={`flex min-h-0 min-w-0 flex-1 ${styles.body} ${tableHeaderStyles.container}`}>
                    {/* schema 元数据是列表的前置条件，未就绪时整块用列表骨架占位。
                        原来是 min-h-56 的转圈块，比就绪后的列表矮，会跳一次高度 */}
                    {metadataQuery.isPending ? (
                        <ManagementListCardSkeleton />
                    ) : metadataQuery.isError || !config ? (
                        <Alert
                            type="error"
                            title="需求查询配置加载失败"
                            description={metadataQuery.error instanceof Error ? metadataQuery.error.message : '请稍后重试'}
                            action={(
                                <Button size="small" onClick={() => void metadataQuery.refetch()}>
                                    重试
                                </Button>
                            )}
                        />
                    ) : (
                        <AdvancedEntityListPage
                            config={config}
                            className="!border-0"
                            spaceId={currentSpaceId}
                            currentUserId={currentUser?.userId}
                            currentUserName={currentUser?.username}
                            refreshKey={listRefreshKey}
                            activeRowId={previewRequirementId}
                            getRowHref={getRequirementHref}
                            initialCommandSearch={initialCommandSearch}
                            columnConfigIconOnly
                            primaryAction={(
                                <CreateButton
                                    className="self-center shrink-0"
                                    iconSize={14}
                                    size="xs"
                                    h={32}
                                    px={12}
                                    radius={99}
                                    data-tour="tour-add-requirement-btn"
                                    onClick={() => setCreateDrawerOpen(true)}
                                >
                                    新建需求
                                </CreateButton>
                            )}
                            onRequirementScheduleClick={(row, rows, nodeId) => {
                                collapseToDrawerIfHalfOpen();
                                setDetailOpen(true);
                                setPreviewRequirementIds(rows.map((item) => item.id));
                                setPreviewNodeId(nodeId);
                                setPreviewParticipantRole(undefined);
                                setPreviewRequirementId(row.id);
                                patchDrawerShareParams({ previewRequirementId: row.id, workItemId: null });
                            }}
                            onRowClick={(row, rows, participantRole) => {
                                setPreviewNodeId(undefined);
                                setPreviewParticipantRole(participantRole);
                                collapseToDrawerIfHalfOpen();
                                resolveRequirementDetailPreviewAction({
                                    requirementId: row.id,
                                    navigate: (path) => navigate(path, { state: participantRole ? { requirementListRoleTarget: { requirementId: row.id, role: participantRole } } : undefined }),
                                    openDrawer: () => {
                                        setDetailOpen(true);
                                        setPreviewRequirementIds(rows.map((item) => item.id));
                                        setPreviewRequirementId(row.id);
                                        patchDrawerShareParams({
                                            previewRequirementId: row.id,
                                            workItemId: null,
                                        });
                                    },
                                });
                            }}
                        />
                    )}
                </div>
            </div>

            <style>{`
                [data-node-id="requirement-create-drawer"] {
                    --requirement-create-top-offset: ${isDesktopClient() ? WINDOW_TOP_BAR_HEIGHT : 0}px;
                }
            `}</style>
            <RightDrawer
                dataNodeId="requirement-create-drawer"
                open={createDrawerOpen}
                onOpenChange={setCreateDrawerOpen}
                width="min(1248px, calc(100vw - 48px))"
                zIndex={1002}
                closeOnClickOutside={false}
            >
                {({ close }) => (
                    <CreateRequirementPage
                        embedded
                        spaceId={currentSpaceId}
                        onCancel={close}
                        onCreated={() => {
                            close();
                            setListRefreshKey((current) => current + 1);
                        }}
                    />
                )}
            </RightDrawer>

            <RequirementDetailPreviewDrawer
                open={previewRequirementId !== null}
                requirementId={previewRequirementId}
                onOpenChange={(open) => {
                    if (!open) closePreviewRequirement();
                }}
                onClosePreview={closePreviewRequirement}
                requirementIds={previewRequirementIds}
                onRequirementIdChange={(requirementId) => {
                    setPreviewNodeId(undefined);
                    setPreviewParticipantRole(undefined);
                    setPreviewRequirementId(requirementId);
                    patchDrawerShareParams({
                        previewRequirementId: requirementId,
                        workItemId: null,
                    });
                }}
                initialParticipantRole={previewParticipantRole}
                initialSelectedCardId={previewNodeId}
                initialWorkItemId={drawerShare.workItemId ?? undefined}
            />
        </div>
    );
}
