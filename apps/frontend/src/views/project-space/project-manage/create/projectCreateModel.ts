/**
 * @file src/views/project-space/project-manage/create/projectCreateModel.ts
 * @module project-space/project-manage
 * @description 新建项目 V5 表单字段、必填条件与后端创建请求的兼容边界。
 * @owner miquel-fe
 */
import dayjs, { type Dayjs } from 'dayjs';
import type { CreateProjectInput, CreateProjectMember } from '@/api/requirementApi';
import {
    hasProjectOwnerPmoMember,
    PROJECT_CORE_MEMBER_ROLE_KEYS,
    toSingleProjectPmoUserIds,
} from '../projectRoleCatalog';

/** 新建项目固定状态：待立项，页面不可改。 */
export const PROJECT_CREATE_DEFAULT_STATUS = 'pending_approval';

/** 新建项目默认类型：业务改善型。 */
export const PROJECT_CREATE_DEFAULT_TYPE = 'improvement';

/** 新建项目默认等级：A。 */
export const PROJECT_CREATE_DEFAULT_LEVEL = 'A';

export const PROJECT_CREATE_FIELD_NAMES = [
    'name',
    'description',
    'status',
    'projectType',
    'projectLevel',
    'tags',
    'attachments',
    'coreParticipants',
    'approvalDate',
    'milestone',
    'leadBusinessId',
    'collaborationBusinessIds',
    'relatedProjectIds',
] as const;

export const PROJECT_DESCRIPTION_TEMPLATE = [
    '<p><strong>背景</strong></p>',
    '<p><br></p>',
    '<p><strong>目标</strong></p>',
    '<p><br></p>',
].join('');

export type ProjectCreateAttachmentRef = { id: string };

export interface ProjectCreateFormValues {
    name: string;
    description?: string;
    status?: string;
    projectType?: string;
    projectLevel?: string;
    tags?: string[];
    attachments?: ProjectCreateAttachmentRef[];
    coreParticipants?: Partial<Record<(typeof PROJECT_CORE_MEMBER_ROLE_KEYS)[number], string[]>>;
    approvalDate?: Dayjs;
    milestone?: string;
    leadBusinessId?: string;
    collaborationBusinessIds?: string[];
    relatedProjectIds?: string[];
}

export function canSubmitProjectCreate(
    values: Pick<
        ProjectCreateFormValues,
        'name' | 'projectType' | 'projectLevel' | 'coreParticipants'
    >,
) {
    return Boolean(
        values.name.trim()
        && values.projectType?.trim()
        && values.projectLevel?.trim()
        && hasProjectOwnerPmoMember(values.coreParticipants?.PMO),
    );
}

/** 新建侧栏立项时间展示；兼容 Dayjs / Date / 可解析字符串，避免选中后回填空白。 */
export function formatProjectCreateApprovalDate(value?: Dayjs | Date | string | null) {
    if (value == null || value === '') return '待填';
    const date = dayjs.isDayjs(value) ? value : dayjs(value);
    return date.isValid() ? date.format('YYYY-MM-DD') : '待填';
}

export function buildProjectCreatePayload(
    values: ProjectCreateFormValues,
    spaceId?: string,
): CreateProjectInput {
    const coreParticipants = values.coreParticipants ?? {};
    const members: CreateProjectMember[] = PROJECT_CORE_MEMBER_ROLE_KEYS.flatMap((roleKey) => {
        const users = roleKey === 'PMO'
            ? toSingleProjectPmoUserIds(coreParticipants[roleKey])
            : (coreParticipants[roleKey] ?? []).map((userId) => userId.trim()).filter(Boolean);
        return users.length ? [{ roleKey, memberType: 'OWNER' as const, users }] : [];
    });
    const ownerUserIds = toSingleProjectPmoUserIds(coreParticipants.PMO);
    const leadBusinessId = values.leadBusinessId?.trim();
    const collaborationBusinessIds = (values.collaborationBusinessIds ?? [])
        .map((id) => id.trim())
        .filter(Boolean);
    const relatedProjectIds = (values.relatedProjectIds ?? [])
        .map((id) => id.trim())
        .filter(Boolean);
    const milestone = values.milestone?.trim();

    return {
        name: values.name.trim(),
        description: values.description?.trim(),
        status: PROJECT_CREATE_DEFAULT_STATUS,
        projectType: values.projectType?.trim(),
        projectLevel: values.projectLevel?.trim(),
        tags: values.tags,
        spaceId,
        members,
        ...(ownerUserIds.length ? { ownerUserId: ownerUserIds } : {}),
        ...(leadBusinessId ? { leadBusinessId } : {}),
        ...(collaborationBusinessIds.length ? { businessIds: collaborationBusinessIds } : {}),
        ...(relatedProjectIds.length ? { relatedProjectIds } : {}),
        ...(milestone ? { milestone } : {}),
        ...(values.approvalDate?.isValid() ? { approvalDate: values.approvalDate.unix() } : {}),
    };
}
