import { appMessage } from '@/utils/appMessage';
import { ViewCreationConfigEditor } from '@/components/advanced-entity/ViewCreationConfigEditor';
/**
 * @file src/views/project-space/ViewManagementPage.tsx
 * @module query-views
 * @description 视图管理路由与新建流程。
 * @owner beckham-be, totoro-wbe
 */
import { defaultViewSettings } from '@/api/queryViewManagementDefaults';
import { useViewCatalog } from '@/components/advanced-entity/useViewManagementData';
import { viewFolderOptions } from '@/components/advanced-entity/viewManagementTree';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Outlet, useMatch, useNavigate, useSearchParams } from 'react-router-dom';
import { SaveEntityViewModal } from '@/components/advanced-entity/SaveEntityViewModal';
import { EntityViewManagementPage } from '@/components/advanced-entity/EntityViewManagementPage';
import type {
    EntityKind,
    EntityView,
    EntityViewContext,
    EntityViewConfig,
    EntityViewPayload,
    SelectOption,
} from '@/components/advanced-entity/advancedEntityTypes';
import {
    parseEntityViewEntityFilter,
    type EntityViewEntityFilter,
} from '@/components/advanced-entity/entityViewManagementModel';
import {
    buildNewQueryViewConfig,
    frontendEntityToQueryEntity,
} from '@/components/advanced-entity/queryViewPageModel';
import { fetchQueryPlatformSchema } from '@/api/queryPlatformApi';
import { fetchSpaces } from '@/api/spaceApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { wasErrorToastShown } from '@/utils/errorToast';
import { readPageTabPreference, savePageTabPreference } from '@/utils/pageTabPreference';
import {
    createAllQueryEntityViewStore,
    searchQueryViewCollaborators,
} from './requirementManagementQueryAdapter';

const allEntityViewStore = createAllQueryEntityViewStore();
const VIEW_MANAGEMENT_ENTITY_PREFERENCE_KEY = 'view-management:entity';
const VIEW_MANAGEMENT_ENTITY_VALUES = ['all', 'projects', 'requirements', 'bugs', 'tasks'] as const;

function useViewSpacesQuery(enabled: boolean) {
    return useQuery({
        queryKey: ['view-management', 'spaces'],
        queryFn: () => fetchSpaces({ status: 'ACTIVE', pageSize: 1000 }),
        enabled,
        staleTime: 5 * 60_000,
    });
}

function toSpaceOptions(list: Array<{ id: string; name: string }>): SelectOption[] {
    return list.map((space) => ({ value: space.id, label: space.name }));
}

const ENTITY_OPTIONS: Array<{ label: string; value: EntityKind }> = [
    { label: '项目', value: 'projects' },
    { label: 'Bug', value: 'bugs' },
    { label: '需求', value: 'requirements' },
    { label: '任务', value: 'tasks' },
];

function buildViewManagementSearchParams(
    current: URLSearchParams,
    entityFilter: EntityViewEntityFilter,
): URLSearchParams {
    const next = new URLSearchParams(current);
    if (entityFilter === 'all') {
        next.delete('entity');
    } else {
        next.set('entity', entityFilter);
    }
    return next;
}

