import { mapListPeopleValues } from '@/components/advanced-entity/listPeopleValues';
import type { AvatarStackItem } from '@/ui/AvatarStack';
import { mapListBusinessValues } from '@/components/advanced-entity/listBusinessValues';
import type { RequirementDisplayValue } from '@/components/advanced-entity/requirementMultiValueModel';
/**
 * @file src/views/project-space/legacyEntityQueryAdapter.ts
 * @module project-space
 * @description 将查询平台行数据适配为项目、需求与缺陷列表模型。
 * @owner miquel-fe
 */
import type { QueryPlatformSearchResponse } from '@/api/queryPlatformApi';
import type { Project } from '@/api/requirementApi';
import type {
    EntityFieldDef,
    EntityGroupPathSegment,
    EntityGroupsRequest,
    EntityGroupsResponse,
    EntityViewConfig,
    FilterCondition,
    FilterGroup,
    FilterOperator,
} from '@/components/advanced-entity/advancedEntityTypes';
import {
    mapQueryViewColumnValues,
    type QueryViewSchemaColumn,
} from '@/components/advanced-entity/queryViewPageModel';
import type {
    AssigneeInfo,
    BugListItem,
    BugQuickFilter,
    BugSeverity,
    BugStatus,
} from '@/types/bug';
type QueryEntityRowsInput = {
    queryEntity: string;
    fields: EntityFieldDef[];
    config: EntityViewConfig;
    spaceId?: string | null;
    currentUserId?: string;
    page?: number;
    pageSize: number;
    cursor?: string;
    groupMode?: 'combination';
    groupPath?: EntityGroupPathSegment[];
    columns?: QueryViewSchemaColumn[];
};

export async function queryEntityRows({
    queryEntity,
    fields,
    config,
    spaceId,
    currentUserId,
    page,
    pageSize,
    cursor,
    groupMode,
    groupPath,
}: QueryEntityRowsInput): Promise<QueryPlatformSearchResponse> {
    const { buildQueryEntitySearchRequest } = await import('./requirementManagementQueryAdapter');
    const built = buildQueryEntitySearchRequest(queryEntity, {
        config,
        spaceId,
        currentUserId,
        page,
        pageSize,
        cursor,
        groupMode,
        groupPath,
    }, fields);
    if (built.unsupportedBaseView) {
        throw new Error(built.warnings[0] ?? '当前视图依赖的查询字段尚未由后端 Schema 提供');
    }
    const { searchQueryPlatform } = await import('@/api/queryPlatformApi');
    return searchQueryPlatform(built.request);
}

export async function queryAllProjectsByEntityView(input: Omit<QueryEntityRowsInput, 'page' | 'pageSize'>) {
    const first = await queryEntityRows({ ...input, page: 1, pageSize: 100 });
    const pageCount = Math.ceil(first.pagination.total / first.pagination.pageSize);
    if (pageCount <= 1) {
        return first.items.map((item) => mapQueryProjectRow(item, input.columns, first.dicts));
    }
    const remaining = await Promise.all(
        Array.from({ length: pageCount - 1 }, (_, index) => queryEntityRows({
            ...input,
            page: index + 2,
            pageSize: 100,
        })),
    );
    return [first, ...remaining].flatMap((response) => response.items.map((item) => (
        mapQueryProjectRow(item, input.columns, response.dicts)
    )));
}

export async function queryEntityGroups(
    queryEntity: string,
    fields: EntityFieldDef[],
    requestValue: EntityGroupsRequest,
): Promise<EntityGroupsResponse> {
    const { buildQueryEntityGroupsRequest } = await import('./requirementManagementQueryAdapter');
    const built = buildQueryEntityGroupsRequest(queryEntity, requestValue, fields);
    if (built.unsupportedBaseView) {
        return { groups: [], warnings: built.warnings };
    }
    const { queryGroupsPlatform } = await import('@/api/queryPlatformApi');
    const response = await queryGroupsPlatform(built.request);
    return {
        groups: response.groups,
        dicts: response.dicts,
        warnings: built.warnings,
    };
}

