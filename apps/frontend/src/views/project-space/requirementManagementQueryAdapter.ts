import { mapRequirementMultiValues } from '@/components/advanced-entity/requirementMultiValueModel';
import { requirementTimeKind } from '@/components/advanced-entity/requirementListPresentation';
import { getFilterDraftError } from '@/components/advanced-entity/filterDraftValidation';
import { buildViewMemberPayload as mapCollaboratorIds } from '@/components/advanced-entity/viewMemberModel';
/**
 * @file src/views/project-space/requirementManagementQueryAdapter.ts
 * @module query-views
 * @description 视图管理共享类型与交互支持。
 * @owner Steve-Tools-FE, black-fe, rock, totoro-wbe
 */
import { copyQueryView } from '@/api/queryViewManagementApi';
import type {
    QueryPlatformField,
    QueryPlatformFilterNode,
    QueryPlatformGroupsRequest,
    QueryPlatformSchema,
    QueryPlatformSearchRequest,
    QueryPlatformSearchResponse,
    QueryViewDto,
    QueryViewPatchPayload,
    QueryViewWritePayload,
} from '@/api/queryPlatformApi';
import { fetchQueryViewsWithPins, pinQueryView, unpinQueryView } from '@/api/queryPlatformApi';
import { createRuntimeUuid } from '@/utils/runtimeUuid';
import type {
    EntityFieldDef,
    EntityKind,
    EntityGroupsRequest,
    EntityGroupsResponse,
    EntityQueryRequest,
    EntityQueryResponse,
    EntitySortRule,
    EntityView,
    EntityViewConfig,
    EntityViewContext,
    EntityViewPayload,
    EntityViewStore,
    FieldValueType,
    FieldOptionsLoader,
    FieldOptionsPage,
    FilterGroup,
    FilterOperator,
    SelectOption,
    ViewCollaborator,
} from '@/components/advanced-entity/advancedEntityTypes';
import {
    mapQueryViewColumnValues,
    readSafeJsonPath,
    normalizeRequirementNodeSchedules,
    type QueryViewSchemaColumn,
} from '@/components/advanced-entity/queryViewPageModel';
import { normalizeEntityGroupBy, omitEntityViewKeyword } from '@/components/advanced-entity/advancedEntityModel';
import {
    BACKEND_TO_FRONTEND_FILTER_OPERATOR,
    parseQueryPlatformFilter as parseQueryPlatformFilterValue,
    serializeQueryPlatformFilter as serializeQueryPlatformFilterValue,
    serializeQueryPlatformFilterNode,
} from '@/components/advanced-entity/queryPlatformFilterModel';
import type { Priority, RequirementMemberRole } from '@/types/requirementWorkflow';
import { getRequirementTableRoleUserNames } from '@/views/dashboard/requirementTableConfig';
import type {
    RequirementManagementRow,
    RequirementManagementStatus,
} from './requirementManagementTypes';

const QUERY_ENTITY = 'requirement';
const FRONTEND_ENTITY = 'requirements';

const FRONTEND_ENTITY_BY_QUERY_ENTITY: Partial<Record<string, EntityKind>> = {
    project: 'projects',
    requirement: 'requirements',
    bug: 'bugs',
    feedback: 'feedbacks',
    mission: 'tasks',
    independent_task: 'tasks',
};

const QUERY_ENTITY_BY_FRONTEND_ENTITY: Record<EntityKind, string> = {
    projects: 'project',
    requirements: 'requirement',
    bugs: 'bug',
    feedbacks: 'feedback',
    tasks: 'mission',
};

const STATUS_LABELS: Record<RequirementManagementStatus, string> = {
    in_progress: '进行中',
    completed: '已完成',
    terminated: '已终止',
    suspended: '挂起',
};

export type RequirementManagementMetadata = {
    schema: QueryPlatformSchema;
    fields: EntityFieldDef[];
    collaboratorOptions: SelectOption[];
    loadFieldOptions: FieldOptionsLoader;
};

export type QueryEntityMetadata = RequirementManagementMetadata;

type QueryUserDirectory = {
    options: SelectOption[];
    optionById: ReadonlyMap<string, SelectOption>;
};

type QueryAdapterDependencies = {
    fetchSchema: typeof import('@/api/queryPlatformApi')['fetchQueryPlatformSchema'];
    fetchOptions: typeof import('@/api/queryPlatformApi')['fetchQueryPlatformOptions'];
    fetchUsers: typeof import('@/api/requirementApi')['fetchUsersList'];
    search: typeof import('@/api/queryPlatformApi')['searchQueryPlatform'];
    groups: typeof import('@/api/queryPlatformApi')['queryGroupsPlatform'];
    fetchViews: typeof import('@/api/queryPlatformApi')['fetchQueryViews'];
    createView: typeof import('@/api/queryPlatformApi')['createQueryView'];
    patchView: typeof import('@/api/queryPlatformApi')['patchQueryView'];
    deleteView: typeof import('@/api/queryPlatformApi')['deleteQueryView'];
};

const defaultDependencies: QueryAdapterDependencies = {
    fetchSchema: async (...args) => (await import('@/api/queryPlatformApi')).fetchQueryPlatformSchema(...args),
    fetchOptions: async (...args) => (await import('@/api/queryPlatformApi')).fetchQueryPlatformOptions(...args),
    fetchUsers: async (...args) => (await import('@/api/requirementApi')).fetchUsersList(...args),
    search: async (...args) => (await import('@/api/queryPlatformApi')).searchQueryPlatform(...args),
    groups: async (...args) => (await import('@/api/queryPlatformApi')).queryGroupsPlatform(...args),
    fetchViews: async (...args) => (await import('@/api/queryPlatformApi')).fetchQueryViews(...args),
    createView: async (...args) => (await import('@/api/queryPlatformApi')).createQueryView(...args),
    patchView: async (...args) => (await import('@/api/queryPlatformApi')).patchQueryView(...args),
    deleteView: async (...args) => (await import('@/api/queryPlatformApi')).deleteQueryView(...args),
};

const USER_DIRECTORY_CACHE_TTL = 5 * 60_000;
const userDirectoryCache = new WeakMap<
    QueryAdapterDependencies['fetchUsers'],
    { expiresAt: number; promise: Promise<QueryUserDirectory> }
>();

function toQueryUserOption(user: { id: string; username?: string; userKey?: string; avatarUrl?: string }): SelectOption {
    const avatarUrl = user.avatarUrl?.trim();
    return {
        value: user.id,
        label: user.username || user.userKey || user.id,
        ...(avatarUrl ? { avatarUrl } : {}),
    };
}

function loadQueryUserDirectory(
    dependencies: Pick<QueryAdapterDependencies, 'fetchUsers'>,
): Promise<QueryUserDirectory> {
    const cached = userDirectoryCache.get(dependencies.fetchUsers);
    if (cached && cached.expiresAt > Date.now()) return cached.promise;

    const promise = dependencies.fetchUsers().then((users) => {
        const options = users.list.map(toQueryUserOption);
        return {
            options,
            optionById: new Map(options.map((option) => [option.value, option])),
        };
    }).catch((error) => {
        userDirectoryCache.delete(dependencies.fetchUsers);
        throw error;
    });

    userDirectoryCache.set(dependencies.fetchUsers, {
        expiresAt: Date.now() + USER_DIRECTORY_CACHE_TTL,
        promise,
    });
    return promise;
}

