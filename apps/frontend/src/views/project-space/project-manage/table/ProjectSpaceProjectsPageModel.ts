/**
 * @file src/views/project-space/project-manage/table/ProjectSpaceProjectsPageModel.ts
 * @module project-space/project-manage
 * @description 项目列表视图、状态、汇总指标与表格滚动的纯函数模型。
 * @owner miquel-fe
 */
import { formatEntityActiveDays } from '@/components/advanced-entity/entityActiveDays';
/** 列表页默认展示字段（Figma / 产品约定顺序）。 */
export { PROJECT_DEFAULT_VISIBLE_PRESET_KEYS } from '@/components/advanced-entity/queryListColumnDefaults';
import { PROJECT_DEFAULT_VISIBLE_PRESET_KEYS } from '@/components/advanced-entity/queryListColumnDefaults';

/** 内置项目列表列顺序；未列出的 schema 列排在末尾。 */
export const PROJECT_COLUMN_DISPLAY_ORDER = [
    ...PROJECT_DEFAULT_VISIBLE_PRESET_KEYS,
    'PDO',
    'TO',
    'QCO',
    'initiatorBusiness',
    'collaborationBusiness',
    'benefitAchievement',
] as const;

export type ProjectColumnPresetKey = (typeof PROJECT_COLUMN_DISPLAY_ORDER)[number];

export type ProjectBackendViewKey = 'all' | 'created' | 'participating' | 'watching';
export type ProjectListViewKey = ProjectBackendViewKey | 'mine' | 'recent' | 'archived';

export interface ProjectListUserIdentity {
    userId?: string;
    username?: string;
}

export interface ProjectListProjectLike {
    id: string;
    status?: string;
    ownerUserId?: string[];
    owners?: Array<{ id?: string; username?: string }>;
    memberUsernames?: string[];
    businessId?: string;
    leadBusinessId?: string;
    businessIds?: string[];
}

export interface ProjectSummaryStatsLike {
    totalProjects?: number;
    participantCount?: number;
    completedProjects?: number;
    myParticipatedProjects?: number;
}

function addIfPresent(values: Set<string>, value?: string | null) {
    const normalized = value?.trim();
    if (normalized) values.add(normalized);
}

function normalizeCurrentUser(currentUser?: string | ProjectListUserIdentity): ProjectListUserIdentity | undefined {
    if (!currentUser) return undefined;
    if (typeof currentUser === 'string') return { userId: currentUser };
    return currentUser;
}

export function isProjectMine(project: ProjectListProjectLike, currentUser?: ProjectListUserIdentity): boolean {
    const userId = currentUser?.userId?.trim();
    const username = currentUser?.username?.trim();
    if (!userId && !username) return false;

    if (userId && project.ownerUserId?.includes(userId)) return true;
    if (project.owners?.some((owner) => owner.id === userId || owner.username === username)) return true;
    if (username && project.memberUsernames?.includes(username)) return true;
    return false;
}

export function filterProjectsForView<T extends ProjectListProjectLike>(
    projects: T[],
    _view: ProjectListViewKey,
    _currentUser?: ProjectListUserIdentity,
): T[] {
    return projects;
}

export function getBackendProjectView(view: ProjectListViewKey): ProjectBackendViewKey {
    if (view === 'created' || view === 'participating' || view === 'watching') return view;
    if (view === 'mine') return 'participating';
    return 'all';
}

export function getProjectListTableScroll(availableBodyHeight: number) {
    return {
        x: 1640,
        y: Math.max(1, Math.floor(availableBodyHeight)),
    } as const;
}

export function shouldRenderProjectListFooter() {
    return false;
}

