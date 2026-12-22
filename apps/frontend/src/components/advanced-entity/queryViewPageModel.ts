import { defaultQueryViewColumnKeys } from './queryListColumnDefaults';
import dayjs from 'dayjs';
import type {
    QueryPlatformField,
    QueryPlatformSchema,
    QueryPlatformSearchResponse,
} from '@/api/queryPlatformApi';
import type {
    EntityColumnConfig,
    EntityFieldDef,
    EntityKind,
    EntityView,
    EntityViewConfig,
} from './advancedEntityTypes';

export type QueryViewSchemaColumn = {
    key: string;
    label: string;
    jsonPath: string;
    dictKey?: string;
    editable?: boolean;
};

export type QueryViewScheduleUser = {
    id: string;
    name: string;
    avatarUrl?: string;
};

export type QueryViewNodeSchedule = {
    nodeTitle: string;
    requirementNodeId: string;
    plannedStartAt?: string;
    plannedEndAt?: string;
    users: QueryViewScheduleUser[];
};

export type ResolvedQueryViewColumns = {
    columns: QueryViewSchemaColumn[];
    persistedKeys: string[];
};

const FIXED_VIEW_DEFINITIONS = [
    { field: 'mine_created', name: '我创建的' },
    { field: 'mine_participated', name: '我参与的' },
    { field: 'mine_watching', name: '我关注的' },
] as const;

const COLUMN_WIDTH_STORAGE_PREFIX = 'aicp.query-view.column-widths.v1';
const REQUIREMENT_SCHEDULE_JSON_PATH = '$.nodeSchedules';
const REQUIREMENT_LEGACY_COLUMN_ALIASES: Record<string, string> = {
    projectName: 'project',
    PM: 'pmo',
    PD: 'pd',
    DEV: 'dev',
    QC: 'qc',
};

export function buildCapabilityDrivenSystemViews(
    baseViews: EntityView[],
    fields: EntityFieldDef[],
    schema?: QueryPlatformSchema,
): EntityView[] {
    const allView = baseViews.find((view) => view.config.baseView === 'all') ?? baseViews[0];
    if (!allView) return [];

    const fieldByKey = new Map(fields.map((field) => [field.key, field]));
    const schemaFieldByKey = new Map(
        (schema?.fieldGroups.flatMap((group) => group.fields ?? []) ?? []).map((field) => [field.key, field]),
    );
    const fixedViews = FIXED_VIEW_DEFINITIONS.flatMap(({ field, name }) => {
        const definition = fieldByKey.get(field);
        const schemaField = schemaFieldByKey.get(field);
        const operators = schemaField?.capability?.operators ?? schemaField?.operators ?? [];
        if (
            definition?.type !== 'mine'
            || !definition.operators.includes('eq')
            || schemaField?.capability?.filterable !== true
            || !operators.some((operator) => operator.operator === 'equals')
        ) return [];
        return [{
            ...allView,
            id: `${allView.entity}_system_${field}`,
            name,
            isSystem: true,
            editable: false,
            deletable: false,
            enableWrite: false,
            config: {
                ...allView.config,
                baseView: field,
            },
        } satisfies EntityView];
    });

    return [{
        ...allView,
        isSystem: true,
        editable: false,
        deletable: false,
        enableWrite: false,
    }, ...fixedViews];
}

export function mapQuerySchemaToColumns(schema: QueryPlatformSchema): QueryViewSchemaColumn[] {
    return schema.fieldGroups
        .flatMap((group) => group.fields ?? [])
        .flatMap((field) => mapQuerySchemaFieldToColumn(field, schema.entity));
}