export async function loadRequirementManagementMetadata(
    spaceId?: string | string[] | null,
    dependencies: Pick<QueryAdapterDependencies, 'fetchSchema' | 'fetchOptions' | 'fetchUsers'> = defaultDependencies,
): Promise<RequirementManagementMetadata> {
    return loadQueryEntityMetadata(QUERY_ENTITY, spaceId, dependencies);
}

export async function searchQueryUsers(
    keyword: string,
    dependencies: Pick<QueryAdapterDependencies, 'fetchUsers'> = defaultDependencies,
): Promise<SelectOption[]> {
    const normalizedKeyword = keyword.trim();
    if (!normalizedKeyword) return [];
    const users = await dependencies.fetchUsers({
        status: 'ACTIVE',
        keyword: normalizedKeyword,
        page: 1,
        pageSize: 50,
    });
    return users.list.map(toQueryUserOption);
}

export async function searchQueryViewCollaborators(
    keyword: string,
    dependencies: Pick<QueryAdapterDependencies, 'fetchUsers'> = defaultDependencies,
): Promise<SelectOption[]> {
    if (!keyword.trim()) {
        return (await loadQueryUserDirectory(dependencies)).options;
    }
    return searchQueryUsers(keyword, dependencies);
}

export async function resolveQueryUsers(
    userIds: string[],
    dependencies: Pick<QueryAdapterDependencies, 'fetchUsers'> = defaultDependencies,
): Promise<SelectOption[]> {
    const selectedIds = new Set(userIds.map((id) => id.trim()).filter(Boolean));
    if (selectedIds.size === 0) return [];
    const directory = await loadQueryUserDirectory(dependencies);
    return [...selectedIds].flatMap((id) => {
        const option = directory.optionById.get(id);
        return option ? [option] : [];
    });
}

export async function loadQueryEntityMetadata(
    queryEntity: string,
    spaceId?: string | string[] | null,
    dependencies: Pick<QueryAdapterDependencies, 'fetchSchema' | 'fetchOptions' | 'fetchUsers'> = defaultDependencies,
    viewGrouping = false,
): Promise<QueryEntityMetadata> {
    const schema = await (viewGrouping ? dependencies.fetchSchema(queryEntity, true) : dependencies.fetchSchema(queryEntity));
    const schemaFields = schema.fieldGroups.flatMap((group) => group.fields ?? []);
    const schemaFieldByKey = new Map<string, QueryPlatformField>();
    for (const field of schemaFields) {
        schemaFieldByKey.set(field.key, field);
        for (const child of field.related?.fields ?? []) schemaFieldByKey.set(`${field.key}.${child.key}`, child);
    }
    const optionPromiseByField = new Map<string, Promise<FieldOptionsPage>>();
    function loadFieldOptions(fieldKey: string, keyword?: string): Promise<SelectOption[]>;
    function loadFieldOptions(fieldKey: string, keyword: string | undefined, page: number): Promise<FieldOptionsPage>;
    function loadFieldOptions(fieldKey: string, keyword?: string, page?: number): Promise<SelectOption[] | FieldOptionsPage> {
        const field = schemaFieldByKey.get(fieldKey);
        if (!field || (!field.valueProvider && field.dataType !== 'user')) {
            return Promise.resolve(page === undefined ? [] : { options: [], hasMore: false });
        }
        const normalizedKeyword = hasSearchPlaceholder(field.valueProvider?.endpoint)
            ? keyword?.trim() ?? ''
            : '';
        const pageNumber = page ?? 1;
        const cacheKey = `${fieldKey}\u0000${field.normalizationVersion ?? ''}\u0000${normalizedKeyword}\u0000${pageNumber}`;
        let promise = optionPromiseByField.get(cacheKey);
        if (!promise) {
            promise = Promise.all((Array.isArray(spaceId) ? spaceId : [spaceId]).map(id => fetchFieldOptions(field, id, normalizedKeyword, pageNumber, dependencies)))
                .then(pages => ({
                    options: [...new Map(pages.flatMap(item => item.options).map(option => [option.value, option])).values()],
                    hasMore: pages.some(item => item.hasMore),
                }))
                .catch((error) => {
                    optionPromiseByField.delete(cacheKey);
                    throw error;
                });
            optionPromiseByField.set(cacheKey, promise);
        }
        return page === undefined ? promise.then((result) => result.options).catch(() => []) : promise;
    }

    return {
        schema,
        fields: mapQuerySchemaToFields(schema),
        collaboratorOptions: [],
        loadFieldOptions,
    };
}

export function mapQuerySchemaToFields(
    schema: QueryPlatformSchema,
    optionsByField: ReadonlyMap<string, SelectOption[]> = new Map(),
): EntityFieldDef[] {
    // Historical schemas can declare a display column and a filter with the same key.
    // Match the backend field map: the last definition wins, without duplicate group options.
    const fields = new Map(schema.fieldGroups.flatMap((group) => group.fields ?? []).map((field) => [field.key, field]));
    return [...fields.values()]
        .map((field) => mapSchemaField(field, optionsByField.get(field.key)))
        .filter((field): field is EntityFieldDef => Boolean(field));
}

export function createRequirementViewStore(
    fields: EntityFieldDef[] = [],
    collaboratorOptions: SelectOption[] = [],
    dependencies: Pick<
        QueryAdapterDependencies,
        'fetchViews' | 'createView' | 'patchView' | 'deleteView'
    > = defaultDependencies,
): EntityViewStore {
    return createQueryEntityViewStore(
        QUERY_ENTITY,
        FRONTEND_ENTITY,
        fields,
        collaboratorOptions,
        dependencies,
    );
}

export function createQueryEntityViewStore(
    queryEntity: string,
    frontendEntity: EntityKind,
    fields: EntityFieldDef[] = [],
    collaboratorOptions: SelectOption[] = [],
    dependencies: Pick<
        QueryAdapterDependencies,
        'fetchViews' | 'createView' | 'patchView' | 'deleteView'
    > = defaultDependencies,
): EntityViewStore {
    const viewCache = new Map<string, EntityView>();
    const collaboratorNameById = new Map(collaboratorOptions.map((option) => [option.value, option.label]));

    const cacheView = (view: EntityView) => {
        viewCache.set(view.id, view);
        return view;
    };

    return {
        fetch: async (context) => {
            const spaceId = String(context.spaceId ?? '').trim();
            if (!spaceId) return [];
            const response = await dependencies.fetchViews({
                entity: queryEntity,
                spaceId,
            });
            const seen = new Set<string>();
            const views = response.flatMap((dto) => {
                if (seen.has(dto.id)) return [];
                seen.add(dto.id);
                return [mapQueryViewDto(dto, context, collaboratorNameById, frontendEntity)];
            });
            views.forEach(cacheView);
            return views;
        },
        create: async (payload, context) => {
            const dto = await dependencies.createView(buildCreateViewPayload(
                payload,
                context,
                fields,
                queryEntity,
            ));
            return cacheView(mapQueryViewDto(dto, context, collaboratorNameById, frontendEntity));
        },
        update: async (viewId, payload, context) => {
            const dto = await dependencies.patchView(
                viewId,
                buildPatchViewPayload(payload, context, fields, viewCache.get(viewId), queryEntity),
            );
            return cacheView(mapQueryViewDto(dto, context, collaboratorNameById, frontendEntity));
        },
        delete: async (viewId) => {
            await dependencies.deleteView(viewId);
            viewCache.delete(viewId);
        },
    };
}

