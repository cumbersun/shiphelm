import type {
    EntityQueryRequest,
    EntityQueryResponse,
    FilterCondition,
    FilterGroup,
} from '@/components/advanced-entity/advancedEntityTypes';
import type { RequirementsPageQuery, RequirementsPageResponse } from '@/types/requirementList';
import type { Priority, Requirement } from '@/types/requirementWorkflow';
import { getRequirementTableRoleUserNames } from '@/views/dashboard/requirementTableConfig';
import type {
    RequirementManagementRow,
    RequirementManagementStatus,
} from './requirementManagementTypes';

export const REQUIREMENT_ALL_VIEW_ID = 'system_all';

type LegacyRequirementFetcher = (query: RequirementsPageQuery) => Promise<RequirementsPageResponse>;
type MockRequirementQuery = (
    request: EntityQueryRequest,
) => Promise<EntityQueryResponse<RequirementManagementRow>>;

export type RequirementManagementQueryDependencies = {
    fetchLegacyRequirements: LegacyRequirementFetcher;
    queryMockRequirements: MockRequirementQuery;
};

const STATUS_LABELS: Record<RequirementManagementStatus, string> = {
    in_progress: '进行中',
    completed: '已完成',
    terminated: '已终止',
    suspended: '挂起',
};

const SUPPORTED_SORT_FIELDS = new Set<RequirementsPageQuery['sortField']>([
    'priority',
    'status',
    'updatedAt',
]);

export function createRequirementManagementQuery(
    dependencies: RequirementManagementQueryDependencies,
) {
    return async (request: EntityQueryRequest): Promise<EntityQueryResponse<RequirementManagementRow>> => {
        if (request.viewId !== REQUIREMENT_ALL_VIEW_ID) {
            return dependencies.queryMockRequirements(request);
        }

        return queryLegacyRequirements(request, dependencies.fetchLegacyRequirements);
    };
}

export async function queryLegacyRequirements(
    request: EntityQueryRequest,
    fetchRequirements: LegacyRequirementFetcher,
): Promise<EntityQueryResponse<RequirementManagementRow>> {
    const { query, warnings } = buildLegacyRequirementsQuery(request);
    const response = await fetchRequirements(query);

    return {
        list: response.list.map(mapLegacyRequirementToManagementRow),
        page: response.page,
        pageSize: response.pageSize,
        total: response.total,
        hasMore: response.hasMore,
        summary: {
            all: response.summary.total,
            processing: response.summary.inProgress,
            completed: response.summary.completed,
            terminated: response.summary.terminated,
        },
        appliedConfig: request.config,
        warnings,
    };
}

export function buildLegacyRequirementsQuery(request: EntityQueryRequest): {
    query: RequirementsPageQuery;
    warnings: string[];
} {
    const warnings = new Set<string>();
    const compatibleFilters = collectCompatibleFilters(request.config.filter, warnings);
    const keyword = request.config.keyword?.trim();
    const sortRules = request.config.sort ?? [];
    const primarySort = sortRules[0];
    const sortField = primarySort && SUPPORTED_SORT_FIELDS.has(primarySort.field as RequirementsPageQuery['sortField'])
        ? primarySort.field as RequirementsPageQuery['sortField']
        : undefined;

    if (keyword) {
        if (compatibleFilters.title && compatibleFilters.title !== keyword) {
            warnings.add('旧接口无法同时组合关键词和标题筛选，当前优先应用标题筛选');
        } else {
            compatibleFilters.title = keyword;
        }
        warnings.add('旧接口的关键词查询暂时只匹配需求名称');
    }
    if (sortRules.length > 1) {
        warnings.add('旧接口暂时只支持第一条排序规则');
    }
    if (primarySort && !sortField) {
        warnings.add('旧接口暂不支持当前排序字段');
    }
    if (request.config.groupBy) {
        warnings.add('旧接口暂不支持分组统计');
    }
    return {
        query: {
            page: Math.max(1, request.page ?? 1),
            pageSize: Math.max(1, request.pageSize),
            spaceId: request.spaceId || undefined,
            title: compatibleFilters.title,
            projectName: compatibleFilters.projectName,
            status: compatibleFilters.status,
            sortField,
            sortOrder: sortField ? primarySort?.order : undefined,
        },
        warnings: [...warnings],
    };
}

