import type {
    EntityQueryRequest,
    EntityQueryResponse,
    EntityView,
    EntityViewContext,
    EntityViewPayload,
    EntityViewConfig,
    FilterCondition,
    FilterGroup,
} from '@/components/advanced-entity/advancedEntityTypes';
import { buildEntityViewStorageKey } from '@/components/advanced-entity/advancedEntityModel';
import type { Priority } from '@/types/requirementWorkflow';
import type {
    RequirementManagementRow,
    RequirementManagementStatus,
} from './requirementManagementTypes';

export type { RequirementManagementRow, RequirementManagementStatus } from './requirementManagementTypes';

export type RequirementViewPayload = EntityViewPayload;

export const MOCK_CURRENT_USER_ID = 'user-a';
export const MOCK_CURRENT_USER_NAME = 'sara-pm';

type MockViewActor = {
    userId: string;
    userName: string;
};

const MOCK_DELAY_MS = 120;

const PRIORITY_WEIGHT: Record<Priority, number> = {
    P0: 4,
    P1: 3,
    P2: 2,
    P3: 1,
};

const STATUS_LABELS: Record<RequirementManagementStatus, string> = {
    in_progress: '进行中',
    completed: '已完成',
    terminated: '已终止',
    suspended: '挂起',
};

const MOCK_REQUIREMENTS: RequirementManagementRow[] = [
    createRequirementRow({
        id: 'REQ-2401',
        title: '合约下单面板重构',
        projectName: '合约专项-Q3',
        status: 'in_progress',
        priority: 'P0',
        PM: 'sara-pm',
        PD: 'dora-pm',
        DEV: 'ken-dev',
        QC: 'nina-qc',
        updatedAt: 1761724800000,
        creatorId: 'user-a',
        participantIds: ['user-b', 'user-c'],
        watcherIds: ['user-d'],
        favoriteUserIds: ['user-a'],
    }),
    createRequirementRow({
        id: 'REQ-2402',
        title: '行情 K 线性能优化',
        projectName: '行情专项-SP11',
        status: 'in_progress',
        priority: 'P1',
        PM: 'mike-pm',
        PD: 'dora-pm',
        DEV: 'ivy-dev',
        QC: 'nina-qc',
        updatedAt: 1761638400000,
        creatorId: 'user-b',
        participantIds: ['user-a'],
        watcherIds: ['user-c'],
        favoriteUserIds: [],
    }),
    createRequirementRow({
        id: 'REQ-2403',
        title: '钱包提币风控规则',
        projectName: '风控加固-SP10',
        status: 'in_progress',
        priority: 'P0',
        PM: 'sara-pm',
        PD: 'will-pd',
        DEV: 'ken-dev',
        QC: 'zoe-qc',
        updatedAt: 1761552000000,
        creatorId: 'user-c',
        participantIds: ['user-a', 'user-b'],
        watcherIds: ['user-a'],
        favoriteUserIds: ['user-b'],
    }),
    createRequirementRow({
        id: 'REQ-2404',
        title: '现货撮合延迟监控',
        projectName: '现货优化-SP11',
        status: 'in_progress',
        priority: 'P1',
        PM: 'lina-pm',
        PD: 'dora-pm',
        DEV: 'zoran-dev',
        QC: 'nina-qc',
        updatedAt: 1761465600000,
        creatorId: 'user-d',
        participantIds: ['user-a'],
        watcherIds: [],
        favoriteUserIds: ['user-a'],
    }),
    createRequirementRow({
        id: 'REQ-2405',
        title: '跨业务线需求规划对齐',
        projectName: 'RD 度量看板',
        status: 'in_progress',
        priority: 'P2',
        PM: 'sara-pm',
        PD: 'will-pd',
        DEV: 'ivy-dev',
        QC: 'zoe-qc',
        updatedAt: 1761379200000,
        creatorId: 'user-a',
        participantIds: ['user-d'],
        watcherIds: ['user-b'],
        favoriteUserIds: [],
    }),
    createRequirementRow({
        id: 'REQ-2406',
        title: '宣发需求自动归档',
        projectName: '增长工具箱',
        status: 'completed',
        priority: 'P2',
        PM: 'mike-pm',
        PD: 'will-pd',
        DEV: 'zoran-dev',
        QC: 'nina-qc',
        updatedAt: 1761292800000,
        creatorId: 'user-e',
        participantIds: ['user-a'],
        watcherIds: ['user-a'],
        favoriteUserIds: [],
    }),
    createRequirementRow({
        id: 'REQ-2407',
        title: 'GATE-RD 全景视图',
        projectName: 'RD 度量看板',
        status: 'in_progress',
        priority: 'P3',
        PM: 'lina-pm',
        PD: 'dora-pm',
        DEV: 'ken-dev',
        QC: 'zoe-qc',
        updatedAt: 1761206400000,
        creatorId: 'user-b',
        participantIds: [],
        watcherIds: ['user-a'],
        favoriteUserIds: ['user-a'],
    }),
    createRequirementRow({
        id: 'REQ-2408',
        title: '账户安全二次验证',
        projectName: '安全加固-SP12',
        status: 'terminated',
        priority: 'P0',
        PM: 'sara-pm',
        PD: 'will-pd',
        DEV: 'ivy-dev',
        QC: 'nina-qc',
        updatedAt: 1761120000000,
        creatorId: 'user-c',
        participantIds: ['user-a'],
        watcherIds: [],
        favoriteUserIds: [],
    }),
];

