export const PROJECT_PARTICIPANT_ROLE_KEYS = [
    'PMO', 'PD', 'TO',
    'FE', 'BE', 'WBE', 'APP', 'ANDROID', 'ENGINE', 'RD', 'DEV',
    'QC', 'TST',
    'VISUAL', 'UXO', 'DESIGN', 'UI',
    'OPS', 'INFRA', 'CD', 'ONCALL',
    'HR', 'TS', 'HRBP',
    'API', 'BI', 'DBA', 'SEO', 'ASO', 'CONTENT',
] as const;

export type ProjectParticipantRoleKey = typeof PROJECT_PARTICIPANT_ROLE_KEYS[number];

const PROJECT_PARTICIPANT_ROLE_LABELS: Partial<Record<ProjectParticipantRoleKey, string>> = {
    ANDROID: 'Android',
    ENGINE: 'Engine',
};

export function getProjectParticipantRoleLabel(role: string) {
    return PROJECT_PARTICIPANT_ROLE_LABELS[role as ProjectParticipantRoleKey] ?? role;
}

export const PROJECT_PARTICIPANT_ROLE_OPTIONS = PROJECT_PARTICIPANT_ROLE_KEYS.map((role) => ({
    value: role,
    label: getProjectParticipantRoleLabel(role),
}));

export interface ParticipantRoleConfig<Role extends string = string> {
    role: Role;
    required: boolean;
}

export function isRequirementParticipantRoleRemovable(role: ParticipantRoleConfig | string, regularTemplate = false) {
    const roleKey = typeof role === 'string' ? role : role.role;
    return getParticipantRoleIdentity(roleKey) !== 'PD'
        && !(getParticipantRoleIdentity(roleKey) === 'PMO'
            && (regularTemplate || (typeof role !== 'string' && role.required)));
}

export function isTechnicalProjectType(projectType?: string | null) {
    const normalized = String(projectType ?? '').trim().toUpperCase();
    return normalized === 'TECH' || String(projectType ?? '').trim() === '技术立项项目';
}

export function getProjectParticipantRoles(projectType?: string | null): Array<ParticipantRoleConfig<ProjectParticipantRoleKey>> {
    return [
        { role: 'PMO', required: true },
        { role: 'PD', required: !isTechnicalProjectType(projectType) },
    ];
}

export const INITIAL_PROJECT_PARTICIPANT_ROLES = getProjectParticipantRoles();

export const REQUIREMENT_PARTICIPANT_ROLE_KEYS = [
    'PMO', 'PD', 'DEV', 'QC', 'UI', 'OPS', 'TS',
    'RD', 'TST', 'VISUAL', 'UXO', 'DESIGN',
    'INFRA', 'CD', 'ONCALL', 'HR', 'HRBP', 'SEO', 'ASO', 'CONTENT',
] as const;

export type RequirementParticipantRoleKey = typeof REQUIREMENT_PARTICIPANT_ROLE_KEYS[number];

const REQUIREMENT_PARTICIPANT_ROLE_LABELS: Record<string, string> = {
    PM: 'PMO',
    DEV: 'Dev',
};

export function getRequirementParticipantRoleLabel(role: string) {
    return REQUIREMENT_PARTICIPANT_ROLE_LABELS[role as RequirementParticipantRoleKey] ?? role;
}

const BASE_REQUIREMENT_PARTICIPANT_ROLES: Array<ParticipantRoleConfig<RequirementParticipantRoleKey>> = [
    { role: 'PMO', required: false },
    { role: 'PD', required: true },
    { role: 'DEV', required: false },
    { role: 'QC', required: false },
    { role: 'UI', required: false },
    { role: 'OPS', required: false },
    { role: 'TS', required: false },
];

export function findMissingRequiredRequirementParticipantRole(
    participants: Record<string, readonly string[] | undefined>,
    regularTemplate = false,
) {
    const populatedRoleIdentities = new Set(
        Object.entries(participants)
            .filter(([, userIds]) => userIds?.some(Boolean))
            .map(([roleKey]) => getParticipantRoleIdentity(roleKey)),
    );
    return getRequirementParticipantRoles(regularTemplate).find(({ role, required }) => (
        required && !populatedRoleIdentities.has(getParticipantRoleIdentity(role))
    ))?.role;
}

/** The backend resolves the environment's regular template; labels and keys may differ. */
export function isRegularRequirementTemplate(templateId?: string | null, regularTemplateId?: string | null) {
    return Boolean(templateId && regularTemplateId && templateId === regularTemplateId);
}

export function isTechnicalRequirementTemplate(templateName?: string | null) {
    return String(templateName ?? '').trim() === '技术需求';
}

export function getRequirementParticipantRoles(regularTemplate = false): Array<ParticipantRoleConfig<RequirementParticipantRoleKey>> {
    return BASE_REQUIREMENT_PARTICIPANT_ROLES.map((item) => ({
        ...item,
        required: item.required || (item.role === 'PMO' && regularTemplate),
    }));
}

export const INITIAL_REQUIREMENT_PARTICIPANT_ROLES = getRequirementParticipantRoles();

/** 新建需求时默认展示的角色；UI/OPS/TS 角色保留在可添加目录中，由用户按需手动添加。 */
export const INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES = INITIAL_REQUIREMENT_PARTICIPANT_ROLES.filter(
    ({ role }) => !(['UI', 'OPS', 'TS'].includes(role)),
);

export function getParticipantRoleIdentity(role: string) {
    const normalized = String(role ?? '').trim().toUpperCase();
    return normalized === 'PM' ? 'PMO' : normalized;
}

export function isLegacyPmRoleKey(role: string) {
    return String(role ?? '').trim().toUpperCase() === 'PM';
}

export function syncParticipantRoleRequirements<Role extends string>(
    currentRoles: Array<ParticipantRoleConfig<Role>>,
    baselineRoles: Array<ParticipantRoleConfig<Role>>,
) {
    const baselineByRole = new Map(baselineRoles.map((item) => [item.role, item]));
    const next = currentRoles.map((item) => ({
        ...item,
        required: baselineByRole.get(item.role)?.required ?? item.required,
    }));
    const currentRoleSet = new Set(next.map((item) => item.role));
    for (const item of baselineRoles) {
        if (item.required && !currentRoleSet.has(item.role)) {
            next.push({ ...item });
        }
    }
    return next;
}