export function normalizeProjectStatus(status?: string | null): 'planning' | 'in_progress' | 'completed' | 'unknown' {
    const value = String(status ?? '').trim().toLowerCase();
    if (value === 'pending_approval' || value === 'approved' || value === 'todo' || value === 'planning' || value === 'design') return 'planning';
    if (value === 'executing' || value === 'verifying' || value === 'pending_closure' || value === 'pending_close' || value === 'doing' || value === 'in_progress' || value === 'implementation') return 'in_progress';
    if (value === 'closed' || value === 'cancelled' || value === 'terminated' || value === 'done' || value === 'completed') return 'completed';
    return 'unknown';
}

function resolveProjectListStatusLabel(
    rawStatus: string,
    normalized: ReturnType<typeof normalizeProjectStatus>,
    statusLabels?: Record<string, string>,
) {
    const fromEnum = statusLabels?.[rawStatus] ?? statusLabels?.[String(rawStatus).trim()];
    if (fromEnum) return fromEnum;
    if (normalized === 'completed') {
        if (rawStatus === 'done' || rawStatus === 'completed') return '完成';
        return rawStatus || '完成';
    }
    if (normalized === 'planning') return '规划';
    if (normalized === 'in_progress') return '执行';
    return rawStatus || '未知';
}

export function getProjectListStatusMeta(status?: string | null, statusLabels?: Record<string, string>) {
    const rawStatus = String(status ?? '').trim().toLowerCase();
    const normalized = normalizeProjectStatus(status);
    const label = resolveProjectListStatusLabel(rawStatus, normalized, statusLabels);
    if (normalized === 'completed') {
        return {
            key: normalized,
            label,
            subLabel: '已完成',
            className: 'border-slate-200 bg-slate-50 text-slate-500',
        };
    }
    if (normalized === 'planning') {
        return {
            key: normalized,
            label,
            subLabel: '未开始',
            className: 'border-emerald-100 bg-emerald-50 text-emerald-600',
        };
    }
    if (normalized === 'in_progress') {
        return {
            key: normalized,
            label,
            subLabel: '进行中',
            className: 'border-amber-100 bg-amber-50 text-amber-600',
        };
    }
    return {
        key: normalized,
        label,
        subLabel: '待确认',
        className: 'border-[var(--app-border)] bg-[var(--app-surface-alt)] text-[var(--app-text-muted)]',
    };
}

export type ProjectListTagPresentation =
    | { variant: 'status'; tone: 'success' | 'warning' | 'muted' }
    | { variant: 'priority'; tone: 'p0' | 'p2' };

/** Figma 6408:158731：项目状态胶囊按流程阶段使用绿、橙、蓝、灰语义色。 */
export function getProjectStatusTagPresentation(status?: string | null): ProjectListTagPresentation {
    const value = String(status ?? '').trim().toLowerCase();
    if (value === 'executing' || value === 'verifying' || value === 'doing' || value === 'in_progress' || value === 'implementation') {
        return { variant: 'status', tone: 'success' };
    }
    if (value === 'pending_approval' || value === 'pending_closure' || value === 'pending_close' || value === 'todo' || value === 'planning' || value === 'design') {
        return { variant: 'status', tone: 'warning' };
    }
    if (value === 'approved' || value === 'closed') {
        return { variant: 'priority', tone: 'p2' };
    }
    return { variant: 'status', tone: 'muted' };
}

/** Figma 6408:158731：健康度胶囊为偏离红、风险橙、正常绿、未知灰。 */
export function getProjectHealthTagPresentation(healthStatus?: string | null): ProjectListTagPresentation {
    const value = String(healthStatus ?? '').trim().toLowerCase();
    if (value === 'off_track' || value === 'offtrack' || value === 'critical') {
        return { variant: 'priority', tone: 'p0' };
    }
    if (value === 'at_risk' || value === 'risk') {
        return { variant: 'status', tone: 'warning' };
    }
    if (value === 'normal' || value === 'healthy') {
        return { variant: 'status', tone: 'success' };
    }
    return { variant: 'status', tone: 'muted' };
}