export function createAllQueryEntityViewStore(
    dependencies: Pick<
        QueryAdapterDependencies,
        'fetchViews' | 'createView' | 'patchView' | 'deleteView'
    > & Partial<Pick<QueryAdapterDependencies, 'fetchSchema'>> = defaultDependencies,
): EntityViewStore {
    const viewCache = new Map<string, EntityView>();

    const mapAndCacheView = (dto: QueryViewDto, context: EntityViewContext): EntityView | null => {
        const frontendEntity = FRONTEND_ENTITY_BY_QUERY_ENTITY[dto.entity];
        if (!frontendEntity) return null;
        const view = mapQueryViewDto(dto, context, new Map(), frontendEntity);
        viewCache.set(view.id, view);
        return view;
    };

    return {
        fetch: async (context) => {
            const spaceId = String(context.spaceId ?? '').trim();
            if (!spaceId) return [];
            const response = await dependencies.fetchViews({ spaceId });
            const seen = new Set<string>();
            return response.flatMap((dto) => {
                if (seen.has(dto.id)) return [];
                seen.add(dto.id);
                const view = mapAndCacheView(dto, context);
                return view ? [view] : [];
            });
        },
        create: async (payload, context) => {
            if (!payload.entity) throw new Error('创建视图时缺少实体类型');
            const queryEntity = QUERY_ENTITY_BY_FRONTEND_ENTITY[payload.entity];
            const fields = payload.management ? mapQuerySchemaToFields(await (dependencies.fetchSchema ?? defaultDependencies.fetchSchema)(queryEntity, true)) : [];
            const dto = await dependencies.createView(buildCreateViewPayload(
                payload,
                context,
                fields,
                queryEntity,
            ));
            const view = mapAndCacheView(dto, context);
            if (!view) throw new Error('服务端返回了不支持的视图实体类型');
            return view;
        },
        update: async (viewId, payload, context) => {
            const currentView = viewCache.get(viewId);
            const frontendEntity = payload.entity ?? currentView?.entity;
            if (!frontendEntity) throw new Error('未找到该视图对应的实体类型');
            const fields = payload.config ? mapQuerySchemaToFields(await (dependencies.fetchSchema ?? defaultDependencies.fetchSchema)(QUERY_ENTITY_BY_FRONTEND_ENTITY[frontendEntity], true)) : [];
            const dto = await dependencies.patchView(viewId, buildPatchViewPayload(
                payload,
                context,
                fields,
                currentView,
                QUERY_ENTITY_BY_FRONTEND_ENTITY[frontendEntity],
            ));
            const view = mapAndCacheView(dto, context);
            if (!view) throw new Error('服务端返回了不支持的视图实体类型');
            return view;
        },
        delete: async (viewId) => {
            await dependencies.deleteView(viewId);
            viewCache.delete(viewId);
        },
        fetchWithPins: async (context) => {
            const spaceId = String(context.spaceId ?? '').trim();
            if (!spaceId) return { views: [], pinnedViews: [] };
            const response = await fetchQueryViewsWithPins({ spaceId });
            const seen = new Set<string>();
            const views = response.list.flatMap((dto) => {
                if (seen.has(dto.id)) return [];
                seen.add(dto.id);
                const view = mapAndCacheView(dto, context);
                return view ? [view] : [];
            });
            const pinnedViews = response.pinnedViews.flatMap((dto) => {
                const view = mapAndCacheView({ ...dto, isPinned: true }, context);
                return view ? [{ ...view, isPinned: true, pinnedAt: dto.pinnedAt }] : [];
            });
            return { views, pinnedViews };
        },
        copy: async (viewId, context) => {
            const view = mapAndCacheView(await copyQueryView(viewId), context);
            if (!view) throw new Error('服务端返回了不支持的视图实体类型');
            return view;
        },
        pin: async (viewId) => {
            await pinQueryView(viewId);
        },
        unpin: async (viewId) => {
            await unpinQueryView(viewId);
        },
    };
}

export const requirementViewStore = createRequirementViewStore();

export function createRequirementManagementQueryAdapter(
    fields: EntityFieldDef[],
    dependencies: Pick<QueryAdapterDependencies, 'search'> = defaultDependencies,
    schemaColumns: QueryViewSchemaColumn[] = [],
) {
    return async (
        requestValue: EntityQueryRequest,
    ): Promise<EntityQueryResponse<RequirementManagementRow>> => {
        const built = buildRequirementSearchRequest(requestValue, fields);
        if (built.unsupportedBaseView) {
            return {
                list: [],
                total: 0,
                page: requestValue.page ?? 1,
                pageSize: requestValue.pageSize,
                appliedConfig: requestValue.config,
                warnings: built.warnings,
            };
        }

        const listResponse = await dependencies.search(built.request);
        const pagination = listResponse.pagination;

        return {
            list: listResponse.items.map((item) => mapRawRequirementRow(
                item,
                fields,
                schemaColumns,
                listResponse.dicts,
            )),
            total: pagination.total,
            page: pagination.page ?? 1,
            pageSize: pagination.pageSize,
            hasMore: pagination.hasMore,
            nextCursor: pagination.nextCursor,
            appliedConfig: requestValue.config,
            warnings: built.warnings,
        };
    };
}

export function createRequirementManagementGroupsAdapter(
    fields: EntityFieldDef[],
    dependencies: Pick<QueryAdapterDependencies, 'groups'> = defaultDependencies,
) {
    return async (requestValue: EntityGroupsRequest): Promise<EntityGroupsResponse> => {
        const built = buildQueryEntityGroupsRequest(QUERY_ENTITY, requestValue, fields);
        if (built.unsupportedBaseView) {
            return { groups: [], warnings: built.warnings };
        }
        const response = await dependencies.groups(built.request);
        return {
            groups: response.groups,
            dicts: response.dicts,
            warnings: built.warnings,
        };
    };
}

export function buildRequirementSearchRequest(
    requestValue: EntityQueryRequest,
    fields: EntityFieldDef[],
): ReturnType<typeof buildQueryEntitySearchRequest> {
    return buildQueryEntitySearchRequest(QUERY_ENTITY, requestValue, fields, {
        keywordFieldCandidates: ['title'],
        keywordLabel: '需求名称',
    });
}

/** 搜索框关键字除标题外还要 OR 匹配的字段（按查询实体） */
const KEYWORD_EXTRA_FIELDS_BY_ENTITY: Record<string, string[]> = {
    bug: ['bug_no'],
    feedback: ['feedback_no'],
};

