/**
 * @file src/views/project-space/project-manage/detail/detailFormModel.ts
 * @module project-space/project-manage/detail
 * @description 项目详情表单常量、类型与值映射
 * @owner miquel-fe
 */
import dayjs, { type Dayjs } from 'dayjs';
import type { Project } from '@/api/requirementApi';
import { normalizeProjectEditStatus } from '../projectEnumModel';
import { getProjectDetailStatusMeta } from './ProjectDetailDrawerModel';

export const USERS_PAGE_SIZE = 20;
export const COMMENT_PAGE_SIZE = 20;

export const PROJECT_SOURCE_LABELS: Record<string, string> = {
    PRODUCT: '产品发起',
    TECH_DEBT: '技术债清理',
    TEMPORARY: '临时发起',
    OKR: 'OKR 拆解',
};

export const PROJECT_SOURCE_OPTIONS = Object.entries(PROJECT_SOURCE_LABELS).map(([value, label]) => ({ value, label }));

export const PROJECT_NAME_LIMIT = 100;
export const PROJECT_BUSINESS_GOAL_LIMIT = 200;
export const PROJECT_POSITIONING_LIMIT = 100;
export const PROJECT_BENEFIT_ACHIEVEMENT_LIMIT = 100;

export interface ProjectDetailFormValues {
    name?: string;
    projectType?: string;
    projectSource?: string;
    projectLevel?: string;
    healthStatus?: string;
    progressDescription?: string;
    status?: string;
    leadBusinessId?: string;
    initiatingBusinessId?: string;
    collaborationBusinessIds?: string[];
    businessGoal?: string;
    positioning?: string;
    benefitAchievement?: string;
    isClosed?: boolean;
    plannedDeliveryDate?: Dayjs;
    plannedClosedDate?: Dayjs;
    approvalDate?: Dayjs;
    milestone?: string;
    background?: string;
    includeScope?: string;
    excludeScope?: string;
}

export type ProjectDetailEditKey = keyof ProjectDetailFormValues | 'scope';

export function formatDateTime(value?: number | string | null) {
    if (!value) return '—';
    if (typeof value === 'number') {
        return dayjs(value > 9999999999 ? value : value * 1000).format('YYYY-MM-DD HH:mm');
    }
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format('YYYY-MM-DD HH:mm') : '—';
}

export function formatDate(value?: number | string | null) {
    if (!value) return '待填';
    if (typeof value === 'number') {
        return dayjs(value > 9999999999 ? value : value * 1000).format('YYYY-MM-DD');
    }
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format('YYYY-MM-DD') : String(value);
}

export function formatCommentTime(ts?: number): string {
    if (!ts) return '';
    const d = dayjs(ts > 9999999999 ? ts : ts * 1000);
    const now = dayjs();
    const diffMins = now.diff(d, 'minute');
    if (diffMins < 1) return '刚刚';
    if (diffMins < 60) return `${diffMins} 分钟前`;
    const diffHours = now.diff(d, 'hour');
    if (diffHours < 24) return `${diffHours} 小时前`;
    if (d.isSame(now, 'year')) return d.format('MM-DD HH:mm');
    return d.format('YYYY-MM-DD HH:mm');
}

export function toDateMs(value?: number | string | null) {
    if (!value) return null;
    if (typeof value === 'number') return value > 9999999999 ? value : value * 1000;
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.valueOf() : null;
}

export function toDayjs(value?: number | string | null) {
    const ms = toDateMs(value);
    return ms ? dayjs(ms) : undefined;
}

function trimOptionalString(value?: string | null): string | undefined {
    const trimmed = value?.trim();
    return trimmed ? trimmed : undefined;
}

function projectDateToUnix(value?: number | null): number | null {
    if (value == null) return null;
    return value > 9999999999 ? Math.floor(value / 1000) : value;
}

function formDateToUnix(value?: Dayjs): number | null {
    return value ? value.unix() : null;
}