/**
 * 状态胶囊右侧的灰字：未开始 / 已进行 N 天。
 * 入参放宽到 number | string：项目管理页给的是秒级时间戳，视图页的行数据可能是 ISO 字符串。
 */
export function formatProjectActiveDays(project: {
    status?: string | null;
    createdAt?: number | string | null;
    updatedAt?: number | string | null;
}) {
    const status = getProjectListStatusMeta(project.status).key;
    if (status === 'completed' || status === 'unknown') return '';
    return formatEntityActiveDays(project, status === 'planning');
}

/** 项目等级 S/A/B/C 复用 P0/P1/P2/P3 的 Figma 色板。 */
export function getProjectLevelTagTone(projectLevel?: string | null): 'p0' | 'p1' | 'p2' | 'p3' {
    const value = String(projectLevel ?? '').trim().toUpperCase();
    if (value === 'S') return 'p0';
    if (value === 'A') return 'p1';
    if (value === 'B') return 'p2';
    return 'p3';
}

export function mapProjectSummaryStats(summary?: ProjectSummaryStatsLike) {
    return [
        { label: '总数', value: summary?.totalProjects ?? 0 },
        { label: '已完成', value: summary?.completedProjects ?? 0 },
        { label: '参与人员总数', value: summary?.participantCount ?? 0 },
        { label: '我参与的', value: summary?.myParticipatedProjects ?? 0 },
    ];
}

export function deriveProjectListStats(
    projects: ProjectListProjectLike[],
    currentUser?: string | ProjectListUserIdentity,
) {
    const participants = new Set<string>();

    projects.forEach((project) => {
        if (project.owners?.length) {
            project.owners.forEach((owner) => addIfPresent(participants, owner.username || owner.id));
        } else {
            project.ownerUserId?.forEach((id) => addIfPresent(participants, id));
        }
        project.memberUsernames?.forEach((name) => addIfPresent(participants, name));
    });

    const user = normalizeCurrentUser(currentUser);

    return {
        total: projects.length,
        done: projects.filter((project) => normalizeProjectStatus(project.status) === 'completed').length,
        participantTotal: participants.size,
        mine: projects.filter((project) => isProjectMine(project, user)).length,
    };
}
export interface ProjectListBusinessLike {
    id: string;
    name: string;
    children?: ProjectListBusinessLike[];
}

export function resolvePrimaryBusinessLabel(
    project: ProjectListProjectLike,
    businessLines: ProjectListBusinessLike[],
    options?: { excludeCollaboratorFallback?: boolean },
): string {
    const primaryBusinessId = project.businessId || project.leadBusinessId
        || (options?.excludeCollaboratorFallback ? undefined : project.businessIds?.[0]);
    if (!primaryBusinessId) return '暂无';

    const stack = businessLines.map((item) => ({ item, path: [item.name] }));
    while (stack.length > 0) {
        const current = stack.shift();
        if (!current) continue;
        if (current.item.id === primaryBusinessId) return current.path.join(' / ');
        current.item.children?.forEach((child) => {
            stack.push({ item: child, path: [...current.path, child.name] });
        });
    }

    return '暂无';
}

export function resolveCollaboratingBusinessLabels(
    project: ProjectListProjectLike,
    businessLines: ProjectListBusinessLike[],
): string[] {
    const collaboratorIds = (project.businessIds ?? []).filter(
        (id) => id !== project.businessId && id !== project.leadBusinessId,
    );
    if (collaboratorIds.length === 0) return [];

    const idToLabel = new Map<string, string>();
    const stack = businessLines.map((item) => ({ item, path: [item.name] }));
    while (stack.length > 0) {
        const current = stack.shift();
        if (!current) continue;
        idToLabel.set(current.item.id, current.path.join(' / '));
        current.item.children?.forEach((child) => {
            stack.push({ item: child, path: [...current.path, child.name] });
        });
    }

    return collaboratorIds.map((id) => idToLabel.get(id) ?? id);
}