export function buildQueryEntitySearchRequest(
    queryEntity: string,
    requestValue: EntityQueryRequest,
    fields: EntityFieldDef[],
    options: {
        keywordFieldCandidates?: string[];
        keywordLabel?: string;
    } = {},
): {
    request: QueryPlatformSearchRequest;
    warnings: string[];
    unsupportedBaseView: boolean;
} {
    const warnings = new Set<string>();
    const fieldByKey = new Map(fields.map((field) => [field.key, field]));
    const filters: QueryPlatformFilterNode[] = [];
    const configFilter = serializeQueryPlatformFilterNode(requestValue.config.filter, fieldByKey, warnings);
    if (configFilter) filters.push(configFilter);

    const keyword = requestValue.config.keyword?.trim();
    if (keyword) {
        const keywordField = (options.keywordFieldCandidates ?? ['title', 'name'])
            .find((key) => supportsFrontendOperator(fieldByKey.get(key), 'contains'));
        if (keywordField) {
            // 搜索框除标题外还要能命中编号（如 BUG 的 ID），Schema 未暴露该字段时退回只搜标题
            const keywordLeaves = [keywordField, ...(KEYWORD_EXTRA_FIELDS_BY_ENTITY[queryEntity] ?? [])]
                .filter((key) => supportsFrontendOperator(fieldByKey.get(key), 'contains'))
                .map((key) => ({ field: key, operator: 'contains', value: keyword }));
            filters.push(keywordLeaves.length === 1 ? keywordLeaves[0] : { logic: 'or', children: keywordLeaves });
        } else {
            warnings.add(`当前 Schema 不支持按${options.keywordLabel ?? '标题'}查找`);
        }
    }

    const baseViewResult = buildBaseViewFilter(
        requestValue.config.baseView,
        requestValue.currentUserId,
        fieldByKey,
    );
    if (baseViewResult.filter) filters.push(baseViewResult.filter);
    if (baseViewResult.warning) warnings.add(baseViewResult.warning);

    for (const segment of requestValue.groupMode === 'combination' ? [] : requestValue.groupPath ?? []) {
        const field = fieldByKey.get(segment.key);
        if (!field?.groupable) {
            warnings.add(`当前 Schema 不支持按“${field?.label ?? segment.key}”加载分组明细`);
            continue;
        }
        if (segment.value === null) {
            filters.push({ field: segment.key, operator: 'is_empty' });
        } else {
            filters.push({ field: segment.key, operator: 'equals', value: segment.value });
        }
    }

    const sort = (requestValue.config.sort ?? []).flatMap((rule) => {
        const field = fieldByKey.get(rule.field);
        if (!field?.sortable) {
            warnings.add(`当前 Schema 不支持按“${field?.label ?? rule.field}”排序`);
            return [];
        }
        return [{ key: rule.field, direction: rule.order }];
    });

    return {
        request: {
            entity: queryEntity,
            ...(requestValue.groupMode ? { groupMode: requestValue.groupMode, ...(requestValue.groupPath?.length ? { groupPath: requestValue.groupPath } : {}) } : {}),
            filter: combineQueryFilters(filters),
            sort,
            ...(requestValue.cursor
                ? { cursor: requestValue.cursor }
                : requestValue.page !== undefined ? { page: Math.max(1, requestValue.page) } : {}),
            pageSize: Math.min(100, Math.max(1, requestValue.pageSize)),
            spaceId: requestValue.spaceId || undefined,
            spaceIds: requestValue.spaceIds,
        },
        warnings: [...warnings],
        unsupportedBaseView: baseViewResult.unsupported,
    };
}

export function buildQueryEntityGroupsRequest(
    queryEntity: string,
    requestValue: EntityGroupsRequest,
    fields: EntityFieldDef[],
): {
    request: QueryPlatformGroupsRequest;
    warnings: string[];
    unsupportedBaseView: boolean;
} {
    const groupBy = normalizeEntityGroupBy(requestValue.config.groupBy, fields) ?? [];
    const built = buildQueryEntitySearchRequest(queryEntity, {
        ...requestValue,
        pageSize: requestValue.config.pageSize ?? 20,
    }, fields);
    const { sort: _sort, page: _page, pageSize: _pageSize, cursor: _cursor, ...baseRequest } = built.request;
    return {
        request: {
            ...baseRequest,
            groupBy: groupBy.map((key) => ({ key })),
        },
        warnings: built.warnings,
        unsupportedBaseView: built.unsupportedBaseView,
    };
}

export function serializeQueryPlatformFilter(
    filter: FilterGroup | undefined,
    fields: EntityFieldDef[],
): { filter?: QueryPlatformFilterNode; warnings: string[] } {
    return serializeQueryPlatformFilterValue(filter, fields);
}

export function parseQueryPlatformFilter(
    filter: QueryPlatformFilterNode | undefined,
): FilterGroup | undefined {
    return parseQueryPlatformFilterValue(filter);
}

export function mapQueryViewDto(
    dto: QueryViewDto,
    context: EntityViewContext,
    collaboratorNameById: ReadonlyMap<string, string> = new Map(),
    frontendEntity: EntityKind = FRONTEND_ENTITY,
): EntityView {
    const collaborators = mergeViewCollaborators(dto, collaboratorNameById);
    const ownerUserId = dto.creator?.id?.trim() || dto.created_by?.trim() || undefined;
    const creatorName = dto.creator?.username?.trim() || dto.creator?.userKey?.trim();
    const ownerAvatarUrl = dto.creator?.avatarUrl?.trim() || undefined;
    const isOwner = Boolean(context.currentUserId) && ownerUserId === context.currentUserId;
    const enableWrite = dto.enableWrite === true;
    const canEdit = dto.permissions?.canEdit ?? enableWrite;
    const canDelete = dto.permissions?.canDelete ?? enableWrite;
    const canChangeVisibility = dto.permissions?.canChangeVisibility ?? enableWrite;
    const visibility = dto.scope === 'personal' ? (collaborators.length || dto.management?.readBusinessIds?.length) ? 'specified' : 'private' : dto.visibility === 'all' ? 'space' : 'specified';
    const columns = [...new Set(normalizeStringArray(dto.columns).map((key) => (
        frontendEntity === 'requirements' && key === 'status' ? 'current_visible_node' : key
    )))];

    return {
        id: dto.id,
        entity: frontendEntity,
        spaceId: dto.spaceId ?? context.spaceId ?? undefined,
        spaceIds: dto.spaceIds,
        name: dto.name,
        visibility,
        collaborators,
        config: {
            filter: parseQueryPlatformFilter(dto.filter),
            groupBy: normalizeGroupBy(dto.groupBy),
            sort: normalizeSort(dto.sort),
            columns: columns.length > 0 ? {
                visible: columns,
                order: columns,
                widths: dto.management?.columnWidths ?? {},
                ...(Array.isArray(dto.fixedLeft ?? dto.management?.fixedLeft) ? { fixedLeft: dto.fixedLeft ?? dto.management?.fixedLeft } : {}),
            } : undefined,
            pageSize: normalizeViewPageSize(dto.pageSize),
            schemaVersion: 1,
        },
        nav: {
            pinned: true,
            scope: dto.scope,
        },
        enableWrite,
        editable: canEdit,
        deletable: canDelete,
        management: dto.management,
        permissions: {
            ...dto.permissions,
            canEdit,
            canDelete,
            canChangeVisibility,
        },
        ownerUserId,
        ownerName: creatorName
            || (isOwner ? context.currentUserName : undefined)
            || (ownerUserId ? collaboratorNameById.get(ownerUserId) : undefined)
            || ownerUserId,
        ownerAvatarUrl,
        createdAt: normalizeTimestamp(dto.createdAt),
        updatedAt: normalizeTimestamp(dto.updatedAt),
        isPinned: dto.isPinned,
        pinnedAt: dto.pinnedAt,
    };
}