export function mapLegacyRequirementToManagementRow(
    requirement: Requirement,
): RequirementManagementRow {
    const status = normalizeStatus(requirement.status);

    return {
        id: requirement.id,
        requirementNo: requirement.requirementNo,
        title: requirement.title,
        projectName: requirement.projectName || '-',
        status,
        statusText: STATUS_LABELS[status],
        priority: normalizePriority(requirement.priority),
        PM: getRoleDisplay(requirement, 'PM'),
        PD: getRoleDisplay(requirement, 'PD'),
        DEV: getRoleDisplay(requirement, 'DEV'),
        QC: getRoleDisplay(requirement, 'QC'),
        members: requirement.members,
        updatedAt: normalizeTimestamp(requirement.updatedAt),
        creatorId: requirement.creatorId,
        participantIds: getParticipantIds(requirement),
        watcherIds: [],
        favoriteUserIds: [],
    };
}

type CompatibleFilters = Pick<RequirementsPageQuery, 'title' | 'projectName' | 'status'>;

function collectCompatibleFilters(
    filter: FilterGroup | undefined,
    warnings: Set<string>,
): CompatibleFilters {
    const result: CompatibleFilters = {};
    if (!filter) return result;
    if (!collectAndConditions(filter, result)) {
        warnings.add('旧接口仅支持标题、所属项目和状态的简单且条件，其余筛选暂未应用');
    }
    return result;
}

function collectAndConditions(group: FilterGroup, result: CompatibleFilters): boolean {
    if (group.logic !== 'and') return false;

    let fullyCompatible = true;
    for (const child of group.children) {
        if (child.type === 'group') {
            if (!collectAndConditions(child, result)) fullyCompatible = false;
            continue;
        }
        if (!applyCompatibleCondition(child, result)) fullyCompatible = false;
    }
    return fullyCompatible;
}

function applyCompatibleCondition(condition: FilterCondition, result: CompatibleFilters): boolean {
    const value = typeof condition.value === 'string' ? condition.value.trim() : '';
    if (!value) return false;

    if (
        (condition.field === 'title' || condition.field === 'projectName')
        && (condition.op === 'contains' || condition.op === 'eq')
    ) {
        const field = condition.field;
        if (result[field] && result[field] !== value) return false;
        result[field] = value;
        return true;
    }

    if (condition.field === 'status' && condition.op === 'eq') {
        if (result.status && result.status !== value) return false;
        result.status = value;
        return true;
    }

    return false;
}

function getRoleDisplay(requirement: Requirement, roleKey: 'PM' | 'PD' | 'DEV' | 'QC') {
    const names = getRequirementTableRoleUserNames(requirement.members, roleKey);
    if (names.length > 0) return names.join('、');

    return requirement.participants?.[roleKey]?.filter(Boolean).join('、') || '-';
}

function getParticipantIds(requirement: Requirement) {
    const ids = new Set<string>();
    for (const role of requirement.members ?? []) {
        for (const user of role.users ?? []) {
            const id = user.userId || user.userKey;
            if (id) ids.add(id);
        }
    }
    return [...ids];
}

function normalizeTimestamp(value: Requirement['updatedAt']) {
    if (typeof value === 'number') {
        return value > 9_999_999_999 ? value : value * 1000;
    }

    const parsed = Date.parse(value);
    return Number.isNaN(parsed) ? 0 : parsed;
}

function normalizePriority(value: Priority): Priority {
    return ['P0', 'P1', 'P2', 'P3'].includes(value) ? value : 'P3';
}

function normalizeStatus(value: Requirement['status']): RequirementManagementStatus {
    return value === 'completed' || value === 'terminated' ? value : 'in_progress';
}