export function queryRequirementRows(
    rows: RequirementManagementRow[],
    request: EntityQueryRequest,
): EntityQueryResponse<RequirementManagementRow> {
    const config = request.config ?? {};
    const currentUserId = request.currentUserId ?? MOCK_CURRENT_USER_ID;
    const page = Math.max(1, request.page ?? 1);
    const pageSize = Math.max(1, request.pageSize);
    const filteredByView = applyBaseView(rows, config.baseView, currentUserId);
    const keyword = String(config.keyword ?? '').trim().toLowerCase();
    const filteredByKeyword = keyword
        ? filteredByView.filter((row) => [
            row.id,
            row.title,
            row.projectName,
            row.PM,
            row.PD,
            row.DEV,
            row.QC,
        ].some((value) => value.toLowerCase().includes(keyword)))
        : filteredByView;
    const filtered = filteredByKeyword.filter((row) => matchFilterGroup(row, config.filter));
    const sorted = sortRows(filtered, config.sort);
    const start = (page - 1) * pageSize;
    const list = sorted.slice(start, start + pageSize);

    return {
        list,
        total: sorted.length,
        page,
        pageSize,
        hasMore: start + pageSize < sorted.length,
        groups: buildGroups(filtered, config.groupBy),
        summary: {
            all: filteredByView.length,
            processing: filteredByView.filter((row) => !['completed', 'terminated'].includes(row.status)).length,
            completed: filteredByView.filter((row) => row.status === 'completed').length,
            terminated: filteredByView.filter((row) => row.status === 'terminated').length,
        },
    };
}

export async function queryMockRequirements(
    request: EntityQueryRequest,
): Promise<EntityQueryResponse<RequirementManagementRow>> {
    await delay(MOCK_DELAY_MS);
    return queryRequirementRows(MOCK_REQUIREMENTS, request);
}

export async function fetchMockRequirementViews(context: EntityViewContext = {}) {
    await delay(MOCK_DELAY_MS);
    const actor = resolveMockViewActor(context);
    return loadCustomViews(context.spaceId, actor)
        .filter((view) => isViewVisibleToActor(view, actor.userId))
        .map((view) => decorateViewPermissions(view, actor.userId));
}

export async function createMockRequirementView(
    payload: RequirementViewPayload,
    context: EntityViewContext = {},
): Promise<EntityView> {
    await delay(MOCK_DELAY_MS);
    const actor = resolveMockViewActor(context);
    const now = Date.now();
    const spaceId = context.spaceId ?? payload.spaceId ?? undefined;
    const view: EntityView = {
        id: `view-${now}`,
        entity: 'requirements',
        spaceId,
        name: payload.name,
        visibility: payload.visibility,
        collaborators: payload.collaborators,
        config: payload.config,
        nav: payload.nav,
        ownerUserId: actor.userId,
        ownerName: actor.userName,
        createdAt: now,
        updatedAt: now,
        revision: 1,
    };
    const views = loadCustomViews(spaceId, actor);
    saveCustomViews(spaceId, [view, ...views]);
    return decorateViewPermissions(view, actor.userId);
}