export function buildCreateViewPayload(
    payload: EntityViewPayload,
    context: EntityViewContext,
    fields: EntityFieldDef[],
    queryEntity: string = QUERY_ENTITY,
): QueryViewWritePayload {
    const scope = payload.management?.ownership ?? payload.nav?.scope
        ?? (payload.visibility === 'private' ? 'personal' : 'space');
    const targetSpaceIds = payload.spaceIds?.filter((id) => id.trim()) ?? [];
    if (targetSpaceIds.length === 0) {
        const fallbackSpaceId = String(payload.spaceId ?? context.spaceId ?? '').trim();
        if (fallbackSpaceId) targetSpaceIds.push(fallbackSpaceId);
    }
    if (targetSpaceIds.length === 0) throw new Error('保存视图需要先选择空间');
    const queryConfig = buildSavedQueryConfig(payload.config, context.currentUserId, fields, queryEntity);
    const members = mapCollaboratorIds(payload.collaborators, payload.visibility);
    if (payload.visibility === 'specified' && members.readUserIds.length === 0 && members.readGroupIds.length === 0 && !payload.management?.readBusinessIds?.length) {
        throw new Error('指定成员视图至少需要一个协作者');
    }

    return {
        ...(payload.management ? { management: payload.management } : {}),
        name: payload.name.trim(),
        entity: queryEntity,
        scope,
        visibility: payload.visibility === 'space' ? 'all' : 'custom',
        spaceId: payload.management ? payload.spaceId ?? context.spaceId ?? targetSpaceIds[0] : targetSpaceIds[0],
        spaceIds: targetSpaceIds,
        filter: queryConfig.filter,
        groupBy: queryConfig.groupBy,
        sort: queryConfig.sort,
        columns: queryConfig.columns,
        ...(queryConfig.fixedLeft !== undefined ? { fixedLeft: queryConfig.fixedLeft } : {}),
        pageSize: queryConfig.pageSize,
        readUserIds: members.readUserIds,
        writeUserIds: members.writeUserIds,
        ...(members.readGroupIds.length ? { readGroupIds: members.readGroupIds, writeGroupIds: members.writeGroupIds } : {}),
    };
}

export function buildPatchViewPayload(
    payload: Partial<EntityViewPayload>,
    context: EntityViewContext,
    fields: EntityFieldDef[],
    currentView?: EntityView,
    queryEntity: string = QUERY_ENTITY,
): QueryViewPatchPayload {
    const result: QueryViewPatchPayload = {};
    if (payload.management !== undefined) result.management = payload.management;
    if (payload.name !== undefined) result.name = payload.name.trim();
    if (payload.entity !== undefined) result.entity = queryEntity;

    const spaceIdsChanged = payload.spaceIds !== undefined;
    if (spaceIdsChanged) {
        const nextSpaceIds = payload.spaceIds?.filter((id) => id.trim()) ?? [];
        if (nextSpaceIds.length === 0) {
            const fallbackSpaceId = String(payload.spaceId ?? context.spaceId ?? currentView?.spaceId ?? '').trim();
            if (fallbackSpaceId) nextSpaceIds.push(fallbackSpaceId);
        }
        if (nextSpaceIds.length === 0) throw new Error('修改视图需要先选择空间');
        result.spaceIds = nextSpaceIds;
        result.spaceId = payload.management || currentView?.management?.folderId ? currentView?.spaceId ?? context.spaceId ?? nextSpaceIds[0] : nextSpaceIds[0];
    }

    const visibilityChanged = payload.visibility !== undefined
        && (!currentView || payload.visibility !== currentView.visibility);
    const nextScope = payload.management?.ownership ?? payload.nav?.scope;
    const scopeChanged = nextScope !== undefined && nextScope !== (currentView?.management?.ownership ?? currentView?.nav?.scope);
    if (visibilityChanged || scopeChanged) {
        if (currentView && currentView.enableWrite !== true) {
            throw new Error('当前视图无编辑权限，无法修改可见范围');
        }
        const scope = payload.management?.ownership ?? payload.nav?.scope
            ?? (payload.visibility === 'private' ? 'personal' : 'space');
        const spaceId = String(payload.spaceId ?? context.spaceId ?? currentView?.spaceId ?? '').trim();
        if (!spaceId && !spaceIdsChanged) throw new Error('修改视图需要先选择空间');
        result.scope = scope;
        if (payload.visibility !== undefined) {
            result.visibility = payload.visibility === 'space' ? 'all' : 'custom';
        }
        if (!spaceIdsChanged && spaceId) {
            result.spaceId = spaceId;
        }
    } else if (payload.spaceId !== undefined && !spaceIdsChanged) {
        result.spaceId = payload.spaceId ?? '';
    }

    if (payload.config !== undefined) {
        const queryConfig = buildSavedQueryConfig(payload.config, context.currentUserId, fields, queryEntity);
        result.filter = queryConfig.filter;
        result.groupBy = queryConfig.groupBy;
        result.sort = queryConfig.sort;
        result.columns = queryConfig.columns;
        if (queryConfig.fixedLeft !== undefined) result.fixedLeft = queryConfig.fixedLeft;
        result.pageSize = queryConfig.pageSize;
    }

    const collaboratorsChanged = payload.collaborators !== undefined
        && !areCollaboratorsEqual(payload.collaborators, currentView?.collaborators);
    if (collaboratorsChanged) {
        if (currentView?.permissions?.canChangeVisibility === false) {
            throw new Error('仅视图所有人可以修改协作者');
        }
        const visibility = payload.visibility ?? currentView?.visibility ?? 'private';
        const members = mapCollaboratorIds(payload.collaborators, visibility);
        result.readUserIds = members.readUserIds;
        result.writeUserIds = members.writeUserIds;
        if (members.readGroupIds.length || currentView?.collaborators?.some((member) => member.type === 'group')) {
            result.readGroupIds = members.readGroupIds;
            result.writeGroupIds = members.writeGroupIds;
        }
    }

    return result;
}

