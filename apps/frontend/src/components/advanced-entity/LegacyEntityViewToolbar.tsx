import { withProjectFilterPresentation } from '@/views/project-space/project-manage/projectFilterPresentation';
import { useListOperationFeedback } from './useListOperationFeedback';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { Alert as GateAlert, Button as GateButton, showNotification } from '@gate/gate-ui';
import { AppliedFilterSummary } from './AppliedFilterSummary';
import { AdvancedFilterPopover } from './AdvancedFilterPopover';
import { EntityDraftSortPopover } from './EntityDraftSortPopover';
import { EntityDraftColumnConfigPopover } from './EntityDraftColumnConfigPopover';
import { normalizeEntityViewConfig } from './advancedEntityModel';
import { EntityDraftGroupPopover } from './EntityDraftGroupPopover';
import { EntityViewTabs } from './EntityViewTabs';
import { SaveManagedEntityViewModal } from './SaveManagedEntityViewModal';
import { ManagementSaveViewIcon } from './ManagementToolbarIcons';
import { EntityViewToolbarSkeleton } from '@/ui/ManagementSkeleton';
import {
    MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME,
    MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME,
} from './managementListStyles';
import {
    applyEntityViewConfigPatch,
    canShowEntityViewSaveAction,
    countFilterConditions,
    normalizeEntityFilter,
    omitEntityViewKeyword,
} from './advancedEntityModel';
import {
    applyEntityListPreferences,
    loadEntityListPreferences,
    saveEntityListPreferences,
    type EntityListPreferenceContext,
    type EntityListPreferencePatch,
} from './entityListPreferenceStorage';
import {
    buildCapabilityDrivenSystemViews,
    mapQuerySchemaToColumns,
    type QueryViewSchemaColumn,
} from './queryViewPageModel';
import type {
    EntityColumnVisibilityMigration,
    EntityFieldDef,
    EntityKind,
    EntityView,
    EntityViewConfig,
    EntityViewContext,
    FilterGroup,
} from './advancedEntityTypes';
import {
    loadQueryEntityMetadata,
    resolveQueryUsers,
    searchQueryUsers,
} from '@/views/project-space/requirementManagementQueryAdapter';
import { wasErrorToastShown } from '@/utils/errorToast';
import { readPageTabPreference, savePageTabPreference } from '@/utils/pageTabPreference';

export type LegacyEntityViewState = {
    view: EntityView;
    config: EntityViewConfig;
    fields: EntityFieldDef[];
    columns: QueryViewSchemaColumn[];
    isAdvanced: boolean;
};

type LegacyEntityViewToolbarProps = {
    queryFeedback?: { pending: boolean; failed: boolean; total?: number; onRetry: () => void };
    showFilterSummary?: boolean;
    queryEntity: string;
    frontendEntity: EntityKind;
    systemViews: EntityView[];
    systemViewsMode?: 'capability' | 'configured';
    defaultViewId: string;
    context: EntityViewContext;
    persistTemporaryFilters?: boolean;
    allowSaveView?: boolean;
    allowGrouping?: boolean;
    allowColumnConfig?: boolean;
    requiredColumnKeys?: string[];
    columnVisibilityMigration?: EntityColumnVisibilityMigration;
    saveConfigPatch?: Partial<EntityViewConfig>;
    leadingActions?: ReactNode;
    trailingActions?: ReactNode;
    primaryAction?: ReactNode;
    variant?: 'legacy' | 'renewal';
    density?: 'default' | 'compact';
    showPendingIndicator?: boolean;
    onChange: (state: LegacyEntityViewState) => void;
    onRequestedViewLoadingChange?: (loading: boolean) => void;
    onRequestedViewErrorChange?: (failed: boolean) => void;
};

const EMPTY_FIELDS: EntityFieldDef[] = [];

