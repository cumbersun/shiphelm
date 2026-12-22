import assert from 'node:assert/strict';
import test from 'node:test';
import {
    canChangeEntityViewVisibility,
    filterEntityViews,
    filterPinnedEntityViews,
    getEntityViewScope,
    groupEntityViewsByScope,
    parseEntityViewCreateEntity,
    parseEntityViewEntityFilter,
    sortEntityViewsWithPinnedFirst,
} from './entityViewManagementModel.js';
import type { EntityView } from './advancedEntityTypes.js';

function createView(input: Pick<EntityView, 'id' | 'visibility' | 'ownerUserId' | 'createdAt'>): EntityView {
    return {
        entity: 'requirements',
        name: input.id,
        config: {},
        ...input,
    };
}

test('does not infer navigation scope from visibility when scope is absent', () => {
    const groups = groupEntityViewsByScope([
        createView({ id: 'space', visibility: 'space', ownerUserId: 'user-a', createdAt: 2 }),
        createView({ id: 'private', visibility: 'private', ownerUserId: 'user-a', createdAt: 1 }),
        createView({ id: 'specified', visibility: 'specified', ownerUserId: 'user-b', createdAt: 3 }),
    ]);

    assert.deepEqual(groups.personal.map((view) => view.id), []);
    assert.deepEqual(groups.space.map((view) => view.id), ['specified', 'space', 'private']);
});

test('uses the backend navigation scope when grouping views', () => {
    const personalView: EntityView = {
        ...createView({ id: 'personal-nav', visibility: 'space', ownerUserId: 'user-a', createdAt: 2 }),
        nav: { pinned: true, scope: 'personal' },
    };
    const spaceView: EntityView = {
        ...createView({ id: 'space-nav', visibility: 'private', ownerUserId: 'user-a', createdAt: 1 }),
        nav: { pinned: true, scope: 'space' },
    };

    const groups = groupEntityViewsByScope([personalView, spaceView]);

    assert.deepEqual(groups.personal.map((view) => view.id), ['personal-nav']);
    assert.deepEqual(groups.space.map((view) => view.id), ['space-nav']);
});

test('normalizes missing navigation scope to the space group', () => {
    assert.equal(
        getEntityViewScope(createView({
            id: 'legacy',
            visibility: 'private',
            ownerUserId: 'user-a',
            createdAt: 1,
        })),
        'space',
    );
});

test('filters views by entity, name and owner', () => {
    const projectView: EntityView = {
        ...createView({ id: 'project-view', visibility: 'space', ownerUserId: 'user-a', createdAt: 2 }),
        entity: 'projects',
        name: '项目冲刺',
        ownerName: 'Sara PM',
    };
    const bugView: EntityView = {
        ...createView({ id: 'bug-view', visibility: 'space', ownerUserId: 'user-b', createdAt: 1 }),
        entity: 'bugs',
        name: '线上缺陷',
        ownerName: 'Joi QC',
    };

    assert.deepEqual(filterEntityViews([projectView, bugView], 'sara').map((view) => view.id), ['project-view']);
    assert.deepEqual(filterEntityViews([projectView, bugView], '', 'bugs').map((view) => view.id), ['bug-view']);
    assert.deepEqual(filterEntityViews([projectView, bugView], '缺陷', 'bugs').map((view) => view.id), ['bug-view']);
});

test('sorts pinned views first using pinnedViews order, then unpinned by createdAt desc', () => {
    const views: EntityView[] = [
        { ...createView({ id: 'new-unpinned', visibility: 'space', ownerUserId: 'user-a', createdAt: 30 }), entity: 'requirements' },
        { ...createView({ id: 'pinned-b', visibility: 'space', ownerUserId: 'user-a', createdAt: 10 }), entity: 'requirements', isPinned: true },
        { ...createView({ id: 'pinned-a', visibility: 'space', ownerUserId: 'user-a', createdAt: 20 }), entity: 'requirements', isPinned: true },
        { ...createView({ id: 'old-unpinned', visibility: 'space', ownerUserId: 'user-a', createdAt: 5 }), entity: 'requirements' },
    ];
    const pinnedViews: EntityView[] = [
        views[2]!,
        views[1]!,
    ];

    assert.deepEqual(
        sortEntityViewsWithPinnedFirst(views, pinnedViews).map((view) => view.id),
        ['pinned-a', 'pinned-b', 'new-unpinned', 'old-unpinned'],
    );
});

test('filters pinned views by entity only, not by keyword or personal or space tab', () => {
    const personalPinned: EntityView = {
        ...createView({ id: 'personal-pinned', visibility: 'private', ownerUserId: 'user-a', createdAt: 2 }),
        entity: 'requirements',
        nav: { pinned: true, scope: 'personal' },
        isPinned: true,
    };
    const spacePinned: EntityView = {
        ...createView({ id: 'space-pinned', visibility: 'space', ownerUserId: 'user-b', createdAt: 1 }),
        entity: 'projects',
        nav: { pinned: true, scope: 'space' },
        isPinned: true,
    };

    assert.deepEqual(
        filterPinnedEntityViews([personalPinned, spacePinned], 'all').map((view) => view.id),
        ['personal-pinned', 'space-pinned'],
    );
    assert.deepEqual(
        filterPinnedEntityViews([personalPinned, spacePinned], 'projects').map((view) => view.id),
        ['space-pinned'],
    );
});

test('allows visibility changes only when enableWrite is true', () => {
    const view: EntityView = {
        ...createView({ id: 'mine', visibility: 'space', ownerUserId: 'user-a', createdAt: 1 }),
        enableWrite: true,
        permissions: {
            canEdit: false,
            canDelete: false,
            canChangeVisibility: false,
        },
    };

    assert.equal(canChangeEntityViewVisibility(view), true);
});

test('blocks visibility changes when enableWrite is false', () => {
    const view: EntityView = {
        ...createView({ id: 'managed', visibility: 'space', ownerUserId: 'user-a', createdAt: 1 }),
        enableWrite: false,
        permissions: {
            canEdit: true,
            canDelete: true,
            canChangeVisibility: true,
        },
    };

    assert.equal(canChangeEntityViewVisibility(view), false);
});

test('blocks visibility changes when enableWrite is absent', () => {
    const view = createView({ id: 'legacy', visibility: 'space', ownerUserId: 'user-a', createdAt: 1 });

    assert.equal(canChangeEntityViewVisibility(view), false);
});

test('parses entity filter from url search params', () => {
    assert.equal(parseEntityViewEntityFilter('requirements'), 'requirements');
    assert.equal(parseEntityViewEntityFilter('projects'), 'projects');
    assert.equal(parseEntityViewEntityFilter('bugs'), 'bugs');
    assert.equal(parseEntityViewEntityFilter('all'), 'all');
    assert.equal(parseEntityViewEntityFilter(null), 'all');
    assert.equal(parseEntityViewEntityFilter('invalid'), 'all');
});

test('defaults create entity to requirements when filter is all or missing', () => {
    assert.equal(parseEntityViewCreateEntity(null), 'requirements');
    assert.equal(parseEntityViewCreateEntity('all'), 'requirements');
    assert.equal(parseEntityViewCreateEntity('bugs'), 'bugs');
});
