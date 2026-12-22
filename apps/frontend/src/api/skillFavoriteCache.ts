export interface SkillFavoriteState {
    skillId: string;
    isFavorited: boolean;
    favoriteCount: number;
}

export function beginSkillFavoriteRequest(pending: Set<string>, skillId: string) {
    if (pending.has(skillId)) return false;
    pending.add(skillId);
    return true;
}

export function endSkillFavoriteRequest(pending: Set<string>, skillId: string) {
    pending.delete(skillId);
}

export function findSkillFavoriteState(
    value: unknown,
    skillId: string,
): Pick<SkillFavoriteState, 'isFavorited' | 'favoriteCount'> | null {
    if (Array.isArray(value)) {
        for (const item of value) {
            const match = findSkillFavoriteState(item, skillId);
            if (match) return match;
        }
        return null;
    }
    if (!value || typeof value !== 'object') return null;
    const record = value as Record<string, unknown>;
    if (
        (record.skillId === skillId || record.id === skillId)
        && typeof record.isFavorited === 'boolean'
        && typeof record.favoriteCount === 'number'
    ) {
        return { isFavorited: record.isFavorited, favoriteCount: record.favoriteCount };
    }
    for (const item of Object.values(record)) {
        const match = findSkillFavoriteState(item, skillId);
        if (match) return match;
    }
    return null;
}

export function restoreSkillFavoriteState<T>(current: T, snapshot: unknown, skillId: string): T {
    const previous = findSkillFavoriteState(snapshot, skillId);
    if (!previous) return current;
    return applySkillFavoriteState(current, { skillId, ...previous });
}

export function buildSkillFavoritePath(skillId: string, workItemId?: string) {
    const path = `/api/user/skill-favorites/${encodeURIComponent(skillId)}`;
    const normalizedWorkItemId = workItemId?.trim();
    if (!normalizedWorkItemId) return path;
    return `${path}?${new URLSearchParams({ workItemId: normalizedWorkItemId }).toString()}`;
}

export function optimisticFavoriteState(
    currentFavorited: boolean,
    currentCount: number,
    nextFavorited: boolean,
) {
    const delta = currentFavorited === nextFavorited ? 0 : nextFavorited ? 1 : -1;
    return {
        isFavorited: nextFavorited,
        favoriteCount: Math.max(0, currentCount + delta),
    };
}

function isMatchingSkill(value: Record<string, unknown>, skillId: string) {
    return value.skillId === skillId
        || (
            value.id === skillId
            && ('favoriteCount' in value || 'isFavorited' in value)
        );
}

export function applySkillFavoriteState<T>(value: T, state: SkillFavoriteState): T {
    if (Array.isArray(value)) {
        return value.map((item) => applySkillFavoriteState(item, state)) as T;
    }
    if (!value || typeof value !== 'object') return value;

    const record = value as Record<string, unknown>;
    const next = Object.fromEntries(
        Object.entries(record).map(([key, item]) => [key, applySkillFavoriteState(item, state)]),
    );
    if (isMatchingSkill(record, state.skillId)) {
        next.isFavorited = state.isFavorited;
        next.favoriteCount = state.favoriteCount;
    }
    return next as T;
}
