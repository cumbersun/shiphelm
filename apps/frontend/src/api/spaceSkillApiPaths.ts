export function spaceSkillsBase(spaceId: string) {
    return `/api/spaces/${encodeURIComponent(spaceId)}/skill-management/skills`;
}

export function skillDetailPath(skillId: string, spaceId?: string | null) {
    const encodedSkillId = encodeURIComponent(skillId);
    const normalizedSpaceId = (spaceId || '').trim();
    if (normalizedSpaceId) {
        return `${spaceSkillsBase(normalizedSpaceId)}/${encodedSkillId}`;
    }
    return `/api/skill-management/skills/${encodedSkillId}`;
}

export function shouldRetrySkillDetailQuery() {
    return false;
}