export function withEntitySortFallback(
    config: EntityViewConfig,
    fields: EntityFieldDef[],
    candidates: string[],
    order: 'asc' | 'desc',
) {
    if (config.sort?.length) return config;
    const field = findField(fields, candidates, undefined, true);
    return field ? { ...config, sort: [{ field: field.key, order }] } : config;
}

export type BugWorkspaceAdvancedFilters = {
    projectId?: string;
    assigneeId?: string;
    discovererId?: string;
    status?: string;
    noInStatus?: string;
    severity?: string;
    bugType?: string;
    clientType?: string[];
    discoveryMethod?: string;
    discoveryPhase?: string;
    primaryBusinessId?: string;
    mine?: boolean;
};

export function buildBugWorkspaceEntityConfig(
    baseConfig: EntityViewConfig,
    fields: EntityFieldDef[],
    input: {
        quick: BugQuickFilter;
        keyword?: string;
        advanced: BugWorkspaceAdvancedFilters;
        currentUserId?: string;
    },
) {
    const conditions: FilterCondition[] = [];
    const add = (
        candidates: string[],
        op: FilterOperator,
        value: unknown,
    ) => {
        if (value === undefined || value === null || value === '') return;
        if (Array.isArray(value) && value.length === 0) return;
        const field = findField(fields, candidates, op);
        if (!field) return;
        conditions.push({ type: 'condition', field: field.key, op, value });
    };

    const advanced = input.advanced;
    if (input.quick === 'closed') add(['status'], 'eq', 'closed');
    if (input.quick === 'critical') add(['severity'], 'in', ['blocker', 'critical']);
    if (input.quick === 'unresolved') {
        add(['status'], 'notIn', ['resolved', 'closed', 'rejected', 'suspended']);
    }
    add(['project', 'project_id', 'projectId'], 'eq', advanced.projectId);
    add(['assignee', 'assignee_id', 'assigneeId', 'user'], 'eq', advanced.assigneeId);
    add(['discoverer', 'discoverer_id', 'discovererId'], 'eq', advanced.discovererId);
    if (input.quick === 'all') {
        add(['status'], 'eq', advanced.status);
        if (advanced.noInStatus) add(['status'], 'notIn', advanced.noInStatus.split(',').filter(Boolean));
        const severities = advanced.severity?.split(',').filter(Boolean);
        add(
            ['severity'],
            severities && severities.length > 1 ? 'in' : 'eq',
            severities && severities.length > 1 ? severities : severities?.[0],
        );
    }
    add(['bug_type', 'bugType'], 'eq', advanced.bugType);
    add(['client_type', 'clientType'], 'in', advanced.clientType);
    add(['discovery_method', 'discoveryMethod'], 'eq', advanced.discoveryMethod);
    add(['discovery_phase', 'discoveryPhase'], 'eq', advanced.discoveryPhase);
    add(['primary_business', 'primary_business_id', 'primaryBusinessId'], 'eq', advanced.primaryBusinessId);
    if (advanced.mine && input.currentUserId) {
        add(['assignee', 'assignee_id', 'assigneeId', 'user'], 'eq', input.currentUserId);
    }

    const extraFilter: FilterGroup | undefined = conditions.length > 0
        ? { type: 'group', logic: 'and', children: conditions }
        : undefined;
    const filter = mergeFilters(baseConfig.filter, extraFilter);
    return {
        ...baseConfig,
        filter,
        keyword: input.keyword?.trim() || undefined,
    };
}

export async function queryBugsByEntityView(
    input: Omit<QueryEntityRowsInput, 'queryEntity'>,
) {
    const response = await queryEntityRows({ ...input, queryEntity: 'bug' });
    return {
        ...response,
        list: response.items.map((item) => mapQueryBugRow(
            item,
            input.fields,
            input.columns,
            response.dicts,
        )),
    };
}