function mapSchemaField(
    field: QueryPlatformField,
    options: SelectOption[] | undefined,
): EntityFieldDef | null {
    const groupOnly = field.capability?.groupable === true && (field.capability?.filterable !== true || field.capability?.filterUIVisible !== true);
    if (!groupOnly && (field.capability?.filterable !== true || field.capability?.filterUIVisible !== true)) return null;
    const operatorDtos = field.capability?.operators ?? field.operators ?? [];
    const operators = operatorDtos.flatMap((item) => {
        const operator = BACKEND_TO_FRONTEND_FILTER_OPERATOR[item.operator];
        return operator ? [operator] : [];
    });
    if (operators.length === 0 && !groupOnly) return null;
    const operatorLabels = Object.fromEntries(operatorDtos.flatMap((item) => {
        const operator = BACKEND_TO_FRONTEND_FILTER_OPERATOR[item.operator];
        return operator && item.displayName ? [[operator, item.displayName]] : [];
    })) as Partial<Record<FilterOperator, string>>;

    return {
        key: field.key,
        ...(field.related ? { related: { entity: field.related.entity, fields: field.related.fields.flatMap((child) => { const mapped = mapSchemaField(child, undefined); return mapped ? [mapped] : []; }) } } : {}),
        ...(groupOnly ? { groupOnly: true } : {}),
        valueAliases: field.valueAliases,
        normalizationVersion: field.normalizationVersion,
        label: field.label || field.displayName || field.key,
        // Computed numeric fields are exposed as "other" by the query schema.
        type: field.dataType === 'other' && operators.some((op) => ['gt', 'gte', 'lt', 'lte', 'between'].includes(op))
            ? 'number' : normalizeFieldType(field.dataType),
        ...(field.dataType === 'date' || field.dataType === 'timestamptz' ? { dateType: field.dataType } : {}),
        operators,
        operatorLabels,
        options: options && options.length > 0 ? options : field.dataType === 'boolean'
            ? [{ value: 'true', label: '是' }, { value: 'false', label: '否' }] : undefined,
        optionsLoadable: Boolean(field.valueProvider || field.dataType === 'user'),
        optionsSearchable: hasSearchPlaceholder(field.valueProvider?.endpoint),
        sortable: field.capability?.sortable === true,
        groupable: field.capability?.groupable === true,
        colorable: field.dataType === 'enum',
    };
}

async function fetchFieldOptions(
    field: QueryPlatformField,
    spaceId: string | null | undefined,
    keyword: string,
    page: number,
    dependencies: Pick<QueryAdapterDependencies, 'fetchOptions' | 'fetchUsers'>,
): Promise<FieldOptionsPage> {
    if (field.dataType === 'user' && !field.valueProvider) {
        return { options: (await loadQueryUserDirectory(dependencies)).options, hasMore: false };
    }
    const provider = field.valueProvider;
    if (!provider) return { options: [], hasMore: false };
    let endpoint = resolveValueProviderEndpoint(provider.endpoint, spaceId, keyword);
    if (page > 1) {
        endpoint = /([?&])page=[^&]*/.test(endpoint)
            ? endpoint.replace(/([?&])page=[^&]*/, `$1page=${page}`)
            : `${endpoint}${endpoint.includes('?') ? '&' : '?'}page=${page}`;
    }
    const response = await dependencies.fetchOptions(endpoint);
    const pagination = readPath(response, 'data.pagination') ?? readPath(response, 'pagination')
        ?? readPath(response, 'data') ?? response;
    const hasMore = readPath(pagination, 'hasMore');
    const total = readPath(pagination, 'total');
    const pageSize = readPath(pagination, 'pageSize');
    return {
        options: extractOptions(response, provider.optionMapping),
        hasMore: typeof hasMore === 'boolean' ? hasMore
            : typeof total === 'number' && typeof pageSize === 'number' && page * pageSize < total,
    };
}

function hasSearchPlaceholder(endpoint: string | undefined): boolean {
    if (!endpoint) return false;
    return [...endpoint.matchAll(/\{([^{}]+)\}/g)]
        .some((match) => match[1] !== 'spaceId');
}

function resolveValueProviderEndpoint(
    endpoint: string,
    spaceId: string | null | undefined,
    keyword: string,
): string {
    return endpoint.replace(/\{([^{}]+)\}/g, (_placeholder, parameterName: string) => (
        encodeURIComponent(parameterName === 'spaceId' ? spaceId ?? '' : keyword)
    ));
}

function extractOptions(
    response: unknown,
    mapping: QueryPlatformField['valueProvider'] extends infer Provider
        ? Provider extends { optionMapping: infer OptionMapping } ? OptionMapping : never
        : never,
): SelectOption[] {
    if (!mapping) return [];
    const seen = new Set<string>();
    return extractMappedOptions(response, mapping, seen);
}

function extractMappedOptions(
    source: unknown,
    mapping: NonNullable<QueryPlatformField['valueProvider']>['optionMapping'],
    seen: Set<string>,
): SelectOption[] {
    const candidates = extractList(source, mapping.listPath);
    return candidates.flatMap((item) => {
        const value = readPath(item, mapping.valuePath);
        const label = readPath(item, mapping.displayNamePath);
        if ((typeof value !== 'string' && typeof value !== 'number') || seen.has(String(value))) return [];
        seen.add(String(value));
        const responseChildren = readPath(item, 'children');
        const childMapping = mapping.children ?? (Array.isArray(responseChildren) ? {
            listPath: 'children[*]',
            valuePath: mapping.valuePath,
            displayNamePath: mapping.displayNamePath,
        } : undefined);
        const children = childMapping ? extractMappedOptions(item, childMapping, seen) : [];
        const status = readPath(item, 'status');
        return [{
            value: String(value),
            label: String(label ?? value),
            ...(status === 'INACTIVE' || (children.length === 0 && status === 'INACTIVE') ? { inactive: true } : {}),
            ...(mapping.nonSelectable ? { nonSelectable: true } : {}),
            children: children.length > 0 ? children : undefined,
        }];
    });
}

function extractList(response: unknown, rawPath: string): unknown[] {
    const path = rawPath.replace(/^\$\.?/, '').replace(/\[\*\]$/, '');
    const candidates = [response, { data: response }];
    for (const candidate of candidates) {
        const value = readPath(candidate, path);
        if (Array.isArray(value)) return value;
    }
    return [];
}

function readPath(value: unknown, rawPath: string): unknown {
    const path = rawPath.replace(/^\$\.?/, '').replace(/\[\*\]$/, '');
    if (!path) return value;
    let current = value;
    for (const part of path.split('.').filter(Boolean)) {
        if (!isRecord(current)) return undefined;
        current = current[part];
    }
    return current;
}

function normalizeFieldType(value: string): FieldValueType {
    switch (value) {
        case 'text':
        case 'enum':
        case 'user':
        case 'mine':
        case 'date':
        case 'number':
        case 'boolean':
        case 'relation':
            return value;
        case 'timestamptz':
            return 'date';
        default:
            return 'other';
    }
}

function supportsFrontendOperator(field: EntityFieldDef | undefined, operator: FilterOperator) {
    return field?.operators.includes(operator) === true;
}