export async function updateMockRequirementView(
    viewId: string,
    payload: Partial<RequirementViewPayload>,
    context: EntityViewContext = {},
): Promise<EntityView> {
    await delay(MOCK_DELAY_MS);
    const actor = resolveMockViewActor(context);
    const spaceId = context.spaceId ?? payload.spaceId ?? undefined;
    const views = loadCustomViews(spaceId, actor);
    const index = views.findIndex((view) => view.id === viewId);
    if (index < 0) {
        throw new Error('view_not_found');
    }
    const current = views[index];
    if (current.ownerUserId !== actor.userId) {
        throw new Error('仅视图所有人可以修改该视图');
    }
    const visibility = payload.visibility ?? current.visibility;
    const next: EntityView = {
        ...current,
        name: payload.name ?? current.name,
        visibility,
        collaborators: payload.collaborators ?? current.collaborators,
        config: payload.config ?? current.config,
        nav: payload.nav ?? {
            pinned: current.nav?.pinned ?? true,
            ...current.nav,
            scope: visibility === 'private' ? 'personal' : 'space',
        },
        updatedAt: Date.now(),
        revision: (current.revision ?? 0) + 1,
    };
    const updated = [...views];
    updated[index] = next;
    saveCustomViews(spaceId ?? current.spaceId, updated);
    return decorateViewPermissions(next, actor.userId);
}

export async function deleteMockRequirementView(
    viewId: string,
    context: EntityViewContext = {},
) {
    await delay(MOCK_DELAY_MS);
    const actor = resolveMockViewActor(context);
    const views = loadCustomViews(context.spaceId, actor);
    const target = views.find((view) => view.id === viewId);
    if (!target) return;
    if (target.ownerUserId !== actor.userId) {
        throw new Error('仅视图所有人可以删除该视图');
    }
    saveCustomViews(context.spaceId, views.filter((view) => view.id !== viewId));
}

function createRequirementRow(
    input: Omit<RequirementManagementRow, 'statusText'> & { statusText?: string },
): RequirementManagementRow {
    return {
        ...input,
        statusText: input.statusText ?? STATUS_LABELS[input.status],
    };
}

function applyBaseView(rows: RequirementManagementRow[], baseView: string | undefined, currentUserId: string) {
    switch (baseView) {
        case 'created':
            return rows.filter((row) => row.creatorId === currentUserId);
        case 'participating':
            return rows.filter((row) => row.participantIds.includes(currentUserId));
        case 'watching':
            return rows.filter((row) => row.watcherIds.includes(currentUserId));
        case 'favorite':
            return rows.filter((row) => row.favoriteUserIds.includes(currentUserId));
        case 'all':
        default:
            return rows;
    }
}

function matchFilterGroup(row: RequirementManagementRow, filter: FilterGroup | undefined): boolean {
    if (!filter || filter.children.length === 0) return true;
    const matches = filter.children.map((child) => child.type === 'group'
        ? matchFilterGroup(row, child)
        : matchCondition(row, child));
    return filter.logic === 'or' ? matches.some(Boolean) : matches.every(Boolean);
}

function matchCondition(row: RequirementManagementRow, condition: FilterCondition): boolean {
    const value = getRowFieldValue(row, condition.field);
    const target = condition.value;
    switch (condition.op) {
        case 'eq':
            return normalizePrimitive(value) === normalizePrimitive(target);
        case 'neq':
            return normalizePrimitive(value) !== normalizePrimitive(target);
        case 'in':
            return Array.isArray(target)
                ? target.map(normalizePrimitive).includes(normalizePrimitive(value))
                : false;
        case 'notIn':
            return Array.isArray(target)
                ? !target.map(normalizePrimitive).includes(normalizePrimitive(value))
                : true;
        case 'contains':
            return String(value ?? '').toLowerCase().includes(String(target ?? '').trim().toLowerCase());
        case 'notContains':
            return !String(value ?? '').toLowerCase().includes(String(target ?? '').trim().toLowerCase());
        case 'empty':
            return value == null || String(value).trim() === '';
        case 'notEmpty':
            return value != null && String(value).trim() !== '';
        case 'gt':
            return toComparableNumber(value) > toComparableNumber(target);
        case 'gte':
            return toComparableNumber(value) >= toComparableNumber(target);
        case 'lt':
            return toComparableNumber(value) < toComparableNumber(target);
        case 'lte':
            return toComparableNumber(value) <= toComparableNumber(target);
        case 'between':
            if (!Array.isArray(target) || target.length < 2) return true;
            return toComparableNumber(value) >= toComparableNumber(target[0])
                && toComparableNumber(value) <= toComparableNumber(target[1]);
        default:
            return true;
    }
}