export function mapQueryProjectRow(
    item: Record<string, unknown>,
    columns: QueryViewSchemaColumn[] = [],
    dicts?: QueryPlatformSearchResponse['dicts'],
): Project & { queryColumnValues: Record<string, string>; queryPeopleValues: Record<string, AvatarStackItem[]>; queryBusinessValues: Record<string, RequirementDisplayValue[]> } {
    const id = readString(item, 'id');
    const ownerUserIds = readStringArray(item, 'owner_user_id', 'owner_user_ids', 'ownerUserId');
    return {
        id,
        projectKey: readString(item, 'project_key', 'projectKey') || id,
        projectNo: readString(item, 'project_no', 'projectNo') || undefined,
        projectCode: readString(item, 'project_code', 'projectCode') || undefined,
        name: readString(item, 'name', 'title') || '未命名项目',
        description: readString(item, 'description') || undefined,
        background: readString(item, 'background') || undefined,
        includeScope: readString(item, 'include_scope', 'includeScope') || undefined,
        excludeScope: readString(item, 'exclude_scope', 'excludeScope') || undefined,
        businessGoal: readString(item, 'business_goal', 'businessGoal') || undefined,
        positioning: readString(item, 'positioning') || undefined,
        benefitAchievement: readString(item, 'benefit_achievement', 'benefitAchievement') || undefined,
        status: readString(item, 'status') || 'planning',
        ownerUserId: ownerUserIds,
        createdAt: normalizeEpoch(readValue(item, 'created_at', 'createdAt')),
        updatedAt: normalizeEpoch(readValue(item, 'updated_at', 'updatedAt')),
        spaceId: readString(item, 'space_id', 'spaceId') || undefined,
        priority: readString(item, 'priority') || undefined,
        projectLevel: readString(item, 'project_level', 'projectLevel') || undefined,
        healthStatus: readString(item, 'health_status', 'healthStatus') || undefined,
        progressDescription: readString(item, 'progress_description', 'progressDescription') || undefined,
        projectType: readString(item, 'project_type', 'projectType') || undefined,
        projectSource: readString(item, 'project_source', 'projectSource') || undefined,
        implementationStatus: readString(item, 'implementation_status', 'implementationStatus') || undefined,
        fiscalQuarter: readString(item, 'fiscal_quarter', 'fiscalQuarter') || undefined,
        progress: readString(item, 'progress') || undefined,
        requirementCount: readNumber(item, 'requirement_count', 'requirementCount') ?? undefined,
        relatedProjects: readObjectArray(item, 'related_projects', 'relatedProjects') as Project['relatedProjects'],
        tags: readObjectArray(item, 'tags') as Project['tags'],
        members: readObjectArray(item, 'members') as Project['members'],
        memberUsernames: readStringArray(item, 'member_usernames', 'memberUsernames'),
        businessId: readString(item, 'business_id', 'businessId', 'initiating_business_id') || undefined,
        leadBusinessId: readString(item, 'lead_business_id', 'leadBusinessId') || undefined,
        businessIds: readStringArray(item, 'business_ids', 'businessIds', 'collaboration_business_ids'),
        plannedDeliveryDate: normalizeOptionalEpoch(readValue(item, 'planned_delivery_date', 'plannedDeliveryDate')),
        plannedClosedDate: normalizeOptionalEpoch(readValue(item, 'planned_closed_date', 'plannedClosedDate')),
        approvalDate: normalizeOptionalEpoch(readValue(item, 'approval_date', 'approvalDate')),
        closedDate: normalizeOptionalEpoch(readValue(item, 'closed_date', 'closedDate')),
        projectClosed: readBoolean(item, 'project_closed', 'projectClosed'),
        queryColumnValues: mapQueryViewColumnValues(item, columns, dicts),
        queryPeopleValues: mapListPeopleValues(item, columns, dicts),
        queryBusinessValues: mapListBusinessValues(item, columns, dicts),
    };
}