export function ViewManagementPage() {
    const navigate = useNavigate();
    const [searchParams, setSearchParams] = useSearchParams();
    const isCreateOpen = Boolean(useMatch('/project-space/view-management/new'));
    const currentUser = useCurrentUserStore((state) => state.user);
    const currentSpaceId = searchParams.get('spaceId') ?? '';
    const requestedFolderId = searchParams.get('folderId') ?? '';
    const requestedOwnership: 'space' | 'personal' = searchParams.get('ownership') === 'space' ? 'space' : 'personal';
    const initialManagement = useMemo(() => ({ ...defaultViewSettings(), ownership: requestedOwnership, folderId: requestedFolderId, sourceSpaceId: currentSpaceId }), [requestedFolderId, currentSpaceId, requestedOwnership]);
    const initialSpaceIds = useMemo(() => currentSpaceId ? [currentSpaceId] : [], [currentSpaceId]);
    const requestedEntityFilter = searchParams.get('entity');
    const entityFilter = requestedEntityFilter
        ? parseEntityViewEntityFilter(requestedEntityFilter)
        : readPageTabPreference<EntityViewEntityFilter>(
            VIEW_MANAGEMENT_ENTITY_PREFERENCE_KEY,
            VIEW_MANAGEMENT_ENTITY_VALUES,
        ) ?? 'all';
    const [listRefreshToken, setListRefreshToken] = useState(0);
    const [createEntity, setCreateEntity] = useState<EntityKind>();
    const [createSourceSpace, setCreateSourceSpace] = useState<string[]>([currentSpaceId]);
    const [createConfig, setCreateConfig] = useState<EntityViewConfig>();
    const [submitting, setSubmitting] = useState(false);
    const spacesQuery = useViewSpacesQuery(isCreateOpen);
    const spaceOptions = useMemo(
        () => toSpaceOptions(spacesQuery.data?.list ?? []),
        [spacesQuery.data?.list],
    );
    const context = useMemo<EntityViewContext>(() => ({
        spaceId: currentSpaceId,
        currentUserId: currentUser?.userId,
        currentUserName: currentUser?.username,
    }), [currentSpaceId, currentUser?.userId, currentUser?.username]);

    const catalogQuery = useViewCatalog(context);

    useEffect(() => {
        savePageTabPreference(VIEW_MANAGEMENT_ENTITY_PREFERENCE_KEY, entityFilter);
    }, [entityFilter]);

    useEffect(() => {
        if (isCreateOpen) {
            setCreateEntity(undefined);
            setCreateConfig(undefined);
            setCreateSourceSpace([currentSpaceId]);
        }
    }, [isCreateOpen, searchParams]);

    const handleEntityFilterChange = useCallback((nextEntityFilter: EntityViewEntityFilter) => {
        savePageTabPreference(VIEW_MANAGEMENT_ENTITY_PREFERENCE_KEY, nextEntityFilter);
        setSearchParams(
            (current) => buildViewManagementSearchParams(current, nextEntityFilter),
            { replace: true },
        );
    }, [setSearchParams]);

    const navigateToList = useCallback(() => {
        const nextSearchParams = buildViewManagementSearchParams(searchParams, entityFilter);
        nextSearchParams.delete('folderId');
        navigate({
            pathname: '/project-space/view-management',
            search: nextSearchParams.size > 0 ? `?${nextSearchParams.toString()}` : '',
        }, { replace: true });
    }, [entityFilter, navigate, searchParams]);

    const handleCreateClose = useCallback(() => {
        navigateToList();
        setListRefreshToken((current) => current + 1);
    }, [navigateToList]);

    const handleViewOpen = useCallback((view: EntityView) => {
        const nextSearchParams = buildViewManagementSearchParams(searchParams, entityFilter);
        navigate({
            pathname: `/project-space/view-management/${view.id}`,
            search: nextSearchParams.size > 0 ? `?${nextSearchParams.toString()}` : '',
        });
    }, [currentSpaceId, entityFilter, navigate, searchParams]);

    const handleCreateOpen = useCallback((folderId?: string, ownership?: 'space' | 'personal') => {
        const nextSearchParams = buildViewManagementSearchParams(searchParams, entityFilter);
        nextSearchParams.set('ownership', ownership ?? 'personal');
        if (folderId) nextSearchParams.set('folderId', folderId);
        else nextSearchParams.delete('folderId');
        navigate({
            pathname: '/project-space/view-management/new',
            search: nextSearchParams.size > 0 ? `?${nextSearchParams.toString()}` : '',
        });
    }, [entityFilter, navigate, searchParams]);

    const handleCreateSubmit = useCallback(async (
        payload: Pick<EntityViewPayload, 'name' | 'visibility' | 'collaborators' | 'nav' | 'spaceIds' | 'management'>,
    ) => {
        if (submitting || !createEntity) return;
        const targetSpaceIds = payload.spaceIds?.filter(Boolean);
        if (!targetSpaceIds || targetSpaceIds.length === 0) return;
        setSubmitting(true);
        try {
            const schema = await fetchQueryPlatformSchema(frontendEntityToQueryEntity(createEntity), true);
            const created = await allEntityViewStore.create({
                management: payload.management ? { ...payload.management, color: (createConfig?.colorBy ?? payload.management.color) as typeof payload.management.color } : undefined,
                entity: createEntity,
                spaceIds: targetSpaceIds,
                name: payload.name,
                visibility: payload.visibility,
                collaborators: payload.collaborators,
                nav: payload.nav,
                config: createConfig ?? buildNewQueryViewConfig(schema),
            }, context);
            appMessage.success('视图已创建');
            const next = new URLSearchParams({ spaceId: targetSpaceIds[0] });
            navigate(`/project-space/view-management/${created.id}?${next.toString()}`, { replace: true });
        } catch (error) {
            if (!wasErrorToastShown(error)) {
                appMessage.error(error instanceof Error ? error.message : '视图创建失败');
            }
        } finally {
            setSubmitting(false);
        }
    }, [context, createEntity, createConfig, navigate, submitting]);

    return (
        <>
            <EntityViewManagementPage
                viewStore={allEntityViewStore}
                context={context}
                entityFilter={entityFilter}
                listRefreshToken={listRefreshToken}
                onEntityFilterChange={handleEntityFilterChange}
                onViewOpen={handleViewOpen}
                onCreate={handleCreateOpen}
            />
            {isCreateOpen ? (
                <SaveEntityViewModal
                    canCreateSpaceView={catalogQuery.data?.canCreateSpaceView === true}
                    open
                    title="新建视图"
                    presentation="management-modal"
                    managementMode
                    initialManagement={initialManagement}
                    dataConfiguration={<ViewCreationConfigEditor key={`${createSourceSpace}:${createEntity}`} entity={createEntity} spaceId={currentSpaceId} spaceIds={createSourceSpace} value={createConfig} onChange={setCreateConfig} />}
                    requiredSpaceId={currentSpaceId}
                    folderOptions={viewFolderOptions(catalogQuery.data?.folders ?? [])}
                    submitText="确定"
                    entity={createEntity}
                    entityOptions={ENTITY_OPTIONS}
                    submitting={submitting}
                    showSpaceSelector
                    sourceOptionsLoading={spacesQuery.isFetching}
                    spaceOptions={spaceOptions}
                    initialSpaceIds={initialSpaceIds}
                    searchCollaborators={searchQueryViewCollaborators}
                    onSourceSpacesChange={setCreateSourceSpace}
                    onEntityChange={(entity) => { setCreateEntity(entity); setCreateConfig(undefined); }}
                    onCancel={handleCreateClose}
                    onSubmit={(payload) => void handleCreateSubmit(payload)}
                />
            ) : null}
            <Outlet />
        </>
    );
}
