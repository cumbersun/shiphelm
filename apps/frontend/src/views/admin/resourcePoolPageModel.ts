import type {
    ResourcePoolBusinessRef,
    ResourcePoolBusinessOption,
    ResourcePoolGroupDimension,
    ResourcePoolModuleOption,
    ResourcePoolPeopleGroup,
    ResourcePoolPeopleResponse,
    ResourcePoolPerson,
} from '@/api/resourcePoolApi';
import type { CascaderOption } from '@/ui/CascaderSelect';

export type ResourcePoolModulePickerOption = {
    value: string;
    label: string;
    description?: string;
    group?: string;
};

export type ResourcePoolRow =
    | { kind: 'person'; key: string; person: ResourcePoolPerson; groupKeys: string[]; groupNames: string[] }
    | { kind: 'group'; key: string; name: string; level: number; count: number; collapsible: boolean; ancestorGroupKeys: string[] };

function businessOptionsWithinSpace(items: ResourcePoolBusinessOption[]): CascaderOption[] {
    return items.filter((item) => !item.parentId).map((root) => ({
        value: root.id,
        label: root.name,
        children: items
            .filter((item) => item.parentId === root.id)
            .map((child) => ({ value: child.id, label: child.name })),
    }));
}

export function retainResourcePoolBusinessIdsHiddenFromOptions(
    selectedIds: readonly string[],
    optionTree: readonly CascaderOption[],
    currentIds: readonly string[],
): string[] {
    const visible = new Set<string>();
    const walk = (items: readonly CascaderOption[]) => {
        for (const item of items) {
            const value = String(item.value);
            if (!value.startsWith('space:')) visible.add(value);
            if (item.children) walk(item.children);
        }
    };
    walk(optionTree);
    const hidden = currentIds.filter((id) => !visible.has(id));
    const chosen = selectedIds.filter((id) => visible.has(id));
    return [...chosen, ...hidden.filter((id) => !chosen.includes(id))];
}

export function buildResourcePoolBusinessCascaderOptions(items: ResourcePoolBusinessOption[]): CascaderOption[] {
    const bySpace = new Map<string, { name: string; businesses: ResourcePoolBusinessOption[] }>();
    const unscoped: ResourcePoolBusinessOption[] = [];

    for (const item of items) {
        if (!item.spaceId) {
            unscoped.push(item);
            continue;
        }
        const current = bySpace.get(item.spaceId) ?? { name: item.spaceName ?? '', businesses: [] };
        current.businesses.push(item);
        bySpace.set(item.spaceId, current);
    }

    const spaces: CascaderOption[] = Array.from(bySpace.entries()).map(([spaceId, space]) => ({
        value: `space:${spaceId}`,
        label: space.name || '未命名空间',
        nonSelectable: true,
        children: businessOptionsWithinSpace(space.businesses),
    }));

    return [...spaces, ...businessOptionsWithinSpace(unscoped)];
}

function businessDisplayPaths(
    business: ResourcePoolBusinessRef,
    optionsById: Map<string, ResourcePoolBusinessOption[]>,
): string[] {
    const matches = optionsById.get(business.id) ?? [];
    if (matches.length === 0) {
        const path = business.parentId
            ? `${business.topLevelName ?? ''} / ${business.name}`.replace(/^ \/ /, '')
            : business.name;
        return [path];
    }

    return Array.from(new Set(matches.map((match) => {
        const parent = match.parentId
            ? optionsById.get(match.parentId)?.[0]?.name
            : undefined;
        const businessPath = parent ? `${parent} / ${match.name}` : match.name;
        return match.spaceName ? `${match.spaceName} / ${businessPath}` : businessPath;
    })));
}