function readObjectArray(item: Record<string, unknown>, ...keys: string[]) {
    const value = readValue(item, ...keys);
    return Array.isArray(value)
        ? value.filter((entry): entry is Record<string, unknown> => Boolean(entry) && typeof entry === 'object')
        : undefined;
}

function readNumber(item: Record<string, unknown>, ...keys: string[]) {
    const value = readValue(item, ...keys);
    if (value === '' || value == null) return undefined;
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : undefined;
}

export function mapQueryBugRow(
    item: Record<string, unknown>,
    fields: EntityFieldDef[],
    columns: QueryViewSchemaColumn[] = [],
    dicts?: QueryPlatformSearchResponse['dicts'],
): BugListItem & { queryColumnValues: Record<string, string>; queryPeopleValues: Record<string, AvatarStackItem[]>; queryBusinessValues: Record<string, RequirementDisplayValue[]> } {
    const id = readString(item, 'id');
    const projectId = readString(item, 'project_id', 'projectId', 'project');
    const requirementId = readString(item, 'requirement_id', 'requirementId', 'requirement');
    const assignees = mapAssignees(item, fields, dicts);
    return {
        id,
        bugNo: readString(item, 'bug_no', 'bugNo', 'bug_seq') || id,
        title: readString(item, 'title') || '未命名 BUG',
        severity: normalizeBugSeverity(readString(item, 'severity')),
        bugType: readString(item, 'bug_type', 'bugType'),
        clientType: readStringArray(item, 'client_type', 'clientType'),
        status: normalizeBugStatus(readString(item, 'status')),
        assignees,
        createdById: readString(item, 'createdById', 'created_by') || undefined,
        createdByName: readString(item, 'createdByName') || dicts?.created_by?.[readString(item, 'createdById', 'created_by')],
        createdByAvatarUrl: readString(item, 'createdByAvatarUrl') || undefined,
        primaryBusinessName: readString(item, 'primary_business_name', 'primaryBusinessName') || undefined,
        requirementId: requirementId || undefined,
        requirementNo: readString(item, 'requirement_no', 'requirementNo') || undefined,
        projectName: readString(item, 'project_name', 'projectName')
            || findOptionLabel(fields, ['project', 'project_id', 'projectId'], projectId),
        note: readString(item, 'note') || undefined,
        createdAt: normalizeIso(readValue(item, 'created_at', 'createdAt')),
        updatedAt: normalizeIso(readValue(item, 'updated_at', 'updatedAt')),
        queryColumnValues: mapQueryViewColumnValues(item, columns, dicts),
        queryPeopleValues: mapListPeopleValues(item, columns, dicts),
        queryBusinessValues: mapListBusinessValues(item, columns, dicts),
    };
}

function mergeFilters(left: FilterGroup | undefined, right: FilterGroup | undefined): FilterGroup | undefined {
    if (!left) return right;
    if (!right) return left;
    return { type: 'group', logic: 'and', children: [left, right] };
}

function findField(
    fields: EntityFieldDef[],
    candidates: string[],
    operator?: FilterOperator,
    sortable = false,
) {
    const normalizedCandidates = new Set(candidates.map(normalizeKey));
    return fields.find((field) => normalizedCandidates.has(normalizeKey(field.key))
        && (!operator || field.operators.includes(operator))
        && (!sortable || field.sortable));
}

function findOptionLabel(fields: EntityFieldDef[], candidates: string[], value: string) {
    if (!value) return undefined;
    return findField(fields, candidates)?.options?.find((option) => option.value === value)?.label;
}

function normalizeKey(value: string) {
    return value.replace(/[_-]/g, '').toLowerCase();
}

function normalizeBugStatus(value: string): BugStatus {
    const normalized = value.toLowerCase();
    const allowed: BugStatus[] = ['new', 'handling', 'resolved', 'verifying', 'closed', 'reopened', 'rejected', 'suspended'];
    return allowed.includes(normalized as BugStatus) ? normalized as BugStatus : 'new';
}

