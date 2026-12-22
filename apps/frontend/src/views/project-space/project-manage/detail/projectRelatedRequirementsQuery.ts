/**
 * @file src/views/project-space/project-manage/detail/projectRelatedRequirementsQuery.ts
 * @module project-space/project-manage/detail
 * @description 项目详情关联需求：固定 project 筛选，走查询平台 search / groups。
 * @owner miquel-fe
 */
import type {
    EntityFieldDef,
    EntityViewConfig,
    FilterCondition,
} from '@/components/advanced-entity/advancedEntityTypes';
import {
    loadEntityListPreferences,
    saveEntityListPreferences,
    type EntityListPreferenceContext,
} from '@/components/advanced-entity/entityListPreferenceStorage';
import {
    queryViewColumnMatches,
    type QueryViewSchemaColumn,
} from '@/components/advanced-entity/queryViewPageModel';
import type { Requirement, RoleParticipants } from '@/types/requirementWorkflow';
import type { RequirementListColumnOption } from '@/views/project-space/requirementManagementConfig';
import type { RequirementManagementRow } from '@/views/project-space/requirementManagementTypes';

export const PROJECT_RELATED_REQUIREMENTS_PREFERENCE_VIEW_PREFIX = 'project-related';

/** 项目详情关联需求默认展示列（与详情页设计稿对齐）。 */
export const PROJECT_RELATED_REQUIREMENTS_DEFAULT_LEGACY_KEYS = [
    'title',
    'priority',
    'statusText',
    'expectedGoLive',
    'leadBusiness',
    'PD',
    'PM',
] as const;

const EMPTY_ROLE_PARTICIPANTS: RoleParticipants = {
    PM: [],
    PD: [],
    UI: [],
    DEV: [],
    QC: [],
};

export type ProjectRelatedRequirementLegacyColumnKey =
    typeof PROJECT_RELATED_REQUIREMENTS_DEFAULT_LEGACY_KEYS[number];

/** 项目详情关联需求默认列宽（比需求列表更紧凑）。 */
const PROJECT_RELATED_REQUIREMENTS_COLUMN_WIDTHS: Record<
    ProjectRelatedRequirementLegacyColumnKey,
    { width: number; minWidth: number }
> = {
    title: { width: 200, minWidth: 160 },
    priority: { width: 96, minWidth: 72 },
    statusText: { width: 104, minWidth: 88 },
    expectedGoLive: { width: 104, minWidth: 88 },
    leadBusiness: { width: 112, minWidth: 88 },
    PD: { width: 112, minWidth: 80 },
    PM: { width: 112, minWidth: 80 },
};

const PROJECT_RELATED_REQUIREMENTS_FALLBACK_WIDTH_SCALE = 0.75;

const PROJECT_RELATED_REQUIREMENT_LEGACY_ALIASES: Record<
    ProjectRelatedRequirementLegacyColumnKey,
    string[]
> = {
    title: ['title', 'name', 'requirement_title'],
    priority: ['priority'],
    statusText: ['current_visible_node', 'status_text', 'statusText'],
    expectedGoLive: ['expected_go_live', 'expectedGoLive', 'planned_online_at', 'plannedOnlineAt'],
    leadBusiness: ['lead_business', 'leadBusiness', 'lead_business_id', 'business_name', 'businessName'],
    PD: ['pd'],
    PM: ['pmo', 'pm'],
};

export function matchesProjectRelatedRequirementLegacyColumn(
    columnKey: string,
    legacyKey: ProjectRelatedRequirementLegacyColumnKey,
) {
    if (columnKey === legacyKey) return true;
    const normalized = normalizeFieldKey(columnKey);
    return PROJECT_RELATED_REQUIREMENT_LEGACY_ALIASES[legacyKey]
        .some((alias) => normalizeFieldKey(alias) === normalized);
}

export function resolveProjectRelatedRequirementsDefaultVisibleKeys(
    columns: RequirementListColumnOption[],
    schemaColumns: QueryViewSchemaColumn[] = [],
): string[] {
    const columnKeySet = new Set(columns.map((column) => column.key));
    const resolved = PROJECT_RELATED_REQUIREMENTS_DEFAULT_LEGACY_KEYS.flatMap((legacyKey) => {
        const matchedColumn = columns.find((column) => (
            matchesProjectRelatedRequirementLegacyColumn(column.key, legacyKey)
        ));
        if (matchedColumn) return [matchedColumn.key];
        const schemaColumn = schemaColumns.find((column) => (
            queryViewColumnMatches(column, PROJECT_RELATED_REQUIREMENT_LEGACY_ALIASES[legacyKey])
        ));
        if (schemaColumn && columnKeySet.has(schemaColumn.key)) return [schemaColumn.key];
        return [];
    });
    return resolved.length > 0 ? resolved : columns.slice(0, 7).map((column) => column.key);
}

/** 默认展示列按设计稿顺序置顶，其余列保持需求列表原有顺序。 */
export function resolveProjectRelatedRequirementsColumnOrder(
    columns: RequirementListColumnOption[],
    schemaColumns: QueryViewSchemaColumn[] = [],
): string[] {
    const leadingKeys = resolveProjectRelatedRequirementsDefaultVisibleKeys(columns, schemaColumns);
    const leadingKeySet = new Set(leadingKeys);
    const trailingKeys = columns
        .map((column) => column.key)
        .filter((key) => !leadingKeySet.has(key));
    return [...leadingKeys, ...trailingKeys];
}