function sameStringArray(a?: string[], b?: string[]): boolean {
    const left = [...(a ?? [])].sort();
    const right = [...(b ?? [])].sort();
    return left.length === right.length && left.every((item, index) => item === right[index]);
}

function projectIsClosed(project: Project): boolean {
    return project.projectClosed ?? (
        Boolean(project.closedDate) || getProjectDetailStatusMeta(project.status).label === '完成'
    );
}

/** 根据编辑字段构建 PATCH；若无变化返回 null，调用方应跳过请求。 */
export function buildProjectDetailFieldPatch(
    project: Project,
    values: ProjectDetailFormValues,
    fieldNames: Array<keyof ProjectDetailFormValues>,
    // 秒级时间戳；只有切到「已立项」时用到，留参数是为了让测试能给定值
    now: number = dayjs().unix(),
): Partial<Project> | null {
    const patch: Partial<Project> = {};
    const names = new Set(fieldNames);

    if (names.has('name')) {
        const next = values.name?.trim() || project.name;
        if (next !== project.name) patch.name = next;
    }
    if (names.has('projectType') && values.projectType !== project.projectType) {
        patch.projectType = values.projectType;
    }
    if (names.has('projectSource') && values.projectSource !== project.projectSource) {
        patch.projectSource = values.projectSource;
    }
    if (names.has('projectLevel') && values.projectLevel !== project.projectLevel) {
        patch.projectLevel = values.projectLevel;
    }
    if (names.has('healthStatus') && values.healthStatus !== project.healthStatus) {
        patch.healthStatus = values.healthStatus;
    }
    if (names.has('progressDescription')) {
        const next = trimOptionalString(values.progressDescription);
        const current = trimOptionalString(project.progressDescription);
        if (next !== current) patch.progressDescription = next;
    }
    if (names.has('status')) {
        const next = values.status;
        const current = normalizeProjectEditStatus(project.status);
        if (next !== current && next !== undefined) {
            patch.status = next;
            // 切到「已立项」时把立项时间打成当前时间，跟 status 走同一个 PATCH；
            // 有旧值也覆盖（产品定的），只在状态真的变了时触发
            if (next === 'approved') patch.approvalDate = now;
        }
    }
    if (names.has('leadBusinessId') && values.leadBusinessId !== project.leadBusinessId) {
        patch.leadBusinessId = values.leadBusinessId;
    }
    if (names.has('initiatingBusinessId')) {
        const next = values.initiatingBusinessId ?? '';
        const current = project.businessId ?? '';
        if (next !== current) patch.businessId = next;
    }
    if (names.has('collaborationBusinessIds')) {
        const next = values.collaborationBusinessIds ?? [];
        const current = project.businessIds ?? [];
        if (!sameStringArray(next, current)) patch.businessIds = next;
    }
    if (names.has('businessGoal')) {
        const next = trimOptionalString(values.businessGoal);
        const current = trimOptionalString(project.businessGoal);
        if (next !== current) patch.businessGoal = next;
    }
    if (names.has('positioning')) {
        const next = trimOptionalString(values.positioning);
        const current = trimOptionalString(project.positioning);
        if (next !== current) patch.positioning = next;
    }
    if (names.has('benefitAchievement')) {
        const next = trimOptionalString(values.benefitAchievement);
        const current = trimOptionalString(project.benefitAchievement);
        if (next !== current) patch.benefitAchievement = next;
    }
    if (names.has('isClosed')) {
        const next = Boolean(values.isClosed);
        if (next !== projectIsClosed(project)) patch.projectClosed = next;
    }
    if (names.has('plannedDeliveryDate')) {
        const next = formDateToUnix(values.plannedDeliveryDate);
        const current = projectDateToUnix(project.plannedDeliveryDate);
        if (next !== current) patch.plannedDeliveryDate = next;
    }
    if (names.has('plannedClosedDate')) {
        const next = formDateToUnix(values.plannedClosedDate);
        const current = projectDateToUnix(project.plannedClosedDate);
        if (next !== current) patch.plannedClosedDate = next;
    }
    if (names.has('approvalDate')) {
        const next = formDateToUnix(values.approvalDate);
        const current = projectDateToUnix(project.approvalDate);
        if (next !== current) patch.approvalDate = next;
    }
    if (names.has('milestone')) {
        // 空字符串必须进入 PATCH，后端据此移除 extra.milestone；undefined 会被 JSON 序列化丢弃。
        const next = values.milestone?.trim() ?? '';
        const current = project.milestone?.trim() ?? '';
        if (next !== current) patch.milestone = next;
    }
    if (names.has('background')) {
        const next = trimOptionalString(values.background);
        const current = trimOptionalString(project.background || project.description);
        if (next !== current) patch.background = next;
    }
    if (names.has('includeScope')) {
        const next = trimOptionalString(values.includeScope);
        const current = trimOptionalString(project.includeScope || project.scope);
        if (next !== current) patch.includeScope = next;
    }
    if (names.has('excludeScope')) {
        const next = trimOptionalString(values.excludeScope);
        const current = trimOptionalString(project.excludeScope);
        if (next !== current) patch.excludeScope = next;
    }

    return Object.keys(patch).length > 0 ? patch : null;
}

