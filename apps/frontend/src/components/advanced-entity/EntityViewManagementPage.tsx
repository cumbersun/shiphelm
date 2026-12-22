import { useListPagination } from '@/ui/useListPagination';
/**
 * @file src/components/advanced-entity/EntityViewManagementPage.tsx
 * @module query-views
 * @description 按业务线归档的视图管理列表，提供收藏、创建、编辑与目录维护。
 * @owner black-fe
 */
import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert, Button, Modal, Tabs, showNotification } from '@gate/gate-ui';
import { IconFolderPlus, IconRefresh } from '@/ui/icons';
import { CreateButton, DangerConfirmDialog, InlineLoading, PageHeader, Pagination, SearchInput } from '@/ui';
import { fetchSpaces } from '@/api/spaceApi';
import { createViewFolder, deleteViewFolder, updateViewFolder, setViewFavorite, type ViewFolder, type ViewManagementCatalog } from '@/api/queryViewManagementApi';
import { wasErrorToastShown } from '@/utils/errorToast';
import { readPageTabPreference, savePageTabPreference } from '@/utils/pageTabPreference';
import { searchQueryViewCollaborators } from '@/views/project-space/requirementManagementQueryAdapter';
import { ViewCreationConfigEditor } from './ViewCreationConfigEditor';
import { SaveEntityViewModal } from './SaveEntityViewModal';
import { ViewFolderDialog } from './ViewFolderDialog';
import { useViewFolderDisclosure } from './useViewFolderDisclosure';
import { ViewManagementTable } from './ViewManagementTable';
import { useViewManagementData } from './useViewManagementData';
import { buildViewTreeRows, paginateViewTreeRows, searchViewRows, favoriteFolderPaths, favoriteState, viewFolderOptions, visibleManagementViews, type ViewManagementTab, type ViewTreeRow } from './viewManagementTree';
import type { EntityView, EntityViewConfig, EntityViewContext, EntityViewPayload, EntityViewStore } from './advancedEntityTypes';
import type { EntityViewEntityFilter } from './entityViewManagementModel';
import { MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES, MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME, MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_STYLES, MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME, MANAGEMENT_PRIMARY_TAB_SIZE } from './managementListStyles';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { COMPACT_DIALOG_CLASS_NAMES, COMPACT_DIALOG_FOOTER_CLASS_NAME } from '@/ui/compactDialogStyles';
import tableStyles from './ManagementTableHeader.module.css';