export function resolveProjectRelatedRequirementsColumnLayout(
    columns: RequirementListColumnOption[],
    schemaColumns: QueryViewSchemaColumn[] = [],
): { order: string[]; visible: string[] } {
    const visible = resolveProjectRelatedRequirementsDefaultVisibleKeys(columns, schemaColumns);
    return {
        order: resolveProjectRelatedRequirementsColumnOrder(columns, schemaColumns),
        visible,
    };
}

function resolveProjectRelatedRequirementLegacyColumnKey(
    columnKey: string,
): ProjectRelatedRequirementLegacyColumnKey | undefined {
    return PROJECT_RELATED_REQUIREMENTS_DEFAULT_LEGACY_KEYS.find((legacyKey) => (
        matchesProjectRelatedRequirementLegacyColumn(columnKey, legacyKey)
    ));
}

/** 将需求列表列配置压缩为项目详情关联需求场景的默认列宽。 */
export function applyProjectRelatedRequirementsColumnWidths(
    columns: RequirementListColumnOption[],
): RequirementListColumnOption[] {
    return columns.map((column) => {
        const legacyKey = resolveProjectRelatedRequirementLegacyColumnKey(column.key);
        const override = legacyKey ? PROJECT_RELATED_REQUIREMENTS_COLUMN_WIDTHS[legacyKey] : undefined;
        if (override) {
            return { ...column, width: override.width, minWidth: override.minWidth };
        }
        return {
            ...column,
            width: Math.max(72, Math.round(column.width * PROJECT_RELATED_REQUIREMENTS_FALLBACK_WIDTH_SCALE)),
            minWidth: column.minWidth
                ? Math.max(64, Math.round(column.minWidth * PROJECT_RELATED_REQUIREMENTS_FALLBACK_WIDTH_SCALE))
                : undefined,
        };
    });
}

function normalizeFieldKey(value: string) {
    return value.replace(/[_-]/g, '').toLowerCase();
}

function findField(
    fields: EntityFieldDef[],
    candidates: string[],
    operator?: FilterCondition['op'],
    sortable = false,
) {
    const normalizedCandidates = new Set(candidates.map(normalizeFieldKey));
    return fields.find((field) => normalizedCandidates.has(normalizeFieldKey(field.key))
        && (!operator || field.operators.includes(operator))
        && (!sortable || field.sortable));
}

export function buildProjectRelatedRequirementsListPreferenceContext(
    projectId: string,
    spaceId?: string | null,
    currentUserId?: string,
): EntityListPreferenceContext {
    return {
        entity: 'requirements',
        spaceId,
        currentUserId,
        viewId: `${PROJECT_RELATED_REQUIREMENTS_PREFERENCE_VIEW_PREFIX}:${projectId.trim()}`,
    };
}

type StorageLike = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

export function loadProjectRelatedRequirementsGroupBy(
    context: EntityListPreferenceContext,
    fields: EntityFieldDef[] = [],
    storage?: StorageLike,
) {
    const preferences = loadEntityListPreferences(context, { fields, columns: [] }, storage);
    return preferences?.groupBy?.length ? preferences.groupBy : [];
}

export function saveProjectRelatedRequirementsGroupBy(
    context: EntityListPreferenceContext,
    groupBy: string[],
    storage?: StorageLike,
) {
    saveEntityListPreferences(context, {
        groupBy: groupBy.length > 0 ? groupBy : null,
    }, storage);
}

export function buildProjectRelatedRequirementsConfig(
    projectId: string,
    fields: EntityFieldDef[],
    groupBy: string[] = [],
): EntityViewConfig {
    const projectField = findField(fields, ['project', 'project_id', 'projectId'], 'eq');
    const sortField = findField(fields, ['created_at', 'createdAt'], undefined, true);
    const children: FilterCondition[] = [];
    if (projectField && projectId.trim()) {
        children.push({
            type: 'condition',
            field: projectField.key,
            op: 'eq',
            value: projectId.trim(),
        });
    }
    return {
        baseView: 'all',
        sort: sortField
            ? [{ field: sortField.key, order: 'desc' }]
            : [{ field: 'created_at', order: 'desc' }],
        filter: children.length > 0
            ? { type: 'group', logic: 'and', children }
            : undefined,
        groupBy: groupBy.length > 0 ? groupBy : undefined,
    };
}

export function mapRequirementManagementRowToRequirement(
    row: RequirementManagementRow,
    projectId: string,
): Requirement {
    const queryValues = row.queryColumnValues ?? {};
    return {
        id: row.id,
        title: row.title,
        summary: row.summary ?? '',
        description: '',
        projectId,
        projectName: row.projectName,
        priority: row.priority,
        status: row.status,
        statusText: row.statusText,
        members: row.members ?? [],
        participants: EMPTY_ROLE_PARTICIPANTS,
        cards: {},
        creatorId: row.creatorId,
        actualProposer: null,
        expectedGoLive: queryValues.expectedGoLive ?? null,
        updatedAt: row.updatedAt,
        businessName: queryValues.leadBusiness ?? queryValues.businessName,
        leadBusinessId: queryValues.leadBusinessId,
        iterationName: queryValues.iterationName,
        requiresTranslation: queryValues.requiresTranslation === '是',
        needsTranslation: queryValues.requiresTranslation === '是',
        businessIds: row.businessIds,
        queryColumnValues: row.queryColumnValues,
        ...(queryValues as Record<string, unknown>),
        nodeSchedules: row.nodeSchedules,
    } as Requirement;
}