function normalizeBugSeverity(value: string): BugSeverity {
    const normalized = value.toLowerCase();
    const allowed: BugSeverity[] = ['blocker', 'critical', 'major', 'minor', 'trivial'];
    return allowed.includes(normalized as BugSeverity) ? normalized as BugSeverity : 'major';
}

function mapAssignees(
    item: Record<string, unknown>,
    fields: EntityFieldDef[],
    dicts?: QueryPlatformSearchResponse['dicts'],
): AssigneeInfo[] {
    // 1) Try reading assignees directly from API response (array of {userId, userName, avatarUrl})
    const assigneesRaw = readValue(item, 'assignees');
    if (Array.isArray(assigneesRaw) && assigneesRaw.length > 0) {
        const result: AssigneeInfo[] = [];
        for (const a of assigneesRaw) {
            if (!a || typeof a !== 'object') continue;
            const obj = a as Record<string, unknown>;
            const userId = readString(obj, 'userId', 'user_id', 'id');
            if (!userId) continue;
            result.push({
                userId,
                userName: readString(obj, 'userName', 'username', 'name') || userId,
                avatarUrl: readString(obj, 'avatarUrl', 'avatar_url', 'avatar') || undefined,
            });
        }
        if (result.length > 0) return result;
    }

    // 2) Fallback: build from assigneeUserIds + schema field options / query dicts
    const assigneeIds = readStringArray(item, 'assigneeUserIds', 'assignee_user_ids', 'assignee_ids', 'assigneeId', 'assignee');
    const assigneeDict = dicts?.assignee_user;
    const assigneeOptions = findField(fields, ['assignee', 'assignee_id', 'assigneeId', 'assignee_user', 'user'])?.options ?? [];
    return assigneeIds.map((userId) => ({
        userId,
        userName: (typeof assigneeDict?.[userId] === 'string' ? assigneeDict[userId] : undefined)
            ?? assigneeOptions.find((option) => option.value === userId)?.label
            ?? userId,
    }));
}

function normalizeEpoch(value: unknown) {
    if (typeof value === 'number') return value > 9_999_999_999 ? value : value * 1000;
    if (typeof value !== 'string' || !value) return 0;
    const parsed = Date.parse(value);
    return Number.isNaN(parsed) ? 0 : parsed;
}

function normalizeOptionalEpoch(value: unknown) {
    const normalized = normalizeEpoch(value);
    return normalized || undefined;
}

function normalizeIso(value: unknown) {
    if (typeof value === 'string' && value) return value;
    const epoch = normalizeEpoch(value);
    return epoch ? new Date(epoch).toISOString() : '';
}

function readBoolean(value: Record<string, unknown>, ...keys: string[]) {
    const candidate = readValue(value, ...keys);
    if (typeof candidate === 'boolean') return candidate;
    if (candidate === 'true' || candidate === 1) return true;
    if (candidate === 'false' || candidate === 0) return false;
    return undefined;
}

function readStringArray(value: Record<string, unknown>, ...keys: string[]) {
    const candidate = readValue(value, ...keys);
    if (Array.isArray(candidate)) {
        return candidate.flatMap((item) => {
            if (typeof item === 'string' || typeof item === 'number') return [String(item)];
            if (!item || typeof item !== 'object') return [];
            const record = item as Record<string, unknown>;
            const nested = readString(record, 'id', 'user_id', 'userId', 'username', 'userName');
            return nested ? [nested] : [];
        });
    }
    if (typeof candidate !== 'string' || !candidate.trim()) return [];
    const trimmed = candidate.trim();
    if (trimmed.startsWith('[')) {
        try {
            const parsed = JSON.parse(trimmed);
            if (Array.isArray(parsed)) return parsed.map(String).filter(Boolean);
        } catch {
            return [];
        }
    }
    return trimmed.split(',').map((item) => item.trim()).filter(Boolean);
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