/** 过滤 PATCH 中相对当前项目未变化的字段；若全部未变返回 null。 */
export function pickChangedProjectPatch(project: Project, patch: Partial<Project>): Partial<Project> | null {
    const changed: Partial<Project> = {};

    if ('name' in patch) {
        const next = trimOptionalString(patch.name);
        if (next && next !== project.name) changed.name = next;
    }
    if ('milestone' in patch) {
        // 空串表示清空里程碑，后端按指针字段识别，不能转成 undefined 丢掉
        const next = patch.milestone?.trim() ?? '';
        if (next !== (project.milestone?.trim() ?? '')) changed.milestone = next;
    }
    if ('healthStatus' in patch && patch.healthStatus !== project.healthStatus) {
        changed.healthStatus = patch.healthStatus;
    }
    if ('benefitAchievement' in patch) {
        const next = trimOptionalString(patch.benefitAchievement);
        const current = trimOptionalString(project.benefitAchievement);
        if (next !== current) changed.benefitAchievement = next;
    }
    if ('relatedProjectIds' in patch) {
        const next = patch.relatedProjectIds ?? [];
        const current = project.relatedProjectIds ?? [];
        if (!sameStringArray(next, current)) changed.relatedProjectIds = next;
    }

    return Object.keys(changed).length > 0 ? changed : null;
}

export function projectToDetailFormValues(project: Project): ProjectDetailFormValues {
    const primaryBusinessId = project.leadBusinessId;
    const initiatingBusinessId = project.businessId;
    const collaborationBusinessIds = project.businessIds ?? [];

    return {
        name: project.name,
        projectType: project.projectType,
        projectSource: project.projectSource,
        projectLevel: project.projectLevel,
        healthStatus: project.healthStatus,
        progressDescription: project.progressDescription,
        status: normalizeProjectEditStatus(project.status),
        leadBusinessId: primaryBusinessId,
        initiatingBusinessId,
        collaborationBusinessIds,
        businessGoal: project.businessGoal,
        positioning: project.positioning,
        benefitAchievement: project.benefitAchievement,
        isClosed: project.projectClosed ?? (Boolean(project.closedDate) || getProjectDetailStatusMeta(project.status).label === '完成'),
        plannedDeliveryDate: toDayjs(project.plannedDeliveryDate),
        plannedClosedDate: toDayjs(project.plannedClosedDate),
        approvalDate: toDayjs(project.approvalDate),
        milestone: project.milestone,
        background: project.background || project.description,
        includeScope: project.includeScope || project.scope,
        excludeScope: project.excludeScope,
    };
}