const EMPTY_VIEWS: EntityView[] = [];
const EMPTY_CATALOG: ViewManagementCatalog = { folders: [], businesses: [], favorites: [], canCreateRoot: false };
const ENTITY_OPTIONS = [ { value: 'all', label: '全部类型' }, { value: 'projects', label: '项目' }, { value: 'requirements', label: '需求' }, { value: 'bugs', label: 'BUG' }, { value: 'feedbacks', label: '反馈' }, { value: 'tasks', label: '任务' } ];
const TAB_KEY = 'view-management:tab';
const TAB_VALUES: ViewManagementTab[] = ['all', 'favorites', 'created'];
type Props = {
    viewStore: EntityViewStore; context: EntityViewContext; spaceLabel?: string; entityFilter: EntityViewEntityFilter;
    listRefreshToken?: number; onEntityFilterChange: (value: EntityViewEntityFilter) => void;
    onViewOpen?: (view: EntityView) => void; onCreate?: (folderId?: string, ownership?: 'space' | 'personal') => void;
};
export function EntityViewManagementPage({ viewStore, context, listRefreshToken = 0, onViewOpen, onCreate }: Props) {
    const { views: list, catalog: catalogQuery, refresh, invalidate } = useViewManagementData(viewStore, context, listRefreshToken);
    const catalog = catalogQuery.data ?? EMPTY_CATALOG;
    const views = list.data?.views ?? EMPTY_VIEWS;
    const scope = 'personal' as const;
    const tabKey = context.currentUserId ? `${TAB_KEY}:user:${encodeURIComponent(context.currentUserId)}` : undefined;
    const [tabSelection, setTabSelection] = useState<{ key?: string; value: ViewManagementTab }>(() => ({
        key: tabKey,
        value: tabKey ? readPageTabPreference(tabKey, TAB_VALUES) ?? 'all' : 'all',
    }));
    const tab = tabSelection.key === tabKey ? tabSelection.value : tabKey ? readPageTabPreference(tabKey, TAB_VALUES) ?? 'all' : 'all';
    const canCreateHere = true;
    const [keyword, setKeyword] = useState('');
    const { collapsed, setCollapsed, moving, toggleFolder } = useViewFolderDisclosure();
    const settledCollapsed = useMemo(() => new Set([...collapsed].filter(id => !moving.has(id))), [collapsed, moving]);
    const [busy, setBusy] = useState(false);
    const [refreshing, setRefreshing] = useState(false);
    const [editConfig, setEditConfig] = useState<EntityViewConfig>();
    const [editSourceSpaces, setEditSourceSpaces] = useState<string[]>();
    const [editTarget, setEditTarget] = useState<EntityView>();
    const [copyTarget, setCopyTarget] = useState<EntityView>();
    const [deleteTarget, setDeleteTarget] = useState<ViewTreeRow>();
    const [folderDialog, setFolderDialog] = useState<{ parentId?: string; folder?: ViewFolder }>();
    const spacesQuery = useQuery({ queryKey: ['view-management', 'spaces'], queryFn: () => fetchSpaces({ status: 'ACTIVE', pageSize: 1000 }), enabled: Boolean(editTarget), staleTime: 300_000 });
    const folders = catalog.folders;
    const visible = useMemo(() => visibleManagementViews(views, folders, catalog.favorites, tab, context.currentUserId, keyword, 'all', 'all'), [views, folders, catalog.favorites, tab, context.currentUserId, keyword]);
    const loading = Boolean(context.spaceId) && (list.isPending || catalogQuery.isPending);
    const searching = Boolean(keyword.trim());
    const queryScope = JSON.stringify([context.spaceId, context.currentUserId, tab, scope, keyword]);
    const treeRows = useMemo(() => buildViewTreeRows(folders, visible, visible, settledCollapsed, false, tab === 'all', tab === 'favorites' ? favoriteFolderPaths(folders, catalog.favorites) : undefined), [folders, visible, settledCollapsed, tab, catalog.favorites]);
    const folderCount = treeRows.filter(row => row.kind === 'folder' && row.depth === 0).length;
    const rootViewCount = treeRows.filter(row => row.kind === 'view' && row.depth === 0).length;
    const paginationTotal = searching ? visible.length : folderCount + rootViewCount;
    const { page, pageSize, onChange } = useListPagination(queryScope, loading ? undefined : paginationTotal);
    const rows = useMemo(() => searching
        ? searchViewRows(folders, visible.slice((page - 1) * pageSize, page * pageSize))
        : paginateViewTreeRows(treeRows, page, pageSize), [searching, folders, visible, treeRows, page, pageSize]);
    const editCollaborators = useMemo(() => editTarget?.collaborators ?? [], [editTarget]);
    const editSpaces = useMemo(() => editTarget?.spaceIds ?? (editTarget?.spaceId ? [editTarget.spaceId] : []), [editTarget]);
    const editManagement = useMemo(() => editTarget?.management, [editTarget]);
    const error = list.error ?? catalogQuery.error;
    const run = async (operation: () => Promise<void>, success?: string) => {
        if (busy) return false;
        setBusy(true);
        try { await operation(); if (success) showNotification({ type: 'success', message: success }); return true; }
        catch (e) { if (!wasErrorToastShown(e)) showNotification({ type: 'error', message: e instanceof Error ? e.message : '操作失败，请重试' }); return false; }
        finally { setBusy(false); }
    };
    const toggleFavorite = (row: ViewTreeRow) => void run(async () => {
        const kind = row.kind === 'folder' ? 'folder' : 'view';
        const id = row.kind === 'folder' ? row.folder.id : row.view.id;
        const favorite = favoriteState(kind, id, folders, catalog.favorites, row.kind === 'view' ? row.view.management?.folderId : undefined);
        await setViewFavorite(kind, id, !favorite.active);
        await catalogQuery.refetch();
    }, '收藏状态已更新');
    const saveEdit = async (payload: Pick<EntityViewPayload, 'name' | 'visibility' | 'collaborators' | 'nav' | 'spaceIds' | 'management'>) => {
        if (!editTarget) return;
        const succeeded = await run(async () => {
            await viewStore.update(editTarget.id, { ...payload, config: editConfig, management: payload.management ? { ...payload.management, color: (editConfig?.colorBy ?? payload.management.color) as typeof payload.management.color } : undefined }, context);
            await invalidate({ viewId: editTarget.id });
        }, '视图信息已保存');
        if (succeeded) setEditTarget(undefined);
    };
    const remove = () => void run(async () => {
        if (!deleteTarget) return;
        if (deleteTarget.kind === 'folder') await deleteViewFolder(deleteTarget.folder.id);
        else await viewStore.delete(deleteTarget.view.id, context);
        setDeleteTarget(undefined); await invalidate(deleteTarget.kind === 'view' ? { viewId: deleteTarget.view.id } : undefined);
    }, '已删除');
    const copy = () => {
        if (!copyTarget) return;
        void run(async () => {
            if (!viewStore.copy) throw new Error('当前视图不支持创建副本');
            await viewStore.copy(copyTarget.id, context);
            setCopyTarget(undefined);
            await invalidate({ viewId: copyTarget.id });
        }, '已创建副本');
    };
    const deleteName = deleteTarget?.kind === 'folder' ? deleteTarget.folder.name : deleteTarget?.view.name;
    const folderViewDeletion = deleteTarget?.kind === 'folder' && deleteTarget.folder.scope !== 'personal'
        ? '空间视图将一并删除，个人视图保留并移至未归档'
        : '全部视图将一并删除';
    const deleteDescription = deleteTarget?.kind === 'folder' ? deleteTarget.folder.parentId
        ? `确认删除「${deleteName}」？其中的全部视图将移到一级文件夹，视图及原有权限、收藏和置顶均保留，工作项数据不受影响。`
        : `确认删除「${deleteName}」？其下子文件夹及${folderViewDeletion}，工作项数据不受影响。`
        : `确认删除「${deleteName}」？删除后协作者与收藏者均无法访问，工作项数据不受影响。`;
    return <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
        <div className={styles.surface}>
            <PageHeader title="视图管理" showIcon={false} variant="management" className={styles.header} />
            <div className={`${styles.body} ${tableStyles.table}`}>
                <section className={`${MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME} !border-0 !p-0 !bg-[var(--project-space-content-bg)]`}>
                    <div className="shrink-0">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <Tabs type="primary" size={MANAGEMENT_PRIMARY_TAB_SIZE} value={tab} removeTabsPx removeAnimation classNames={MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES} aria-label="视图列表" onChange={(next) => {
                                if (!next || !TAB_VALUES.includes(next as ViewManagementTab)) return;
                                setTabSelection({ key: tabKey, value: next as ViewManagementTab });
                                if (tabKey) savePageTabPreference(tabKey, next, TAB_VALUES);
                            }}>
                                <Tabs.List><Tabs.Tab value="all">全部</Tabs.Tab><Tabs.Tab value="favorites">我收藏的</Tabs.Tab><Tabs.Tab value="created">我创建的</Tabs.Tab></Tabs.List>
                            </Tabs>
                            <div className="ms-auto flex flex-wrap items-center gap-2">
                                {onCreate && canCreateHere ? <CreateButton iconSize={14} size="xs" h={32} px={12} radius={99} disabled={busy || loading || !context.spaceId} onClick={() => onCreate(undefined, scope)}>新建视图</CreateButton> : null}
                            </div>
                        </div>
                        <div className={MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME}>
                            <SearchInput styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES} className={`${MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME} max-w-full`} iconVariant="management-list" size="xs" h={32} value={keyword} placeholder="搜索视图名称" aria-label="搜索视图名称" onChange={(e) => setKeyword(e.target.value)} onClear={() => setKeyword('')} />
                            <Button type="secondary" size="xs" h={32} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} leftSection={refreshing ? <InlineLoading size={14} /> : <IconRefresh size={14} stroke={1.5} aria-hidden="true" />} disabled={loading || busy} onClick={() => { setRefreshing(true); void run(refresh, '已刷新').finally(() => setRefreshing(false)); }}>刷新</Button>
                            <div className="ms-auto flex items-center gap-2">
                                <Button type="secondary" size="xs" h={32} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} leftSection={<IconFolderPlus size={14} stroke={1.5} aria-hidden="true" />} disabled={busy || loading || !context.spaceId} onClick={() => setFolderDialog({})}><span className={busy || loading || !context.spaceId ? undefined : 'text-[var(--color-text-text-primary)]'}>新建文件夹</span></Button>
                            </div>
                        </div>
                    </div>
                    {!context.spaceId ? <Alert type="info" title="请先选择空间">选择空间后查看和管理视图。</Alert> : null}
                    {error && rows.length > 0 ? <Alert type="error" title="刷新失败，已保留当前列表"><Button type="text" size="xs" onClick={() => void run(refresh)}>重试</Button></Alert> : null}
                    <div className="min-h-0 min-w-0 flex-1 overflow-hidden">
                        <ViewManagementTable key={queryScope} rows={loading || (error && !list.data) ? [] : rows} catalog={catalog} collapsed={collapsed} moving={moving} forceExpand={Boolean(keyword.trim())} loading={loading} busy={busy}
                            error={error instanceof Error ? error.message : undefined} onRetry={() => void run(refresh)} onCreate={tab === 'favorites' || !canCreateHere || !onCreate ? undefined : () => onCreate(undefined, scope)} onOpen={onViewOpen}
                            emptyLabel={keyword.trim() ? '暂无匹配的视图' : tab === 'favorites' ? '暂无收藏，点击视图或文件夹的星标即可收藏' : tab === 'created' ? '暂无我创建的视图' : '暂无视图'}
                            onCreateView={onCreate ? folderId => onCreate(folderId, 'personal') : undefined}
                            onCreateRoot={scope === 'personal' || catalog.canCreateRoot ? () => setFolderDialog({}) : undefined}
                            onToggle={toggleFolder}
                            onFavorite={toggleFavorite} onEdit={(view) => { setEditConfig(view.config); setEditSourceSpaces(view.management?.sourceSpaceIds ?? (view.management?.sourceSpaceId ? [view.management.sourceSpaceId] : view.spaceIds)); setEditTarget(view); }} onCopy={setCopyTarget} onDelete={setDeleteTarget} onCreateFolder={(parentId) => setFolderDialog({ parentId })}
                            onEditFolder={(folder) => setFolderDialog({ folder })}
                            />
                    </div>
                    <div className={`flex ${styles.pagination}`}>
                        <span className="text-[12px] text-[var(--color-text-text-secondary)]">{searching || folderCount === 0 ? `共 ${visible.length} 个视图` : `共 ${folderCount} 个文件夹 · ${visible.length} 个视图`}</span>
                        <Pagination total={paginationTotal} current={page} pageSize={pageSize} onChange={onChange} showSizeChanger pageSizeUnit={searching || folderCount === 0 ? '个视图' : rootViewCount > 0 ? '项' : '个文件夹'} pageSizeOptions={[20, 50, 100]} disabled={loading} />
                    </div>
                </section>
            </div>
        </div>
        {folderDialog ? <ViewFolderDialog key={folderDialog.folder?.id ?? folderDialog.parentId ?? 'new'} catalog={catalog} scope={scope} folder={folderDialog.folder} parent={folders.find((f) => f.id === folderDialog.parentId)} submitting={busy} onClose={() => { if (!busy) setFolderDialog(undefined); }} onCreate={(businessId, name, parentId, grants) => void run(async () => {
            const folder = folderDialog.folder ? await updateViewFolder(folderDialog.folder.id, { businessId, name, parentId: parentId ?? '', ...(folderDialog.folder.parentId ? {} : { readUserIds: grants?.readUserIds, writeUserIds: grants?.writeUserIds }) }) : await createViewFolder({ spaceId: context.spaceId!, businessId, name, parentId: parentId ?? '', ...grants });
            if (!folderDialog.folder) { setTabSelection({ key: tabKey, value: 'all' }); if (tabKey) savePageTabPreference(tabKey, 'all', TAB_VALUES); setKeyword(''); }
            setCollapsed((current) => { const next = new Set(current); next.delete(folder.parentId); return next; });
            setFolderDialog(undefined); await invalidate();
        }, folderDialog.folder ? '文件夹信息已保存' : '文件夹已创建')} /> : null}
        {editTarget ? <SaveEntityViewModal canCreateSpaceView={catalog.canCreateSpaceView === true} open title="编辑视图信息" presentation="management-modal" dataConfiguration={<ViewCreationConfigEditor entity={editTarget.entity} spaceIds={editSourceSpaces} spaceId={editManagement?.sourceSpaceId || editTarget.spaceId || context.spaceId || ''} value={editConfig} onChange={setEditConfig} />} creatorName={editTarget.ownerName} managementMode requiredSpaceId={editTarget.spaceId} editing submitText="保存" initialManagement={editManagement} folderOptions={viewFolderOptions(catalog.folders)} initialName={editTarget.name} initialVisibility={editTarget.visibility} initialCollaborators={editCollaborators} initialNavScope={editTarget.nav?.scope} initialSpaceIds={editSpaces}
            entity={editTarget.entity} entityOptions={ENTITY_OPTIONS.filter((o) => o.value !== 'all') as Array<{ label: string; value: EntityView['entity'] }>} entityDisabled showSpaceSelector sourceOptionsLoading={spacesQuery.isFetching} sourceOptionsError={spacesQuery.isError} spaceOptions={spacesQuery.data?.list.map((s) => ({ value: s.id, label: s.name })) ?? []}
            onSourceSpacesChange={setEditSourceSpaces} submitting={busy} searchCollaborators={searchQueryViewCollaborators} onCancel={() => { if (!busy) setEditTarget(undefined); }} onSubmit={saveEdit} /> : null}
        {copyTarget && <Modal opened title="创建副本" type="xs" classNames={COMPACT_DIALOG_CLASS_NAMES}
            onClose={() => { if (!busy) setCopyTarget(undefined); }} closeOnEscape={!busy} closeOnClickOutside={!busy}>
            <p className="m-0 break-words text-[13px]">为「{copyTarget.name}」创建一个副本？</p>
            <Modal.Footer className={COMPACT_DIALOG_FOOTER_CLASS_NAME}>
                <Button type="secondary" h={32} radius={99} disabled={busy} onClick={() => setCopyTarget(undefined)}>取消</Button>
                <Button type="primary" h={32} radius={99} loading={busy} disabled={busy} onClick={copy}>确认创建</Button>
            </Modal.Footer>
        </Modal>}
        <DangerConfirmDialog compact open={Boolean(deleteTarget)} onOpenChange={(open) => { if (!open && !busy) setDeleteTarget(undefined); }} title="确认删除" description={deleteDescription} loading={busy} onConfirm={remove} />
    </div>;
}