export function LegacyEntityViewToolbar({
    queryFeedback,
    showFilterSummary = true,
    queryEntity,
    frontendEntity,
    systemViews,
    systemViewsMode = 'capability',
    defaultViewId,
    context,
    persistTemporaryFilters = false,
    allowSaveView = true,
    allowGrouping = true,
    allowColumnConfig = false,
    requiredColumnKeys = [],
    columnVisibilityMigration,
    saveConfigPatch,
    leadingActions,
    trailingActions,
    primaryAction,
    variant = 'legacy',
    density = 'default',
    showPendingIndicator = true,
    onChange,
    onRequestedViewLoadingChange,
    onRequestedViewErrorChange,
}: LegacyEntityViewToolbarProps) {
    const SortPopover = EntityDraftSortPopover;
    const GroupPopover = EntityDraftGroupPopover;

    const navigate = useNavigate();
    const location = useLocation();
    const isRenewal = variant === 'renewal';
    const isCompact = isRenewal && density === 'compact';
    const requestedViewId = useMemo(
        () => new URLSearchParams(location.search).get('viewId'),
        [location.search],
    );
    const tabPreferenceKey = `entity-view:${frontendEntity}`;
    const metadataQuery = useQuery({
        queryKey: ['query-platform', 'schema', 'schema-alias-contract-v2', queryEntity, context.spaceId],
        queryFn: async () => withProjectFilterPresentation(queryEntity, await loadQueryEntityMetadata(queryEntity, context.spaceId)),
        staleTime: 5 * 60_000,
        refetchOnMount: 'always',
    });
    const fields = metadataQuery.data?.fields ?? EMPTY_FIELDS;
    const metadataUnavailable = metadataQuery.isError && !metadataQuery.data;
    const columns = useMemo(
        () => metadataQuery.data ? mapQuerySchemaToColumns(metadataQuery.data.schema) : [],
        [metadataQuery.data],
    );
    const fixedViews = useMemo(
        () => systemViewsMode === 'configured'
            ? systemViews.map((view) => ({ ...view, isSystem: true, editable: false, deletable: false, enableWrite: false }))
            : buildCapabilityDrivenSystemViews(systemViews, fields, metadataQuery.data?.schema),
        [fields, metadataQuery.data?.schema, systemViews, systemViewsMode],
    );
    const [activeViewId, setActiveViewId] = useState(() => {
        if (requestedViewId && systemViews.some((view) => view.id === requestedViewId)) {
            return requestedViewId;
        }
        const rememberedViewId = readPageTabPreference(tabPreferenceKey);
        return rememberedViewId && systemViews.some((view) => view.id === rememberedViewId)
            ? rememberedViewId
            : defaultViewId;
    });
    const activeView = fixedViews.find((view) => view.id === activeViewId) ?? fixedViews[0];
    const operation = useListOperationFeedback(queryFeedback?.pending ?? false, `${context.spaceId}:${activeView?.id}`);
    const feedbackFor = (source: string) => ({
        pending: Boolean(queryFeedback?.pending && operation.owns(source)),
        failed: Boolean(queryFeedback?.failed && operation.matches(source)),
        total: queryFeedback?.total,
        onRetry: () => { operation.begin(source); queryFeedback?.onRetry(); },
    });
    const [draftConfig, setDraftConfig] = useState<EntityViewConfig>(
        omitEntityViewKeyword(activeView?.config ?? {}),
    );
    const [configViewId, setConfigViewId] = useState('');
    const filterTriggerRef = useRef<HTMLButtonElement>(null);
    const [filterEditTarget, setFilterEditTarget] = useState<{ path: number[]; trigger: HTMLButtonElement }>();
    const [filterOpen, setFilterOpen] = useState(false);
    const [sortOpen, setSortOpen] = useState(false);
    const [groupOpen, setGroupOpen] = useState(false);
    const [columnsOpen, setColumnsOpen] = useState(false);
    const [filterDraft, setFilterDraft] = useState<FilterGroup | undefined>();
    const [saveAsOpen, setSaveAsOpen] = useState(false);
    const sortableFields = fields.filter((field) => field.sortable);
    const groupableFields = fields.filter((field) => field.groupable);
    const buildListPreferenceContext = (viewId: string): EntityListPreferenceContext => ({
        entity: frontendEntity,
        spaceId: context.spaceId,
        currentUserId: context.currentUserId,
        viewId,
    });

    useEffect(() => {
        onRequestedViewLoadingChange?.(metadataQuery.isPending);
    }, [metadataQuery.isPending, onRequestedViewLoadingChange]);

    useEffect(() => {
        onRequestedViewErrorChange?.(metadataUnavailable);
    }, [metadataUnavailable, onRequestedViewErrorChange]);

    useEffect(() => {
        if (!metadataQuery.isError || wasErrorToastShown(metadataQuery.error)) return;
        showNotification({
            type: 'error',
            message: metadataQuery.error instanceof Error
                ? metadataQuery.error.message
                : '筛选 Schema 加载失败',
        });
    }, [metadataQuery.error, metadataQuery.isError]);

    useEffect(() => {
        if (!metadataQuery.data) return;
        if (requestedViewId && fixedViews.some((view) => view.id === requestedViewId)) {
            setActiveViewId(requestedViewId);
            savePageTabPreference(tabPreferenceKey, requestedViewId);
            return;
        }
        if (!requestedViewId) {
            const rememberedViewId = readPageTabPreference(tabPreferenceKey);
            if (!rememberedViewId || !fixedViews.some((view) => view.id === rememberedViewId)) return;
            setActiveViewId(rememberedViewId);
            const next = new URLSearchParams(location.search);
            next.set('viewId', rememberedViewId);
            navigate({ pathname: location.pathname, search: `?${next.toString()}` }, {
                replace: true,
                state: location.state,
            });
            return;
        }
        const nextSearchParams = new URLSearchParams();
        if (context.spaceId) nextSearchParams.set('spaceId', context.spaceId);
        navigate({
            pathname: `/project-space/view-management/${requestedViewId}`,
            search: nextSearchParams.size > 0 ? `?${nextSearchParams.toString()}` : '',
        }, { replace: true });
    }, [context.spaceId, fixedViews, location.pathname, location.search, location.state, metadataQuery.data, navigate, requestedViewId, tabPreferenceKey]);

    useEffect(() => {
        if (!activeView || !metadataQuery.data) return;
        const savedConfig = omitEntityViewKeyword(activeView.config ?? {});
        let preferences = persistTemporaryFilters
            ? loadEntityListPreferences(buildListPreferenceContext(activeView.id), { fields, columns })
            : undefined;
        // 仅迁移已有列偏好；首次访问仍使用页面默认列，不能被 Schema 全量列替代。
        if (allowColumnConfig && preferences?.columns && columnVisibilityMigration) {
            preferences = loadEntityListPreferences(buildListPreferenceContext(activeView.id), { fields, columns, columnVisibilityMigration });
        }
        const toolbarPreferences: EntityListPreferencePatch = {};
        if (preferences && 'filter' in preferences) toolbarPreferences.filter = preferences.filter;
        if (preferences && 'sort' in preferences) toolbarPreferences.sort = preferences.sort;
        if (preferences && 'groupBy' in preferences) toolbarPreferences.groupBy = preferences.groupBy;
        if (allowColumnConfig && preferences && 'columns' in preferences) toolbarPreferences.columns = preferences.columns;
        const nextConfig = applyEntityListPreferences(savedConfig, toolbarPreferences);
        if (!allowGrouping) delete nextConfig.groupBy;
        setDraftConfig(nextConfig);
        setFilterDraft(nextConfig.filter);
        setConfigViewId(activeView.id);
    }, [
        activeView?.id,
        columns,
        context.currentUserId,
        context.spaceId,
        fields,
        metadataQuery.data,
        persistTemporaryFilters,
        allowGrouping,
        allowColumnConfig,
        columnVisibilityMigration,
    ]);

    useEffect(() => {
        if (!activeView || configViewId !== activeView.id || !metadataQuery.data) return;
        onChange({
            view: activeView,
            config: draftConfig,
            fields,
            columns,
            isAdvanced: countFilterConditions(draftConfig.filter) > 0
                || Boolean(draftConfig.sort?.length),
        });
    }, [activeView, columns, configViewId, draftConfig, fields, metadataQuery.data, onChange]);

    const selectView = (viewId: string) => {
        operation.reset();
        setColumnsOpen(false);
        setActiveViewId(viewId);
        savePageTabPreference(tabPreferenceKey, viewId);
        const next = new URLSearchParams(location.search);
        next.set('viewId', viewId);
        next.delete('page');
        navigate({ pathname: location.pathname, search: `?${next.toString()}` }, {
            replace: true,
            state: location.state,
        });
    };

    const handleClearAllFilters = () => {
        setFilterDraft(undefined);
    };
    const handleFilterDraftChange = (nextFilter: FilterGroup) => {
        setFilterDraft(nextFilter);
    };
    const handleCancelFilters = () => {
        setFilterDraft(draftConfig.filter);
        setFilterOpen(false);
    };
    const handleApplyFilters = () => {
        const filter = normalizeEntityFilter(filterDraft);
        if (JSON.stringify(filter ?? null) !== JSON.stringify(draftConfig.filter ?? null)) operation.begin('filter');
        if (persistTemporaryFilters && activeView) {
            saveEntityListPreferences(buildListPreferenceContext(activeView.id), { filter: filter ?? null });
        }
        setDraftConfig((current) => ({
            ...current,
            filter,
        }));
        if (!showFilterSummary) setFilterOpen(false);
    };

    if (metadataUnavailable) {
        return (
            <GateAlert type="error" title="查询配置加载失败" rightSection={(
                <GateButton type="secondary" size="xs" loading={metadataQuery.isFetching}
                    disabled={metadataQuery.isFetching} onClick={() => void metadataQuery.refetch()}>
                    重试
                </GateButton>
            )}>
                {metadataQuery.error instanceof Error ? metadataQuery.error.message : '请稍后重试'}
            </GateAlert>
        );
    }

    if (metadataQuery.isPending && showPendingIndicator) {
        // 视图元数据未就绪时用与工具栏同高的骨架，不再盖一层转圈。
        return <EntityViewToolbarSkeleton />;
    }

    return (
        <div className={isRenewal
            ? 'shrink-0 [&>.applied-filter-summary]:mt-3'
            : 'shrink-0 border-y border-[var(--app-border)] bg-[var(--app-surface)]'}>
            <div className={isRenewal ? `flex items-center justify-between ${isCompact ? 'gap-4' : 'gap-6'}` : undefined}>
                <EntityViewTabs
                    views={fixedViews}
                    activeViewId={activeView?.id}
                    onChange={selectView}
                    variant={variant}
                    density={density}
                    className={isRenewal ? 'min-w-0 flex-1' : 'px-2 py-2'}
                />
                {isRenewal ? primaryAction : null}
            </div>
            <div className={isRenewal
                ? `${isCompact ? MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME : 'mt-4 flex flex-wrap items-center gap-1'} [&_.ant-btn]:!rounded-full [&_.ant-btn]:!border-0 [&_.ant-btn]:!bg-transparent [&_.ant-btn]:!font-normal [&_.ant-btn]:!text-[var(--color-text-text-secondary,var(--app-text-secondary))] [&_.ant-btn:enabled:hover]:!bg-[var(--gui-button-secondary-bg)] [&_.ant-btn:enabled:hover]:!text-[var(--color-text-text-primary,var(--app-text))] [&_.ant-btn]:!shadow-none ${isCompact ? '[&_.ant-btn]:!h-8 [&_.ant-btn]:!px-2 [&_.ant-btn]:!text-[13px]' : '[&_.ant-btn]:!h-10 [&_.ant-btn]:!px-2 [&_.ant-btn]:!text-[14px]'}`
                : 'flex flex-wrap items-center gap-2 border-t border-[var(--app-border)] px-3 py-2'}>
                {leadingActions}
                <AdvancedFilterPopover
                    triggerRef={filterTriggerRef}
                    editTarget={filterEditTarget}
                    queryFeedback={showFilterSummary && queryFeedback ? { ...feedbackFor('filter'), visible: Boolean(draftConfig.filter), unitLabel: '条记录' } : undefined}
                    open={filterOpen}
                    appliedValue={draftConfig.filter}
                    onOpenChange={(open) => {
                        setFilterOpen(open);
                        setFilterEditTarget(undefined);
                        if (open) {
                            setColumnsOpen(false); setSaveAsOpen(false);
                            setSortOpen(false);
                            setGroupOpen(false);
                            setFilterDraft(draftConfig.filter);
                        } else {
                            setFilterDraft(draftConfig.filter);
                        }
                    }}
                    disabled={fields.length === 0}
                    fields={fields}
                    value={filterDraft}
                    onChange={handleFilterDraftChange}
                    onClear={handleClearAllFilters}
                    onCancel={handleCancelFilters}
                    onApply={handleApplyFilters}
                    searchUserOptions={searchQueryUsers}
                    resolveUserOptions={resolveQueryUsers}
                    loadFieldOptions={metadataQuery.data?.loadFieldOptions}
                />
                {sortableFields.length > 0 ? (
                    <SortPopover key={`sort:${context.spaceId}:${activeView?.id}`}
                        defaultValue={activeView?.config.sort ?? []}
                        queryFeedback={feedbackFor('sort')}
                        open={sortOpen}
                        fields={sortableFields}
                        value={draftConfig.sort}
                        onChange={(sort) => {
                            operation.begin('sort');
                            if (persistTemporaryFilters && activeView) {
                                saveEntityListPreferences(buildListPreferenceContext(activeView.id), {
                                    sort: sort.length > 0 ? sort : null,
                                });
                            }
                            setDraftConfig((current) => ({ ...current, sort }));
                        }}
                        onOpenChange={(open) => {
                            setSortOpen(open);
                            if (open) {
                                setColumnsOpen(false); setSaveAsOpen(false);
                                setFilterOpen(false);
                                setGroupOpen(false);
                            }
                        }}
                    />
                ) : null}
                {allowGrouping && groupableFields.length > 0 ? (
                    <GroupPopover key={`group:${context.spaceId}:${activeView?.id}`}
                        queryFeedback={feedbackFor('group')}
                        open={groupOpen}
                        onOpenChange={(open) => {
                            setGroupOpen(open);
                            if (open) {
                                setColumnsOpen(false); setSaveAsOpen(false);
                                setFilterOpen(false);
                                setSortOpen(false);
                            }
                        }}
                        fields={groupableFields}
                        value={draftConfig.groupBy ?? []}
                        onChange={(groupBy) => {
                            operation.begin('group');
                            if (persistTemporaryFilters && activeView) {
                                saveEntityListPreferences(buildListPreferenceContext(activeView.id), {
                                    groupBy: groupBy.length > 0 ? groupBy : null,
                                });
                            }
                            setDraftConfig((current) => ({
                                ...current,
                                groupBy: groupBy.length > 0 ? groupBy : undefined,
                            }));
                        }}
                    />
                ) : null}
                {allowSaveView && canShowEntityViewSaveAction(activeView) ? (
                    <SaveManagedEntityViewModal key={activeView?.id} context={context} entity={frontendEntity}
                        initialConfig={applyEntityViewConfigPatch(draftConfig, saveConfigPatch)}
                        presentation="popover" open={saveAsOpen} onClose={() => setSaveAsOpen(false)}
                        onOpenChange={(open) => {
                            setSaveAsOpen(open);
                            if (open) { setColumnsOpen(false); setFilterOpen(false); setSortOpen(false); setGroupOpen(false); }
                        }}
                        trigger={<GateButton type="secondary" size="xs" h={32} px={12} radius={99}
                            leftSection={<ManagementSaveViewIcon />}
                            className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} advanced-filter-trigger`}>存为视图</GateButton>} />
                ) : null}
                <div className="ms-auto flex min-w-0 flex-wrap items-center gap-1">
                {allowColumnConfig && columns.length > 0 ? (
                    <EntityDraftColumnConfigPopover key={`${context.spaceId}:${activeView?.id}`} columns={columns} fields={fields}
                        value={normalizeEntityViewConfig(draftConfig, columns).columns!}
                        defaultValue={activeView?.config.columns} requiredKeys={requiredColumnKeys}
                        enablePinning={false} iconOnly open={columnsOpen} onOpenChange={(open) => {
                            setColumnsOpen(open);
                            if (open) { setSaveAsOpen(false); setFilterOpen(false); setSortOpen(false); setGroupOpen(false); }
                        }}
                        onChange={(nextColumns) => {
                            if (persistTemporaryFilters && activeView) {
                                saveEntityListPreferences(buildListPreferenceContext(activeView.id), { columns: nextColumns });
                            }
                            setDraftConfig(current => ({ ...current, columns: nextColumns }));
                        }} />
                ) : null}
                {trailingActions}
                </div>
                {!isRenewal ? (
                    <span className="ml-auto text-[11px] text-[var(--app-text-muted)]">
                        固定视图的筛选、排序和列设置仅在当前页面生效
                    </span>
                ) : null}
            </div>
            {showFilterSummary && <AppliedFilterSummary value={draftConfig.filter} fields={fields}
                onEdit={(path, trigger) => {
                    setFilterDraft(draftConfig.filter); setFilterEditTarget({ path, trigger });
                    setFilterOpen(true); setSortOpen(false); setGroupOpen(false);
                }}
                onClear={() => {
                    operation.begin('filter');
                    setFilterDraft(undefined);
                    setDraftConfig(current => ({ ...current, filter: undefined }));
                    if (persistTemporaryFilters && activeView) saveEntityListPreferences(buildListPreferenceContext(activeView.id), { filter: null });
                }} />}
        </div>
    );
}