export function buildBaseViewFilter(
    baseView: string | undefined,
    _currentUserId: string | undefined,
    fieldByKey: ReadonlyMap<string, EntityFieldDef>,
): { filter?: QueryPlatformFilterNode; warning?: string; unsupported: boolean } {
    if (!baseView || baseView === 'all') return { unsupported: false };
    const fieldByView: Record<string, string> = {
        created: 'mine_created',
        participating: 'mine_participated',
        watching: 'mine_watching',
        mine_created: 'mine_created',
        mine_participated: 'mine_participated',
        mine_watching: 'mine_watching',
    };
    const fieldKey = fieldByView[baseView];
    const field = fieldKey ? fieldByKey.get(fieldKey) : undefined;
    if (!fieldKey || field?.type !== 'mine' || !supportsFrontendOperator(field, 'eq')) {
        return {
            warning: `“${baseView}”视图依赖的查询字段尚未由后端 Schema 提供`,
            unsupported: true,
        };
    }
    return {
        filter: { field: fieldKey, operator: 'equals', value: true },
        unsupported: false,
    };
}

function combineQueryFilters(filters: QueryPlatformFilterNode[]): QueryPlatformFilterNode {
    if (filters.length === 0) return {};
    if (filters.length === 1) return filters[0];
    return { logic: 'and', children: filters };
}

function normalizeGroupBy(value: QueryViewDto['groupBy']): string[] | undefined {
    return normalizeEntityGroupBy(value);
}

function normalizeSort(value: QueryViewDto['sort']): EntitySortRule[] | undefined {
    if (!Array.isArray(value)) return undefined;
    const rules = value.flatMap((item) => {
        if (!item || typeof item.key !== 'string') return [];
        return [{ field: item.key, order: item.direction === 'desc' ? 'desc' as const : 'asc' as const }];
    });
    return rules.length > 0 ? rules : undefined;
}

function normalizeStringArray(value: unknown): string[] {
    if (!Array.isArray(value)) return [];
    return [...new Set(value.filter((item): item is string => typeof item === 'string' && Boolean(item.trim())))];
}

function mergeViewCollaborators(
    dto: QueryViewDto,
    collaboratorNameById: ReadonlyMap<string, string>,
): ViewCollaborator[] {
    const collaborators = new Map<string, ViewCollaborator>();
    for (const user of dto.readUsers ?? []) {
        collaborators.set(user.id, {
            type: 'user',
            id: user.id,
            name: user.username || user.userKey || collaboratorNameById.get(user.id) || user.id,
            ...(user.avatarUrl ? { avatarUrl: user.avatarUrl } : {}),
            role: 'viewer',
        });
    }
    for (const user of dto.writeUsers ?? []) {
        collaborators.set(user.id, {
            type: 'user',
            id: user.id,
            name: user.username || user.userKey || collaboratorNameById.get(user.id) || user.id,
            ...(user.avatarUrl ? { avatarUrl: user.avatarUrl } : {}),
            role: 'editor',
        });
    }
    for (const group of dto.readGroups ?? []) collaborators.set(`group:${group.id}`, { type: 'group', id: group.id, name: group.name, role: 'viewer' });
    for (const group of dto.writeGroups ?? []) collaborators.set(`group:${group.id}`, { type: 'group', id: group.id, name: group.name, role: 'editor' });
    return [...collaborators.values()];
}

function buildSavedQueryConfig(
    config: EntityViewConfig,
    currentUserId: string | undefined,
    fields: EntityFieldDef[],
    queryEntity: string,
) {
    const validationError = getFilterDraftError(config.filter, fields, [], { preserveBackendConditions: true });
    if (validationError) throw new Error(validationError);
    const persistentConfig = omitEntityViewKeyword(config);
    const built = buildQueryEntitySearchRequest(queryEntity, {
        config: persistentConfig,
        currentUserId,
        page: 1,
        pageSize: persistentConfig.pageSize ?? 20,
    }, fields);
    if (built.unsupportedBaseView) {
        throw new Error(built.warnings[0] ?? '当前基础视图暂不支持保存');
    }
    return {
        filter: built.request.filter,
        groupBy: (normalizeEntityGroupBy(persistentConfig.groupBy, fields) ?? []).map((key) => ({ key })),
        sort: built.request.sort ?? [],
        columns: getSavedColumns(persistentConfig),
        ...(Array.isArray(persistentConfig.columns?.fixedLeft) ? { fixedLeft: persistentConfig.columns.fixedLeft } : {}),
        pageSize: normalizeViewPageSize(persistentConfig.pageSize),
    };
}

function normalizeViewPageSize(value: unknown) {
    if (typeof value !== 'number' || !Number.isFinite(value)) return 20;
    return Math.min(100, Math.max(1, Math.round(value)));
}

function getSavedColumns(config: EntityViewConfig) {
    const columns = config.columns;
    if (!columns) return [];
    const visible = new Set(columns.visible);
    return columns.order.filter((key) => visible.has(key));
}


export function buildSaveAsViewCollaboratorPayload(collaborators: ViewCollaborator[] | undefined) {
    const { readUserIds, writeUserIds, readGroupIds, writeGroupIds } = mapCollaboratorIds(collaborators, 'specified');
    return {
        readUserIds,
        writeUserIds,
        ...(readGroupIds.length ? { readGroupIds, writeGroupIds } : {}),
    };
}

function uniqueIds(values: string[]) {
    return [...new Set(values.map((value) => value.trim()).filter(Boolean))];
}

function areCollaboratorsEqual(
    left: ViewCollaborator[],
    right: ViewCollaborator[] | undefined,
) {
    const normalize = (values: ViewCollaborator[] | undefined) => (values ?? [])
        .map((item) => `${item.type}:${item.id}:${item.role}`)
        .sort();
    return JSON.stringify(normalize(left)) === JSON.stringify(normalize(right));
}