export function buildResourcePoolModulePickerOptions(
    modules: ResourcePoolModuleOption[],
    businesses: ResourcePoolBusinessRef[],
    businessOptions: ResourcePoolBusinessOption[] = [],
): ResourcePoolModulePickerOption[] {
    const selectedBusinessIds = new Set(businesses.map((business) => business.id));
    const businessNames = new Map(businesses.map((business) => [business.id, business.name]));
    const optionsById = new Map<string, ResourcePoolBusinessOption[]>();
    for (const business of businessOptions) {
        const matches = optionsById.get(business.id) ?? [];
        matches.push(business);
        optionsById.set(business.id, matches);
    }
    const displayPathsByBusinessId = new Map(businesses.map((business) => [
        business.id,
        businessDisplayPaths(business, optionsById),
    ]));
    const groupModules = businesses.length > 1
        || businessOptions.some((option) => selectedBusinessIds.has(option.id) && Boolean(option.spaceName))
        || Array.from(displayPathsByBusinessId.values()).some((paths) => paths.length > 1);

    return modules
        .filter((module) => selectedBusinessIds.has(module.businessId))
        .map((module) => {
            const paths = displayPathsByBusinessId.get(module.businessId);
            const businessPath = paths?.length ? paths.join(' · ') : businessNames.get(module.businessId);
            const option = {
                value: module.id,
                label: module.name,
                description: businessPath ? `${businessPath} / ${module.name}` : module.name,
            };
            const group = groupModules
                ? businessPath
                : undefined;
            return group ? { ...option, group } : option;
        });
}

export function filterCollapsedResourcePoolRows(
    rows: ResourcePoolRow[],
    collapsedGroupKeys: ReadonlySet<string>,
): ResourcePoolRow[] {
    if (collapsedGroupKeys.size === 0) return rows;
    return rows.filter((row) => {
        const ancestors = row.kind === 'group' ? row.ancestorGroupKeys : row.groupKeys;
        return !ancestors.some((groupKey) => collapsedGroupKeys.has(groupKey));
    });
}

export function getCollapsedResourcePoolGroupKeys(
    rows: ResourcePoolRow[],
    expandedGroupKeys: ReadonlySet<string>,
): Set<string> {
    return new Set(rows.flatMap((row) => (
        row.kind === 'group' && row.collapsible && !expandedGroupKeys.has(row.key) ? [row.key] : []
    )));
}

export function toggleResourcePoolGroupExpansion(
    rows: ResourcePoolRow[],
    expandedGroupKeys: ReadonlySet<string>,
    groupKey: string,
): Set<string> {
    const group = rows.find((row): row is Extract<ResourcePoolRow, { kind: 'group' }> => row.kind === 'group' && row.key === groupKey);
    const next = new Set(expandedGroupKeys);
    if (!group?.collapsible) return next;

    const removeExpandedSubtree = (rootKey: string) => {
        for (const row of rows) {
            if (row.kind === 'group' && (row.key === rootKey || row.ancestorGroupKeys.includes(rootKey))) {
                next.delete(row.key);
            }
        }
    };

    if (next.has(groupKey)) {
        removeExpandedSubtree(groupKey);
        return next;
    }

    const parentGroupKey = group.ancestorGroupKeys[group.ancestorGroupKeys.length - 1];
    for (const sibling of rows) {
        if (sibling.kind !== 'group' || sibling.level !== group.level || sibling.key === groupKey) continue;
        const siblingParentGroupKey = sibling.ancestorGroupKeys[sibling.ancestorGroupKeys.length - 1];
        if (siblingParentGroupKey === parentGroupKey) removeExpandedSubtree(sibling.key);
    }
    next.add(groupKey);
    return next;
}

function personRowKey(groupPath: string[], userId: string) {
    return `person:${JSON.stringify([...groupPath, userId])}`;
}

function groupRowKey(groupPath: string[]) {
    return `group:${JSON.stringify(groupPath)}`;
}

function businessGroupsWithUnassignedLast(groups: ResourcePoolPeopleGroup[]) {
    const assigned: ResourcePoolPeopleGroup[] = [];
    const unassigned: ResourcePoolPeopleGroup[] = [];
    for (const group of groups) {
        if (group.name === '无业务线' || group.name === '未分配业务线') unassigned.push(group);
        else assigned.push(group);
    }
    return unassigned.length > 0 ? [...assigned, ...unassigned] : groups;
}