export function isQueryViewIdentifierColumn(column: QueryViewSchemaColumn): boolean {
    const key = column.key.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`).toLowerCase();
    return ['bug_no', 'project_no', 'requirement_no', 'mission_no', 'feedback_no', 'code', 'number'].includes(key)
        || column.label.trim() === '编号';
}

export function resolveQueryViewColumns(
    entity: EntityKind | undefined,
    schemaColumns: QueryViewSchemaColumn[],
    persistedKeys: string[] | undefined,
): ResolvedQueryViewColumns {
    const columns = [...schemaColumns];
    const requestedKeys = normalizeColumnKeys(persistedKeys);
    if (requestedKeys.length === 0) {
        return {
            columns,
            persistedKeys: columns.filter((column) => !isQueryViewIdentifierColumn(column)).map((column) => column.key),
        };
    }

    const resolvedKeys: string[] = [];
    for (const requestedKey of requestedKeys) {
        const resolved = findQueryViewColumn(columns, requestedKey)
            ?? resolveLegacyQueryViewColumn(entity, columns, requestedKey);
        if (!resolved || resolvedKeys.includes(resolved.key)) continue;
        if (!columns.some((column) => column.key === resolved.key)) columns.push(resolved);
        resolvedKeys.push(resolved.key);
    }

    return {
        columns,
        persistedKeys: resolvedKeys.length > 0
            ? resolvedKeys
            : columns.filter((column) => !isQueryViewIdentifierColumn(column)).map((column) => column.key),
    };
}

export function buildNewQueryViewConfig(schema: QueryPlatformSchema): EntityViewConfig {
    const schemaColumns = mapQuerySchemaToColumns(schema);
    const visible = ['project', 'requirement', 'bug'].includes(schema.entity)
        ? defaultQueryViewColumnKeys(schema.entity, schemaColumns)
        : schemaColumns.filter(column => !isQueryViewIdentifierColumn(column)).map(column => column.key);
    const columns = [...visible, ...schemaColumns.map((column) => column.key).filter(key => !visible.includes(key))];
    return {
        columns: {
            visible,
            order: columns,
            widths: {},
        },
        pageSize: 20,
    };
}

function findQueryViewColumn(
    columns: QueryViewSchemaColumn[],
    requestedKey: string,
): QueryViewSchemaColumn | undefined {
    const exact = columns.find((column) => column.key === requestedKey);
    if (exact) return exact;

    const normalizedKey = normalizeColumnIdentifier(requestedKey);
    return columns.find((column) => normalizeColumnIdentifier(column.key) === normalizedKey)
        ?? columns.find((column) => normalizeColumnIdentifier(readJsonPathLeaf(column.jsonPath)) === normalizedKey);
}

function resolveLegacyQueryViewColumn(
    entity: EntityKind | undefined,
    columns: QueryViewSchemaColumn[],
    requestedKey: string,
): QueryViewSchemaColumn | undefined {
    if (entity !== 'requirements') return undefined;
    const aliasKey = REQUIREMENT_LEGACY_COLUMN_ALIASES[requestedKey];
    return aliasKey ? findQueryViewColumn(columns, aliasKey) : undefined;
}

function normalizeColumnKeys(keys: string[] | undefined) {
    if (!Array.isArray(keys)) return [];
    return [...new Set(keys.map((key) => String(key).trim()).filter(Boolean))];
}

function normalizeColumnIdentifier(value: string) {
    return value.replace(/[^a-zA-Z0-9]/g, '').toLowerCase();
}

function readJsonPathLeaf(jsonPath: string) {
    const matched = jsonPath.trim().match(/(?:\.|\[['"]?)([^.[\]'"]+)['"]?\]?$/);
    return matched?.[1] ?? '';
}

export function isRequirementScheduleColumn(column: QueryViewSchemaColumn) {
    const key = column.key.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`).toLowerCase();
    return key === 'node_schedules' || column.jsonPath.trim() === REQUIREMENT_SCHEDULE_JSON_PATH;
}

function mapQuerySchemaFieldToColumn(
    field: QueryPlatformField,
    schemaEntity: string,
): QueryViewSchemaColumn[] {
    if (field.capability?.columnable !== true) return [];
    const configuredJsonPath = field.columnDisplay?.jsonPath?.trim();
    const jsonPath = configuredJsonPath
        || (schemaEntity === 'requirement' && isRequirementScheduleField(field)
            ? REQUIREMENT_SCHEDULE_JSON_PATH
            : '');
    if (!jsonPath) return [];
    return [{
        key: field.key,
        label: field.label || field.displayName || field.key,
        jsonPath,
        dictKey: field.columnDisplay?.dictKey?.trim() || undefined,
        editable: field.capability?.editable === true || undefined,
    }];
}

