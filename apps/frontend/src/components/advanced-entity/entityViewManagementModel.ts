import type { EntityKind, EntityView, ViewNavConfig } from './advancedEntityTypes';

export type EntityViewGroups = {
    personal: EntityView[];
    space: EntityView[];
};

export type EntityViewEntityFilter = EntityView['entity'] | 'all';
export type EntityViewScope = ViewNavConfig['scope'];

export const ENTITY_VIEW_ENTITY_FILTER_VALUES: EntityViewEntityFilter[] = [
    'all',
    'projects',
    'requirements',
    'bugs',
    'feedbacks',
    'tasks',
];

export function parseEntityViewEntityFilter(value: string | null | undefined): EntityViewEntityFilter {
    if (value && ENTITY_VIEW_ENTITY_FILTER_VALUES.includes(value as EntityViewEntityFilter)) {
        return value as EntityViewEntityFilter;
    }
    return 'all';
}

export function parseEntityViewCreateEntity(value: string | null | undefined): EntityKind {
    const filter = parseEntityViewEntityFilter(value);
    return filter === 'all' ? 'requirements' : filter;
}

export function filterEntityViews(
    views: EntityView[],
    keyword: string,
    entity: EntityViewEntityFilter = 'all',
): EntityView[] {
    const normalizedKeyword = keyword.trim().toLocaleLowerCase();
    return views.filter((view) => {
        if (entity !== 'all' && view.entity !== entity) return false;
        if (!normalizedKeyword) return true;
        return [view.name, view.ownerName, view.ownerUserId]
            .filter(Boolean)
            .some((value) => value?.toLocaleLowerCase().includes(normalizedKeyword));
    });
}

export function filterPinnedEntityViews(
    views: EntityView[],
    entity: EntityViewEntityFilter = 'all',
): EntityView[] {
    if (entity === 'all') return views;
    return views.filter((view) => view.entity === entity);
}

export function sortEntityViewsWithPinnedFirst(
    views: EntityView[],
    pinnedViews: EntityView[],
): EntityView[] {
    const pinnedOrder = new Map(pinnedViews.map((view, index) => [view.id, index]));
    const pinned: EntityView[] = [];
    const unpinned: EntityView[] = [];

    views.forEach((view) => {
        if (pinnedOrder.has(view.id)) {
            pinned.push(view);
        } else {
            unpinned.push(view);
        }
    });

    pinned.sort((left, right) => (pinnedOrder.get(left.id) ?? 0) - (pinnedOrder.get(right.id) ?? 0));
    unpinned.sort((left, right) => (right.createdAt ?? 0) - (left.createdAt ?? 0));

    return [...pinned, ...unpinned];
}

export function groupEntityViewsByScope(views: EntityView[]): EntityViewGroups {
    const sorted = [...views].sort((left, right) => (right.createdAt ?? 0) - (left.createdAt ?? 0));
    const isPersonal = (view: EntityView) => getEntityViewScope(view) === 'personal';
    return {
        personal: sorted.filter(isPersonal),
        space: sorted.filter((view) => !isPersonal(view)),
    };
}

export function getEntityViewScope(view: EntityView): EntityViewScope {
    return view.nav?.scope === 'personal' ? 'personal' : 'space';
}

export function canChangeEntityViewVisibility(view: EntityView): boolean {
    return view.enableWrite === true;
}

export function getEntityViewVisibilityLabel(visibility: EntityView['visibility']): string {
    switch (visibility) {
        case 'private':
            return '仅创建者可见';
        case 'space':
            return '空间成员可见';
        case 'specified':
            return '指定用户可见';
        default:
            return visibility;
    }
}
