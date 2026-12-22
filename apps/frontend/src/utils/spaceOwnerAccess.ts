export function isOwnerOfSpace(
    user: { owner_space_ids?: readonly string[] } | null | undefined,
    spaceId: string | null | undefined,
): boolean {
    const normalizedSpaceId = spaceId?.trim();
    if (!normalizedSpaceId) return false;
    return user?.owner_space_ids?.some((id) => id.trim() === normalizedSpaceId) === true;
}

export type SpaceConfigurationAccess = 'none' | 'repository' | 'full';

export type SpaceManagementTab = 'business-lines' | 'groups' | 'templates';

export interface SpaceManagementVisibility {
    businessLines: 'full' | 'repository' | 'hidden';
    groups: boolean;
    templates: boolean;
}

type SpaceManagementUser = { is_super_admin?: boolean; owner_space_ids?: readonly string[] } | null | undefined;
type SpaceManagementSpace = { id?: string; is_space_admin?: boolean } | null | undefined;

export function getSpaceManagementVisibility(
    user: SpaceManagementUser,
    space: SpaceManagementSpace,
): SpaceManagementVisibility {
    if (user?.is_super_admin === true) {
        return { businessLines: 'full', groups: true, templates: true };
    }
    if (space?.is_space_admin === true) {
        return { businessLines: 'hidden', groups: true, templates: false };
    }
    if (isOwnerOfSpace(user, space?.id)) {
        return { businessLines: 'repository', groups: false, templates: false };
    }
    return { businessLines: 'hidden', groups: false, templates: false };
}

export function resolveSpaceManagementTab(
    requested: string | null,
    visibility: SpaceManagementVisibility,
): SpaceManagementTab | null {
    const allowed: SpaceManagementTab[] = [];
    if (visibility.businessLines !== 'hidden') allowed.push('business-lines');
    if (visibility.groups) allowed.push('groups');
    if (visibility.templates) allowed.push('templates');
    if (allowed.length === 0) return null;
    return allowed.includes(requested as SpaceManagementTab) ? requested as SpaceManagementTab : allowed[0];
}

export function getSpaceConfigurationAccess(
    user: { is_super_admin?: boolean; owner_space_ids?: readonly string[] } | null | undefined,
    space: { id?: string; is_space_admin?: boolean } | null | undefined,
): SpaceConfigurationAccess {
    if (user?.is_super_admin === true || space?.is_space_admin === true) return 'full';
    if (isOwnerOfSpace(user, space?.id)) return 'repository';
    return 'none';
}