function isRequirementScheduleField(field: QueryPlatformField) {
    const normalizedKey = normalizeColumnIdentifier(field.key);
    return normalizedKey === 'nodeschedules'
        || normalizedKey === 'requirementschedule';
}

export function queryViewColumnMatches(
    column: QueryViewSchemaColumn,
    candidates: string[],
) {
    const identifiers = new Set([
        normalizeColumnIdentifier(column.key),
        normalizeColumnIdentifier(readJsonPathLeaf(column.jsonPath)),
    ]);
    return candidates.some((candidate) => identifiers.has(normalizeColumnIdentifier(candidate)));
}

export function mapQueryViewColumnValues(
    item: Record<string, unknown>,
    columns: QueryViewSchemaColumn[],
    dicts?: QueryPlatformSearchResponse['dicts'],
) {
    return Object.fromEntries(
        columns.map((column) => [column.key, readQueryViewListCell(item, column, dicts)]),
    );
}

export function readMappedQueryViewColumn(
    row: { queryColumnValues?: Record<string, string> },
    columnKey: string,
) {
    return row.queryColumnValues?.[columnKey] ?? '-';
}

export function readQueryViewCell(
    item: Record<string, unknown>,
    column: QueryViewSchemaColumn,
    dicts: QueryPlatformSearchResponse['dicts'],
): string {
    const raw = readSafeJsonPath(item, column.jsonPath);
    const dictionary = column.dictKey ? dicts?.[column.dictKey] : undefined;
    if (Array.isArray(raw)) {
        const values = raw.map((value) => resolveDictionaryValue(value, dictionary));
        return values.filter((value) => value !== '-').join('、') || '-';
    }
    return resolveDictionaryValue(raw, dictionary);
}

function readQueryViewListCell(
    item: Record<string, unknown>,
    column: QueryViewSchemaColumn,
    dicts: QueryPlatformSearchResponse['dicts'],
) {
    const raw = readSafeJsonPath(item, column.jsonPath);
    if (isQueryViewTimeColumn(column)) {
        const formatted = formatQueryViewTimeValue(raw, shouldShowQueryViewTimeOfDay(column));
        if (formatted) return formatted;
    }
    return readQueryViewCell(item, column, dicts);
}

function isQueryViewTimeColumn(column: QueryViewSchemaColumn) {
    const key = toSnakeCaseColumnKey(column.key);
    const label = column.label.trim();
    return /(^|_)(created|updated|modified|proposed|expected|actual|due)(_at|_time|_date)?$/.test(key)
        || key.endsWith('_at')
        || label.includes('时间')
        || label.endsWith('日期');
}

function shouldShowQueryViewTimeOfDay(column: QueryViewSchemaColumn) {
    const key = toSnakeCaseColumnKey(column.key);
    const label = column.label.trim();
    return /(^|_)(created|updated|modified)(_at|_time)?$/.test(key)
        || ['创建时间', '更新时间', '修改时间'].some((text) => label.includes(text));
}