export function mapRawRequirementRow(
    item: Record<string, unknown>,
    fields: EntityFieldDef[],
    schemaColumns: QueryViewSchemaColumn[] = [],
    dicts?: QueryPlatformSearchResponse['dicts'],
): RequirementManagementRow {
    const rawStatus = readString(item, 'status');
    const status = normalizeStatus(rawStatus);
    const priority = normalizePriority(readString(item, 'priority'));
    const projectId = readString(item, 'project_id', 'projectId');
    const projectOptions = fields.find((field) => field.key === 'project')?.options ?? [];
    const projectName = readString(item, 'project_name', 'projectName')
        || (dicts?.project?.[projectId] !== projectId ? dicts?.project?.[projectId] : undefined)
        || projectOptions.find((option) => option.value === projectId)?.label
        || (projectId ? '项目名称未能加载' : '-');
    const statusOptions = fields.find((field) => field.key === 'status')?.options ?? [];
    const statusText = readString(item, 'status_text', 'statusText')
        || statusOptions.find((option) => option.value === rawStatus)?.label
        || STATUS_LABELS[status];
    const pmUserId = readString(item, 'pm_user_id', 'pmUserId');
    const userOptions = fields.find((field) => field.key === 'user')?.options ?? [];
    const pmName = userOptions.find((option) => option.value === pmUserId)?.label || '-';
    const members = readRequirementMembers(item);
    const people = mapAdditionalRequirementPeople(item, members, dicts);
    const getRoleDisplay = (roleKey: 'PM' | 'PD' | 'DEV' | 'QC', fallback = '-') => {
        const names = getRequirementTableRoleUserNames(members, roleKey);
        return names.length > 0 ? names.join('、') : fallback;
    };
    const queryColumnValues = mapQueryViewColumnValues(item, schemaColumns, dicts);
    for (const column of schemaColumns.filter(column => ['iteration', 'space_id'].includes(column.key))) {
        const raw = readSafeJsonPath(item, column.jsonPath);
        const id = typeof raw === 'string' || typeof raw === 'number' ? String(raw).trim() : '';
        const name = dicts?.[column.dictKey ?? column.key]?.[id];
        queryColumnValues[column.key] = !id ? '-' : name && name !== id ? name : `${column.key === 'iteration' ? '迭代' : '空间'}名称未能加载`;
    }
    return {
        id: readString(item, 'id') || createRuntimeUuid(),
        requirementNo: readString(item, 'requirement_no', 'requirementNo') || undefined,
        title: readString(item, 'title') || '未命名需求',
        summary: readString(item, 'summary') || '',
        projectName,
        projectId: projectId || undefined,
        status,
        statusText,
        priority,
        PM: getRoleDisplay('PM', pmName),
        PD: getRoleDisplay('PD'),
        DEV: getRoleDisplay('DEV'),
        QC: getRoleDisplay('QC'),
        members,
        nodeSchedules: normalizeRequirementNodeSchedules(readValue(item, 'nodeSchedules', 'node_schedules')),
        createdAt: normalizeTimestamp(readValue(item, 'created_at', 'createdAt')),
        updatedAt: normalizeTimestamp(readValue(item, 'updated_at', 'updatedAt')),
        creatorId: readString(item, 'created_by', 'createdBy'),
        participantIds: uniqueIds(members.flatMap((member) => (
            member.users.map((user) => user.userId || user.userKey || '')
        ))),
        watcherIds: people.watcher.map((watcher) => watcher.id),
        favoriteUserIds: [],
        queryPeopleValues: people,
        queryMultiValues: mapRequirementMultiValues(item, schemaColumns, dicts),
        queryColumnValues,
        queryTimeValues: Object.fromEntries(schemaColumns.filter((column) => requirementTimeKind(column.key)).map((column) => [column.key, readSafeJsonPath(item, column.jsonPath)])),
    };
}

function readRequirementMembers(item: Record<string, unknown>): RequirementMemberRole[] {
    const value = readValue(item, 'members');
    if (!Array.isArray(value)) return [];

    return value.flatMap((rawMember) => {
        if (!isRecord(rawMember)) return [];
        const roleKey = readString(rawMember, 'roleKey', 'role_key').trim();
        if (!roleKey) return [];
        const rawUsers = readValue(rawMember, 'users');
        const users = Array.isArray(rawUsers) ? rawUsers.flatMap((rawUser) => {
            if (!isRecord(rawUser)) return [];
            const userId = readString(rawUser, 'userId', 'user_id', 'id').trim();
            const userKey = readString(rawUser, 'userKey', 'user_key').trim();
            const username = readString(rawUser, 'username', 'userName', 'user_name').trim();
            if (!userId && !userKey && !username) return [];
            return [{
                id: readString(rawUser, 'id').trim() || undefined,
                userId: userId || userKey || username,
                userKey: userKey || undefined,
                username: username || undefined,
                avatarUrl: readString(rawUser, 'avatarUrl', 'avatar_url').trim() || undefined,
                department: readString(rawUser, 'department').trim() || undefined,
            }];
        }) : [];

        return [{
            roleId: readString(rawMember, 'roleId', 'role_id').trim() || undefined,
            roleKey,
            roleName: readString(rawMember, 'roleName', 'role_name').trim() || undefined,
            users,
        }];
    });
}

function normalizePriority(value: string): Priority {
    const normalized = value.trim().toUpperCase();
    return normalized === 'P0' || normalized === 'P1' || normalized === 'P2' || normalized === 'P3'
        ? normalized
        : 'P3';
}

function normalizeStatus(value: string): RequirementManagementStatus {
    const normalized = value.trim().toLowerCase();
    if (normalized === 'completed' || normalized === 'terminated' || normalized === 'suspended') return normalized;
    return 'in_progress';
}

function normalizeTimestamp(value: unknown): number {
    if (typeof value === 'number') return value > 9_999_999_999 ? value : value * 1000;
    if (typeof value !== 'string' || !value) return 0;
    const parsed = Date.parse(value);
    return Number.isNaN(parsed) ? 0 : parsed;
}

function readString(value: Record<string, unknown>, ...keys: string[]) {
    const candidate = readValue(value, ...keys);
    return typeof candidate === 'string' || typeof candidate === 'number' ? String(candidate) : '';
}

function readValue(value: Record<string, unknown>, ...keys: string[]) {
    for (const key of keys) {
        if (value[key] !== undefined && value[key] !== null) return value[key];
    }
    return undefined;
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}


/** Keep UI role membership, creator identity and free-text proposer semantics separate. */
function mapAdditionalRequirementPeople(
    item: Record<string, unknown>, members: RequirementMemberRole[], dicts?: QueryPlatformSearchResponse['dicts'],
) {
    const seen = new Set<string>();
    const ui = members.filter(member => member.roleKey.trim().toUpperCase() === 'UI').flatMap(member => member.users).flatMap(user => {
        const id = user.userId || user.userKey || user.username;
        if (!id || seen.has(id)) return [];
        seen.add(id);
        const dictionaryName = dicts?.ui?.[id];
        return [{ id, name: user.username || (dictionaryName !== id ? dictionaryName : undefined) || '成员名称未能加载', avatarUrl: user.avatarUrl }];
    });
    const creatorId = readString(item, 'creatorId', 'creator_id', 'created_by', 'createdBy').trim();
    const creatorName = readString(item, 'creatorName', 'creator_name').trim();
    const dictionaryName = dicts?.requirement_creator?.[creatorId];
    const actualProposer = readString(item, 'actualProposer', 'actual_proposer').trim();
    const watcher = Array.isArray(item.watchers) ? item.watchers.flatMap((value) => {
        if (!isRecord(value)) return [];
        const id = readString(value, 'id').trim();
        if (!id) return [];
        const dictionaryName = dicts?.watcher?.[id];
        return [{
            id,
            name: readString(value, 'username').trim() || (dictionaryName !== id ? dictionaryName : undefined) || '成员名称未能加载',
            avatarUrl: readString(value, 'avatarUrl') || undefined,
        }];
    }) : [];
    return {
        ui,
        watcher,
        requirement_creator: creatorId || creatorName ? [{
            id: creatorId || 'creator',
            name: creatorName || (dictionaryName !== creatorId ? dictionaryName : undefined) || '创建人名称未能加载',
            avatarUrl: readString(item, 'creatorAvatarUrl', 'creator_avatar_url') || undefined,
        }] : [],
        actual_proposer: actualProposer ? [{ id: 'actual-proposer-text', name: actualProposer }] : [],
    };
}

export function loadViewQueryMetadata(queryEntity: string, spaceId?: string | string[] | null) {
    return loadQueryEntityMetadata(queryEntity, spaceId, defaultDependencies, true);
}
