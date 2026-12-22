/**
 * @file src/views/project-space/project-manage/detail/ProjectDetailDrawerModel.ts
 * @module project-space/project-manage/detail
 * @description 项目详情抽屉布局、Tab 与成员/风险元数据纯函数
 * @owner miquel-fe
 */
import {
    REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH,
    REQUIREMENT_DETAIL_PREVIEW_NAVIGATION_RIGHT,
} from '@/views/requirement-lifecycle/requirementDetailPreview';

export type ProjectDetailStatus = 'TODO' | 'DOING' | 'DONE' | string | undefined;

/** 与需求详情抽屉宽度保持一致 */
export const PROJECT_DETAIL_DRAWER_WIDTH = REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH;
export const PROJECT_DETAIL_PREVIEW_NAVIGATION_RIGHT = REQUIREMENT_DETAIL_PREVIEW_NAVIGATION_RIGHT;
export type ProjectMemberType = 'OWNER' | 'PARTICIPANT' | 'WATCHER';

export const DEFAULT_PROJECT_DETAIL_TAB = 'overview';

/**
 * 项目抽屉全屏态。带 project 前缀与 requirementFullscreen / bugFullscreen 对齐：
 * 项目抽屉内可叠加需求预览，同一 URL 上会并存多个抽屉的全屏标记。
 */
export const PROJECT_FULLSCREEN_PARAM = 'projectFullscreen';

export function readProjectFullscreen(searchParams: URLSearchParams): boolean {
    return searchParams.get(PROJECT_FULLSCREEN_PARAM) === '1';
}

export function mergeProjectFullscreenParams(
    searchParams: URLSearchParams,
    fullscreen: boolean,
): URLSearchParams {
    const next = new URLSearchParams(searchParams);
    if (fullscreen) {
        next.set(PROJECT_FULLSCREEN_PARAM, '1');
    } else {
        next.delete(PROJECT_FULLSCREEN_PARAM);
    }
    return next;
}

/** 站内相对路径安全校验；非法路径返回空串。 */
export function safeProjectReturnPath(value: string | null | undefined): string {
    const path = value?.trim() ?? '';
    if (!path || !path.startsWith('/') || path.startsWith('//')) return '';
    return path;
}

const PROJECT_DETAIL_NAVIGATION_PARAM_KEYS = [
    'returnTo',
    'requirementId',
    'previewRequirementId',
    'previewId',
    'bugId',
    'workItemId',
    'comment',
    'parentComment',
] as const;

/** 构造项目详情跳转路径，并剥离预览/返回栈等不应继承的查询参数。 */
export function buildProjectDetailNavigationPath(
    projectId: string,
    searchParams?: URLSearchParams,
): string {
    const params = searchParams ? new URLSearchParams(searchParams) : new URLSearchParams();
    for (const key of PROJECT_DETAIL_NAVIGATION_PARAM_KEYS) {
        params.delete(key);
    }
    const suffix = params.toString() ? `?${params.toString()}` : '';
    return `/project-space/projects/${encodeURIComponent(projectId)}${suffix}`;
}

/** 在项目详情路径上附加 returnTo，供关闭时回到来源项目。 */
export function attachProjectReturnTo(targetPath: string, sourcePath: string): string {
    const [basePath, query = ''] = targetPath.split('?');
    const params = new URLSearchParams(query);
    const returnTo = safeProjectReturnPath(sourcePath);
    if (returnTo) params.set('returnTo', returnTo);
    const suffix = params.toString() ? `?${params.toString()}` : '';
    return `${basePath}${suffix}`;
}

export function getProjectDetailDrawerLayoutMeta(isFullscreen: boolean) {
    if (isFullscreen) {
        return {
            width: 'calc(100vw - 20px)',
            contentClassName: '',
        };
    }
    return {
        width: PROJECT_DETAIL_DRAWER_WIDTH,
        contentClassName: '',
    };
}

export interface ProjectDetailTabCount {
    requirements?: number;
    comments?: number;
}

function resolveProjectDetailStatusLabel(
    normalized: string,
    rawStatus: string,
    statusLabels?: Record<string, string>,
) {
    const fromEnum = statusLabels?.[normalized] ?? statusLabels?.[rawStatus.trim()];
    if (fromEnum) return fromEnum;
    if (normalized === 'done' || normalized === 'completed') return '完成';
    if (normalized === 'pending_approval' || normalized === 'pending' || normalized === 'todo' || normalized === 'planning' || normalized === 'design') return '待立项';
    if (normalized === 'approved') return '已立项';
    if (normalized === 'verifying') return '验证中';
    if (normalized === 'pending_closure' || normalized === 'pending_close') return '待结项';
    if (normalized === 'closed') return '已结项';
    if (normalized === 'cancelled') return '已取消';
    if (normalized === 'terminated') return '已终止';
    if (normalized === 'executing') return '执行中';
    if (normalized === 'doing' || normalized === 'in_progress' || normalized === 'implementation') return '执行';
    return rawStatus.trim() || '执行';
}