function toSnakeCaseColumnKey(key: string) {
    return key.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`).toLowerCase();
}

export function readSafeJsonPath(source: unknown, jsonPath: string): unknown {
    const normalizedPath = jsonPath.trim();
    if (normalizedPath === '$') return source;
    if (!normalizedPath.startsWith('$.') && !normalizedPath.startsWith('$[')) return undefined;

    const tokens = normalizedPath
        .slice(1)
        .match(/[^.[\]]+|\[(?:'([^']*)'|"([^"]*)"|(\d+)|[^\]]*)\]/g)
        ?.map((token) => {
            const bracketMatch = token.match(/^\[(?:'([^']*)'|"([^"]*)"|(\d+)|([^\]]*))\]$/);
            if (bracketMatch) {
                const explicit = bracketMatch[1] ?? bracketMatch[2] ?? bracketMatch[3];
                if (explicit !== undefined) return explicit;
                // Schema equality filters, e.g. roleKey=PMO|PDO or businessType=LEAD.
                const filter = bracketMatch[4];
                const equality = filter?.match(/^([a-zA-Z_][a-zA-Z0-9_]*)=(.+)$/);
                if (equality) {
                    return { __filter: equality[1], values: equality[2].split('|').map((s) => s.trim()).filter(Boolean) };
                }
                return filter;
            }
            return token;
        }) ?? [];

    let nodes = [source];
    let hasWildcard = false;
    for (const token of tokens) {
        if (token === '*') {
            hasWildcard = true;
            nodes = nodes.flatMap((node) => Array.isArray(node) ? node : []);
            continue;
        }
        if (token && typeof token === 'object' && '__filter' in token) {
            const filter = token as { __filter: string; values: string[] };
            const allowed = new Set(filter.values);
            nodes = nodes.flatMap((node) => {
                if (!Array.isArray(node)) return [];
                return node.filter((item): item is Record<string, unknown> => {
                    if (!item || typeof item !== 'object') return false;
                    const value = (item as Record<string, unknown>)[filter.__filter];
                    return typeof value === 'string' && allowed.has(value);
                });
            });
            continue;
        }
        nodes = nodes.flatMap((node) => {
            if (node === null || node === undefined || typeof node !== 'object') return [];
            const value = (node as Record<string, unknown>)[token as string];
            return value === undefined ? [] : [value];
        });
        if (nodes.length === 0) return undefined;
    }
    return hasWildcard ? nodes : nodes[0];
}

export function formatQueryViewTimeValue(
    value: unknown,
    includeTime = false,
): string | undefined {
    if (value === null || value === undefined || value === '') return undefined;

    let parsed: ReturnType<typeof dayjs>;
    if (typeof value === 'number' || (typeof value === 'string' && /^\d+(?:\.\d+)?$/.test(value.trim()))) {
        const timestamp = Number(value);
        if (!Number.isFinite(timestamp) || timestamp <= 0) return undefined;
        parsed = dayjs(timestamp > 9_999_999_999 ? timestamp : timestamp * 1000);
    } else if (typeof value === 'string') {
        parsed = dayjs(value);
    } else {
        return undefined;
    }

    if (!parsed.isValid()) return undefined;
    return parsed.format(includeTime ? 'YYYY-MM-DD HH:mm' : 'YYYY-MM-DD');
}

export function normalizeRequirementNodeSchedules(value: unknown): QueryViewNodeSchedule[] {
    const source = parseScheduleValue(value);
    if (!Array.isArray(source)) return [];

    return source.flatMap((item) => {
        if (!item || typeof item !== 'object' || Array.isArray(item)) return [];
        const record = item as Record<string, unknown>;
        const nodeTitle = String(record.nodeTitle ?? '').trim();
        const requirementNodeId = String(record.requirementNodeId ?? '').trim();
        const plannedStartAt = normalizeScheduleDate(record.plannedStartAt);
        const plannedEndAt = normalizeScheduleDate(record.plannedEndAt);
        const users = normalizeScheduleUsers(record.users);
        if (!nodeTitle || (!plannedStartAt && !plannedEndAt)) return [];
        return [{
            nodeTitle,
            requirementNodeId,
            plannedStartAt,
            plannedEndAt,
            users,
        }];
    });
}

export function readRequirementNodeSchedules(
    item: Record<string, unknown>,
    column: QueryViewSchemaColumn,
): QueryViewNodeSchedule[] {
    if (!isRequirementScheduleColumn(column)) return [];
    return normalizeRequirementNodeSchedules(readSafeJsonPath(item, column.jsonPath));
}

export function formatRequirementScheduleRange(schedule: QueryViewNodeSchedule): string {
    const start = formatScheduleDate(schedule.plannedStartAt);
    const end = formatScheduleDate(schedule.plannedEndAt);
    if (start && end) return `${start} - ${end}`;
    return start ?? end ?? '暂无';
}

function parseScheduleValue(value: unknown): unknown {
    if (typeof value !== 'string') return value;
    const trimmed = value.trim();
    if (!trimmed.startsWith('[')) return value;
    try {
        return JSON.parse(trimmed);
    } catch {
        return value;
    }
}

function normalizeScheduleUsers(value: unknown): QueryViewScheduleUser[] {
    if (!Array.isArray(value)) return [];
    return value.flatMap((item) => {
        if (!item || typeof item !== 'object' || Array.isArray(item)) return [];
        const record = item as Record<string, unknown>;
        const id = String(record.id ?? record.userKey ?? '').trim();
        const name = String(record.username ?? record.userKey ?? record.id ?? '').trim();
        if (!id || !name) return [];
        return [{
            id,
            name,
            avatarUrl: normalizeAvatarUrl(record.avatarUrl),
        }];
    });
}

function normalizeScheduleDate(value: unknown): string | undefined {
    return typeof value === 'string' && value.trim() ? value.trim() : undefined;
}

function formatScheduleDate(value: string | undefined): string | undefined {
    if (!value) return undefined;
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format('YYYY/MM/DD') : undefined;
}

function normalizeAvatarUrl(value: unknown): string | undefined {
    if (typeof value !== 'string') return undefined;
    const trimmed = value.trim();
    if (!trimmed) return undefined;
    const markdownLink = trimmed.match(/^\[[^\]]*\]\((https?:\/\/[^)]+)\)$/);
    return markdownLink?.[1] ?? trimmed;
}

function resolveDictionaryValue(
    value: unknown,
    dictionary: Record<string, string> | undefined,
): string {
    if (value === null || value === undefined || value === '') return '-';
    if (typeof value === 'boolean') return value ? '是' : '否';
    const key = String(value);
    if (dictionary?.[key] !== undefined) return dictionary[key];
    if (typeof value === 'object') {
        try {
            return JSON.stringify(value);
        } catch {
            return key;
        }
    }
    return key;
}

export function buildQueryViewColumnWidthStorageKey(
    spaceId: string | null | undefined,
    viewId: string,
    entity: string,
) {
    return [
        COLUMN_WIDTH_STORAGE_PREFIX,
        String(spaceId ?? '').trim() || 'global',
        viewId,
        entity,
    ].join('.');
}

export function loadQueryViewColumnWidths(key: string): Record<string, number> {
    if (typeof window === 'undefined') return {};
    try {
        const value = JSON.parse(window.localStorage.getItem(key) ?? '{}');
        if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
        return Object.fromEntries(Object.entries(value).flatMap(([columnKey, width]) => (
            typeof width === 'number' && Number.isFinite(width)
                ? [[columnKey, Math.min(640, Math.max(80, Math.round(width)))]]
                : []
        )));
    } catch {
        return {};
    }
}

export function saveQueryViewColumnWidths(key: string, widths: Record<string, number>) {
    if (typeof window === 'undefined') return;
    window.localStorage.setItem(key, JSON.stringify(widths));
}

export function buildQueryViewDetailConfig(
    config: EntityViewConfig,
    columns: EntityColumnConfig,
): EntityViewConfig {
    return {
        ...config,
        columns: {
            ...columns,
            ...(config.columns?.fixedLeft !== undefined ? { fixedLeft: config.columns.fixedLeft.filter((key) => columns.visible.includes(key)) } : {}),
        },
        pageSize: config.pageSize ?? 20,
    };
}

export function toPersistedEntityViewConfig(config: EntityViewConfig) {
    return {
        filter: config.filter,
        sort: config.sort ?? [],
        groupBy: config.groupBy,
        columns: config.columns
            ? config.columns.order.filter((key) => config.columns?.visible.includes(key))
            : [],
        ...(config.columns?.fixedLeft !== undefined ? { fixedLeft: config.columns.fixedLeft } : {}),
        pageSize: config.pageSize ?? 20,
    };
}

export function queryEntityToFrontendEntity(entity: string): EntityKind | undefined {
    if (entity === 'project') return 'projects';
    if (entity === 'requirement') return 'requirements';
    if (entity === 'bug') return 'bugs';
    if (entity === 'feedback') return 'feedbacks';
    if (entity === 'mission' || entity === 'independent_task') return 'tasks';
    return undefined;
}

export function frontendEntityToQueryEntity(entity: EntityKind): 'project' | 'requirement' | 'bug' | 'mission' | 'feedback' {
    if (entity === 'feedbacks') return 'feedback';
    if (entity === 'tasks') return 'mission';
    if (entity === 'projects') return 'project';
    if (entity === 'requirements') return 'requirement';
    return 'bug';
}
