export interface TemplateSkillOptionSource {
    id?: string;
    skillId?: string;
    skillKey?: string;
    name?: string;
    displayName?: string;
    visibility?: string;
}

export interface TemplateSelectableSkill {
    id: string;
    skillKey: string;
    name: string;
    displayName: string;
    visibility?: string;
}

export function normalizeTemplateSkillOptions(skills: TemplateSkillOptionSource[] | null | undefined): TemplateSelectableSkill[] {
    return (skills ?? []).flatMap((skill) => {
        const id = String(skill.skillId ?? skill.id ?? '').trim();
        const skillKey = String(skill.skillKey ?? '').trim();
        if (!id || !skillKey) return [];
        const name = String(skill.name ?? '').trim();
        const displayName = String(skill.displayName ?? '').trim();
        return [{
            id,
            skillKey,
            name,
            displayName,
            visibility: skill.visibility,
        }];
    });
}

export function templateSkillOptions(skills: TemplateSkillOptionSource[] | null | undefined): TemplateSelectableSkill[] {
    return normalizeTemplateSkillOptions(skills);
}

export function templateSkillVisibilityLabel(visibility?: string | null) {
    switch (visibility) {
        case 'PRIVATE':
            return '个人级';
        case 'USERS_GRANTS':
            return '个人级';
        case 'PUBLIC':
            return '组织级';
        default:
            return '';
    }
}
