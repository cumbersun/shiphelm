export interface MineHubSkill {
    createdBy?: string;
    canEdit?: boolean;
}

export interface FavoritedHubSkill {
    isFavorited?: boolean;
}

export interface MineHubUser {
    userId?: string;
    user_key?: string;
    is_super_admin?: boolean;
}

export function isMineHubSkill(skill: MineHubSkill, user?: MineHubUser | null) {
    const createdBy = skill.createdBy?.trim();
    if (!createdBy) return false;
    return [user?.userId, user?.user_key]
        .map((value) => value?.trim())
        .filter(Boolean)
        .includes(createdBy);
}

export function isFavoritedHubSkill(skill: FavoritedHubSkill) {
    return skill.isFavorited === true;
}

export function shouldApplyHubCatalogFilters(hubTab: string) {
    return hubTab === 'all' || hubTab === 'mine' || hubTab === 'favorited';
}