function sortRows(rows: RequirementManagementRow[], sort: EntityViewConfig['sort']) {
    if (!sort || sort.length === 0) return [...rows];
    return [...rows].sort((left, right) => {
        for (const rule of sort) {
            const result = compareField(left, right, rule.field);
            if (result !== 0) return rule.order === 'asc' ? result : -result;
        }
        return 0;
    });
}

function compareField(left: RequirementManagementRow, right: RequirementManagementRow, field: string) {
    if (field === 'priority') {
        return PRIORITY_WEIGHT[left.priority] - PRIORITY_WEIGHT[right.priority];
    }
    const leftValue = getRowFieldValue(left, field);
    const rightValue = getRowFieldValue(right, field);
    if (typeof leftValue === 'number' && typeof rightValue === 'number') {
        return leftValue - rightValue;
    }
    return String(leftValue ?? '').localeCompare(String(rightValue ?? ''), 'zh-CN');
}

function buildGroups(rows: RequirementManagementRow[], groupBy: string[] | undefined) {
    const field = groupBy?.[0];
    if (!field) return undefined;
    const map = new Map<string, { key: string; value: unknown; count: number }>();
    for (const row of rows) {
        const value = getRowFieldValue(row, field) ?? null;
        const key = String(value ?? 'none');
        const current = map.get(key) ?? { key: field, value, count: 0 };
        current.count += 1;
        map.set(key, current);
    }
    return Array.from(map.values());
}

function getRowFieldValue(row: RequirementManagementRow, field: string): unknown {
    return row[field as keyof RequirementManagementRow];
}

function normalizePrimitive(value: unknown) {
    return String(value ?? '').trim();
}

function toComparableNumber(value: unknown) {
    if (value instanceof Date) return value.getTime();
    if (typeof value === 'number') return value;
    if (typeof value === 'string') {
        const numeric = Number(value);
        if (Number.isFinite(numeric)) return numeric;
        const time = Date.parse(value);
        if (Number.isFinite(time)) return time;
    }
    return 0;
}

function loadCustomViews(spaceId: string | null | undefined, actor: MockViewActor): EntityView[] {
    if (typeof window === 'undefined') return createDefaultRequirementViews(spaceId, actor);
    try {
        const raw = window.localStorage.getItem(buildEntityViewStorageKey('requirements', spaceId));
        if (raw == null) return createDefaultRequirementViews(spaceId, actor);
        const parsed = JSON.parse(raw);
        return Array.isArray(parsed)
            ? parsed.filter(isEntityView).map((view) => normalizeStoredView(view, spaceId, actor))
            : [];
    } catch {
        return createDefaultRequirementViews(spaceId, actor);
    }
}

function saveCustomViews(spaceId: string | null | undefined, views: EntityView[]) {
    if (typeof window === 'undefined') return;
    try {
        window.localStorage.setItem(buildEntityViewStorageKey('requirements', spaceId), JSON.stringify(views));
    } catch {
        // Keep mock UI usable even when localStorage is unavailable.
    }
}

function isEntityView(value: unknown): value is EntityView {
    return Boolean(value)
        && typeof value === 'object'
        && typeof (value as EntityView).id === 'string'
        && typeof (value as EntityView).name === 'string';
}

function resolveMockViewActor(context: EntityViewContext): MockViewActor {
    return {
        userId: context.currentUserId?.trim() || MOCK_CURRENT_USER_ID,
        userName: context.currentUserName?.trim() || MOCK_CURRENT_USER_NAME,
    };
}

function normalizeStoredView(
    view: EntityView,
    spaceId: string | null | undefined,
    actor: MockViewActor,
): EntityView {
    const ownerUserId = view.ownerUserId?.trim() || actor.userId;
    return {
        ...view,
        entity: 'requirements',
        spaceId: view.spaceId ?? spaceId ?? undefined,
        ownerUserId,
        ownerName: view.ownerName?.trim() || (ownerUserId === actor.userId ? actor.userName : ownerUserId),
    };
}