function roleGroupsWithUnassignedLast(groups: ResourcePoolPeopleGroup[]) {
    const assigned: ResourcePoolPeopleGroup[] = [];
    const unassigned: ResourcePoolPeopleGroup[] = [];
    for (const group of groups) {
        if (group.key === '') unassigned.push(group);
        else assigned.push(group);
    }
    return unassigned.length > 0 ? [...assigned, ...unassigned] : groups;
}

function appendPeople(
    rows: ResourcePoolRow[],
    seenRowKeys: Set<string>,
    people: ResourcePoolPerson[],
    groupPath: string[],
) {
    for (const person of people) {
        const key = personRowKey(groupPath, person.userId);
        if (seenRowKeys.has(key)) continue;
        seenRowKeys.add(key);
        rows.push({
            kind: 'person',
            key,
            person,
            groupKeys: groupPath.map((_, index) => groupRowKey(groupPath.slice(0, index + 1))),
            groupNames: groupPath,
        });
    }
}

/** Flatten API groups while keeping each person's row identity scoped to its group path. */
export function flattenResourcePoolGroups(
    groups: ResourcePoolPeopleGroup[],
    collapsedGroupKeys: ReadonlySet<string> = new Set(),
    groupBy: ResourcePoolGroupDimension[] = [],
): ResourcePoolRow[] {
    const rows: ResourcePoolRow[] = [];
    const seenRowKeys = new Set<string>();

    const appendGroups = (siblingGroups: ResourcePoolPeopleGroup[], parentPath: string[], level: number) => {
        const orderedGroups = groupBy[level] === 'business'
            ? businessGroupsWithUnassignedLast(siblingGroups)
            : groupBy[level] === 'role'
                ? roleGroupsWithUnassignedLast(siblingGroups)
                : siblingGroups;

        for (const group of orderedGroups) {
            const groupPath = [...parentPath, group.key];
            const groupKey = groupRowKey(groupPath);
            if (!seenRowKeys.has(groupKey)) {
                seenRowKeys.add(groupKey);
                rows.push({
                    kind: 'group',
                    key: groupKey,
                    name: group.name,
                    level,
                    count: 0,
                    collapsible: false,
                    ancestorGroupKeys: groupPath.slice(0, -1).map((_, index, ancestors) => groupRowKey(ancestors.slice(0, index + 1))),
                });
            }

            appendGroups(group.children ?? [], groupPath, level + 1);
            appendPeople(rows, seenRowKeys, group.people ?? [], groupPath);
        }
    };

    appendGroups(groups, [], 0);

    const groupsByKey = new Map(
        rows.filter((row): row is Extract<ResourcePoolRow, { kind: 'group' }> => row.kind === 'group')
            .map((row) => [row.key, row]),
    );
    for (const row of rows) {
        if (row.kind === 'group') {
            for (const ancestorKey of row.ancestorGroupKeys) {
                const ancestor = groupsByKey.get(ancestorKey);
                if (ancestor) ancestor.collapsible = true;
            }
            continue;
        }

        for (const groupKey of row.groupKeys) {
            const group = groupsByKey.get(groupKey);
            if (!group) continue;
            group.count += 1;
            group.collapsible = true;
        }
    }

    return filterCollapsedResourcePoolRows(rows, collapsedGroupKeys);
}

/** Ungrouped mode shows one row per local account, even if an API response repeats it. */
export function buildResourcePoolRows(
    response: ResourcePoolPeopleResponse | undefined,
    groupBy: ResourcePoolGroupDimension[],
    collapsedGroupKeys: ReadonlySet<string> = new Set(),
): ResourcePoolRow[] {
    if (groupBy.length > 0) return flattenResourcePoolGroups(response?.groups ?? [], collapsedGroupKeys, groupBy);

    const rows: ResourcePoolRow[] = [];
    const seenUserIds = new Set<string>();
    for (const person of response?.list ?? []) {
        if (seenUserIds.has(person.userId)) continue;
        seenUserIds.add(person.userId);
        rows.push({ kind: 'person', key: personRowKey([], person.userId), person, groupKeys: [], groupNames: [] });
    }
    return rows;
}