export function getProjectDetailStatusMeta(status: ProjectDetailStatus, statusLabels?: Record<string, string>) {
    const rawStatus = String(status ?? '');
    const normalized = rawStatus.trim().toLowerCase();
    const label = resolveProjectDetailStatusLabel(normalized, rawStatus, statusLabels);
    if (normalized === 'done' || normalized === 'completed') {
        return { label, basicLabel: label, className: 'border-slate-200 bg-slate-50 text-slate-500' };
    }
    if (normalized === 'pending_approval' || normalized === 'pending' || normalized === 'todo' || normalized === 'planning' || normalized === 'design') {
        return { label, basicLabel: label, className: 'border-orange-100 bg-orange-50 text-orange-600' };
    }
    if (normalized === 'approved') {
        return { label, basicLabel: label, className: 'border-blue-100 bg-blue-50 text-blue-600' };
    }
    if (normalized === 'verifying') {
        return { label, basicLabel: label, className: 'border-emerald-100 bg-emerald-50 text-emerald-600' };
    }
    if (normalized === 'pending_closure' || normalized === 'pending_close') {
        return { label, basicLabel: label, className: 'border-orange-100 bg-orange-50 text-orange-600' };
    }
    if (normalized === 'closed') {
        return { label, basicLabel: label, className: 'border-blue-100 bg-blue-50 text-blue-600' };
    }
    if (normalized === 'cancelled' || normalized === 'terminated') {
        return { label, basicLabel: label, className: 'border-slate-200 bg-slate-50 text-slate-500' };
    }
    return { label, basicLabel: label, className: 'border-amber-100 bg-amber-50 text-amber-600' };
}

export function formatProjectElapsedDays(project: { createdAt?: number; updatedAt?: number }, nowMs = Date.now()): string {
    const base = project.createdAt || project.updatedAt;
    if (!base || base <= 0) return '';
    const baseMs = base > 9999999999 ? base : base * 1000;
    const days = Math.max(0, Math.floor((nowMs - baseMs) / 86_400_000));
    return `已进行 ${days || 1} 天`;
}

export function buildProjectDetailTabs(counts: ProjectDetailTabCount = {}) {
    void counts;
    return [
        { key: 'overview', label: '概览' },
        { key: 'gantt', label: '甘特图' },
        { key: 'activity', label: '动态' },
        { key: 'related', label: '关联项' },
        { key: 'members', label: '成员' },
        { key: 'statistics', label: '统计' },
    ] as const;
}

export type ProjectDetailTabKey = ReturnType<typeof buildProjectDetailTabs>[number]['key'];

/** Gate primary Tabs：与详情顶栏 42px / gap-6 / 14px 文案对齐 */
export const PROJECT_DETAIL_PRIMARY_TAB_CLASS_NAMES = {
    list: 'gap-6',
    tab: '!px-0 !text-[14px]',
} as const;

export function valueOrPending(value?: string | number | null, placeholder = '待填'): string {
    if (value == null) return placeholder;
    const text = String(value).trim();
    return text || placeholder;
}

export interface ProjectMemberUserLike {
    id: string;
    userId: string;
    userKey?: string;
    username: string;
    avatarUrl?: string;
    department?: string;
    isPrimary?: boolean;
    joinedAt?: number;
    memberType?: string;
}

export interface ProjectMemberRoleLike {
    roleId?: string;
    roleKey: string;
    roleName?: string;
    memberType?: string;
    user?: ProjectMemberUserLike | null;
    users?: ProjectMemberUserLike[];
}

export interface NormalizedProjectMember {
    roleId?: string;
    roleKey: string;
    roleName?: string;
    user: ProjectMemberUserLike & { memberType: ProjectMemberType };
}

export function normalizeProjectMemberType(memberType?: string | null): ProjectMemberType {
    const value = String(memberType ?? '').trim().toUpperCase();
    if (value === 'OWNER' || value === 'WATCHER') return value;
    return 'PARTICIPANT';
}

/** 删除项目前的确认文案。已关联需求时禁止删除，需先手动解绑。 */
export function buildProjectDeleteConfirm({
    projectName,
    relatedRequirementCount,
    relatedProjectNames,
}: {
    projectName: string;
    relatedRequirementCount: number;
    relatedProjectNames: readonly string[];
}) {
    if (relatedRequirementCount > 0) {
        return {
            description: '当前项目已关联需求，请先手动解绑后再删除项目。',
            confirmDisabled: true,
        };
    }
    if (relatedProjectNames.length > 0) {
        return {
            description: `当前项目已被“${relatedProjectNames.join('、')}”关联，是否解除关联并删除项目？`,
            confirmDisabled: false,
        };
    }
    return {
        description: `确认删除“${projectName}”？删除后无法恢复。`,
        confirmDisabled: false,
    };
}

export function haveSameProjectMemberIds(currentIds: string[], nextIds: string[]): boolean {
    if (currentIds.length !== nextIds.length) return false;
    const sortedCurrentIds = [...currentIds].sort();
    const sortedNextIds = [...nextIds].sort();
    return sortedCurrentIds.every((userId, index) => userId === sortedNextIds[index]);
}

export function normalizeProjectMemberGroups(items?: ProjectMemberRoleLike[]) {
    const groups: Record<ProjectMemberType, NormalizedProjectMember[]> = {
        OWNER: [],
        PARTICIPANT: [],
        WATCHER: [],
    };
    (items ?? []).forEach((role) => {
        const users = role.user ? [role.user] : role.users ?? [];
        const roleMemberType = normalizeProjectMemberType(role.memberType);
        users.forEach((user) => {
            const memberType = user.memberType ? normalizeProjectMemberType(user.memberType) : roleMemberType;
            groups[memberType].push({
                roleId: role.roleId,
                roleKey: role.roleKey,
                roleName: role.roleName,
                user: { ...user, memberType },
            });
        });
    });
    return groups;
}