function decorateViewPermissions(view: EntityView, currentUserId: string): EntityView {
    const isOwner = view.ownerUserId === currentUserId;
    return {
        ...view,
        enableWrite: isOwner,
        editable: isOwner,
        deletable: isOwner,
        permissions: {
            canEdit: isOwner,
            canDelete: isOwner,
            canChangeVisibility: isOwner,
        },
    };
}

function isViewVisibleToActor(view: EntityView, currentUserId: string) {
    if (view.ownerUserId === currentUserId) return true;
    if (view.visibility === 'space') return true;
    if (view.visibility === 'specified') {
        return view.collaborators?.some((collaborator) => collaborator.id === currentUserId) === true;
    }
    return false;
}

function createDefaultRequirementViews(
    spaceId: string | null | undefined,
    actor: MockViewActor,
): EntityView[] {
    const definitions: Array<{
        id: string;
        name: string;
        visibility: EntityView['visibility'];
        ownerUserId: string;
        ownerName: string;
        createdAt: number;
        config: EntityViewConfig;
    }> = [
        {
            id: 'mock-view-my-open',
            name: '我的待处理需求',
            visibility: 'private',
            ownerUserId: actor.userId,
            ownerName: actor.userName,
            createdAt: Date.UTC(2026, 5, 29, 1, 8),
            config: {
                baseView: 'created',
                includeClosed: false,
                sort: [{ field: 'updatedAt', order: 'desc' }],
            },
        },
        {
            id: 'mock-view-my-watching-high-priority',
            name: '我关注的高优先级',
            visibility: 'private',
            ownerUserId: actor.userId,
            ownerName: actor.userName,
            createdAt: Date.UTC(2026, 5, 29, 1, 10),
            config: {
                baseView: 'watching',
                includeClosed: true,
                filter: {
                    type: 'group',
                    logic: 'and',
                    children: [{ type: 'condition', field: 'priority', op: 'in', value: ['P0', 'P1'] }],
                },
            },
        },
        {
            id: 'mock-view-my-in-progress',
            name: '进行中需求',
            visibility: 'private',
            ownerUserId: actor.userId,
            ownerName: actor.userName,
            createdAt: Date.UTC(2026, 5, 29, 1, 12),
            config: {
                includeClosed: true,
                filter: {
                    type: 'group',
                    logic: 'and',
                    children: [{ type: 'condition', field: 'status', op: 'eq', value: 'in_progress' }],
                },
            },
        },
        {
            id: 'mock-view-sprint',
            name: '本周冲刺',
            visibility: 'space',
            ownerUserId: actor.userId,
            ownerName: actor.userName,
            createdAt: Date.UTC(2026, 5, 28, 6, 20),
            config: {
                includeClosed: false,
                groupBy: ['status'],
                filter: {
                    type: 'group',
                    logic: 'and',
                    children: [{
                        type: 'condition',
                        field: 'status',
                        op: 'in',
                        value: ['in_progress'],
                    }],
                },
            },
        },
        {
            id: 'mock-view-rd-panorama',
            name: 'GATE-RD 全景视图',
            visibility: 'space',
            ownerUserId: 'user-b',
            ownerName: 'boen-PD',
            createdAt: Date.UTC(2026, 5, 27, 3, 5),
            config: {
                includeClosed: true,
                filter: {
                    type: 'group',
                    logic: 'and',
                    children: [{ type: 'condition', field: 'projectName', op: 'contains', value: 'RD' }],
                },
            },
        },
        {
            id: 'mock-view-cross-business',
            name: '跨业务线需求规划',
            visibility: 'space',
            ownerUserId: 'user-c',
            ownerName: 'Jovi-PD',
            createdAt: Date.UTC(2026, 5, 27, 3, 15),
            config: {
                includeClosed: false,
                sort: [{ field: 'priority', order: 'desc' }],
                filter: {
                    type: 'group',
                    logic: 'and',
                    children: [{ type: 'condition', field: 'priority', op: 'in', value: ['P0', 'P1'] }],
                },
            },
        },
    ];

    return definitions.map((definition) => ({
        ...definition,
        entity: 'requirements',
        spaceId: spaceId ?? undefined,
        nav: {
            pinned: true,
            scope: definition.visibility === 'private' ? 'personal' : 'space',
        },
        updatedAt: definition.createdAt,
        revision: 1,
    }));
}

function delay(ms: number) {
    return new Promise((resolve) => {
        globalThis.setTimeout(resolve, ms);
    });
}
