import assert from 'node:assert/strict';
import test from 'node:test';
import {
    applyEntityViewConfigPatch,
    areEntityViewConfigsEqual,
    buildEntityListQueryKey,
    buildEntityViewStorageKey,
    canDeleteEntityView,
    canEditEntityView,
    canShowEntityViewSaveAction,
    clearEntityViewFilters,
    countFilterConditions,
    createDefaultEntityViewConfig,
    doesEntityViewConfigUseCurrentUser,
    ensureSelectOptionsForValues,
    getFilterConditionRenderIssue,
    fromCascaderValue,
    hasHierarchicalSelectOptions,
    isEntityListQueryReady,
    isReadOnlySharedEntityView,
    isRequestedEntityViewPending,
    mergeFilterConditionOptions,
    normalizeEntityFilter,
    normalizeEntityViewConfig,
    normalizeSelectOptions,
    omitEntityViewKeyword,
    resolveEntityListViews,
    shouldShowEntityViewUnsavedTag,
    toCascaderValue,
    updateFilterConditionValue,
} from './advancedEntityModel.js';
import type { EntityColumnDef, EntityViewConfig, FilterGroup, SelectOption } from './advancedEntityTypes.js';

type Row = { id: string; title: string };

const columns: EntityColumnDef<Row>[] = [
    { key: 'title', label: '标题', defaultVisible: true, width: 260 },
    { key: 'status', label: '状态', defaultVisible: true, width: 120 },
    { key: 'priority', label: '优先级', defaultVisible: false, width: 100 },
    { key: 'updatedAt', label: '更新时间', defaultVisible: true, width: 160 },
];

test('creates a default view config from column metadata', () => {
    const config = createDefaultEntityViewConfig(columns);

    assert.deepEqual(config.columns?.visible, ['title', 'status', 'updatedAt']);
    assert.deepEqual(config.columns?.order, ['title', 'status', 'priority', 'updatedAt']);
    assert.equal(config.columns?.widths.title, 260);
    assert.equal(config.pageSize, 20);
});

test('normalizes saved view config against known columns', () => {
    const config = normalizeEntityViewConfig({
        columns: {
            visible: ['priority', 'unknown', 'title', 'priority'],
            order: ['updatedAt', 'unknown', 'title'],
            widths: {
                title: 80,
                priority: 999,
                unknown: 300,
            },
            fixedLeft: ['title', 'unknown'],
        },
        pageSize: 1000,
    }, columns);

    assert.deepEqual(config.columns?.visible, ['priority', 'title']);
    assert.deepEqual(config.columns?.order, ['updatedAt', 'title', 'status', 'priority']);
    assert.equal(config.columns?.widths.title, 120);
    assert.equal(config.columns?.widths.priority, 480);
    assert.equal('unknown' in (config.columns?.widths ?? {}), false);
    assert.deepEqual(config.columns?.fixedLeft, ['title']);
    assert.equal(config.pageSize, 100);
});

test('uses saved filter dicts only for selected values missing from live options', () => {
    const options = mergeFilterConditionOptions([
        { value: 'project-a', label: '项目 A（新名称）' },
        {
            value: 'group-a',
            label: '项目组 A',
            children: [{ value: 'project-b', label: '项目 B（新名称）' }],
        },
    ], {
        value: ['project-a', 'project-b', 'project-c'],
        dicts: {
            'project-a': '项目 A（保存时名称）',
            'project-b': '项目 B（保存时名称）',
            'project-c': '项目 C',
            'unused-project': '不应展示',
        },
    });

    assert.deepEqual(options, [
        { value: 'project-a', label: '项目 A（新名称）' },
        {
            value: 'group-a',
            label: '项目组 A',
            children: [{ value: 'project-b', label: '项目 B（新名称）' }],
        },
        { value: 'project-c', label: '项目 C' },
    ]);
});

test('counts nested filter conditions only', () => {
    const filter: FilterGroup = {
        type: 'group',
        logic: 'and',
        children: [
            { type: 'condition', field: 'status', op: 'eq', value: 'in_progress' },
            {
                type: 'group',
                logic: 'or',
                children: [
                    { type: 'condition', field: 'priority', op: 'in', value: ['P0', 'P1'] },
                ],
            },
        ],
    };

    assert.equal(countFilterConditions(filter), 2);
    assert.equal(countFilterConditions(undefined), 0);
});

test('normalizes empty filters and clears all applied filter state', () => {
    const filter: FilterGroup = {
        type: 'group',
        logic: 'and',
        children: [{ type: 'condition', field: 'status', op: 'eq', value: 'in_progress' }],
    };
    const config: EntityViewConfig = {
        keyword: '保留搜索词',
        includeClosed: false,
        filter,
        sort: [{ field: 'updatedAt', order: 'desc' }],
    };

    assert.equal(normalizeEntityFilter({ type: 'group', logic: 'and', children: [] }), undefined);
    assert.equal(normalizeEntityFilter(filter), filter);
    assert.deepEqual(clearEntityViewFilters(config), {
        keyword: '保留搜索词',
        sort: [{ field: 'updatedAt', order: 'desc' }],
    });
});

test('merges list-owned column settings into the config saved by the view toolbar', () => {
    const filter: FilterGroup = {
        type: 'group',
        logic: 'and',
        children: [{ type: 'condition', field: 'status', op: 'eq', value: 'in_progress' }],
    };
    const original: EntityViewConfig = {
        baseView: 'all',
        filter,
        sort: [{ field: 'updatedAt', order: 'desc' }],
    };
    const columns = {
        visible: ['title', 'priority'],
        order: ['title', 'status', 'priority'],
        widths: { title: 320, status: 120, priority: 100 },
    };

    assert.deepEqual(applyEntityViewConfigPatch(original, { columns }), {
        baseView: 'all',
        filter,
        sort: [{ field: 'updatedAt', order: 'desc' }],
        columns,
    });
    assert.equal(original.columns, undefined);
});

test('excludes the temporary title keyword but keeps explicit filter conditions when saving a view', () => {
    const filter: FilterGroup = {
        type: 'group',
        logic: 'and',
        children: [{ type: 'condition', field: 'title', op: 'contains', value: '支付' }],
    };

    assert.deepEqual(omitEntityViewKeyword({
        keyword: '不会保存的工具栏搜索',
        filter,
        sort: [{ field: 'updatedAt', order: 'desc' }],
    }), {
        filter,
        sort: [{ field: 'updatedAt', order: 'desc' }],
    });
});

test('reports filter conditions that cannot be rendered by the current Schema', () => {
    const fields = [{
        key: 'status',
        label: '状态',
        type: 'enum' as const,
        operators: ['eq' as const],
    }];

    assert.equal(getFilterConditionRenderIssue({
        type: 'condition',
        field: 'legacy_status',
        op: 'eq',
        backendOperator: 'equals',
        value: 'pending',
    }, fields), '当前 Schema 中不存在字段“legacy_status”');
    assert.equal(getFilterConditionRenderIssue({
        type: 'condition',
        field: 'status',
        op: 'eq',
        backendOperator: 'legacy_equals',
        renderError: '后端操作符“legacy_equals”暂不受前端支持',
    }, fields), '后端操作符“legacy_equals”暂不受前端支持');
});

test('ensureSelectOptionsForValues keeps Gate selects stable when selected values are not loaded yet', () => {
    assert.deepEqual(
        ensureSelectOptionsForValues([{ value: 'open', label: '进行中' }], ['legacy-id']),
        [
            { value: 'open', label: '进行中' },
            { value: 'legacy-id', label: 'legacy-id' },
        ],
    );
});

test('converts hierarchical multi-select values to an in condition', () => {
    const selectedCondition = updateFilterConditionValue({
        type: 'condition',
        field: 'lead_business',
        op: 'eq',
    }, ['child-a', 'child-b'], [{
        value: 'parent',
        label: '一级神',
        children: [
            { value: 'child-a', label: '子业务线 A' },
            { value: 'child-b', label: '子业务线 B' },
        ],
    }]);

    assert.equal(selectedCondition.op, 'in');
    assert.deepEqual(selectedCondition.value, ['child-a', 'child-b']);
});

test('keeps selected remote labels when a new search response replaces the option page', () => {
    const selectedCondition = updateFilterConditionValue({
        type: 'condition',
        field: 'requirement',
        op: 'in',
    }, ['requirement-a'], [{ value: 'requirement-a', label: '需求 A' }]);

    assert.deepEqual(selectedCondition.dicts, { 'requirement-a': '需求 A' });
    assert.deepEqual(mergeFilterConditionOptions([
        { value: 'requirement-b', label: '需求 B' },
    ], selectedCondition), [
        { value: 'requirement-b', label: '需求 B' },
        { value: 'requirement-a', label: '需求 A' },
    ]);
});

test('prefers live option labels and removes label snapshots for deselected values', () => {
    const options = mergeFilterConditionOptions([{
        value: 'group-a',
        label: '需求组 A',
        children: [{ value: 'requirement-a', label: '需求 A（新名称）' }],
    }], {
        value: ['requirement-a', 'requirement-b'],
        dicts: {
            'requirement-a': '需求 A（旧名称）',
            'requirement-b': '需求 B',
        },
    });
    assert.deepEqual(options, [{
        value: 'group-a',
        label: '需求组 A',
        children: [{ value: 'requirement-a', label: '需求 A（新名称）' }],
    }, { value: 'requirement-b', label: '需求 B' }]);

    assert.deepEqual(updateFilterConditionValue({
        type: 'condition',
        field: 'requirement',
        op: 'in',
        value: ['requirement-a'],
        dicts: { 'requirement-a': '需求 A' },
    }, [], options), {
        type: 'condition',
        field: 'requirement',
        op: 'in',
        value: [],
    });
});

test('normalizeSelectOptions drops invalid entries and backfills missing labels', () => {
    assert.deepEqual(
        normalizeSelectOptions([
            { value: 'p1', label: 'P1' },
            { value: ' ', label: 'empty' },
            undefined as unknown as SelectOption,
            { value: 'p2', label: '' },
        ]),
        [
            { value: 'p1', label: 'P1' },
            { value: 'p2', label: 'p2' },
        ],
    );
});

test('compares view configs independent of object key insertion order', () => {
    const left: EntityViewConfig = {
        sort: [{ field: 'updatedAt', order: 'desc' }],
        columns: {
            visible: ['title'],
            order: ['title'],
            widths: { title: 260, status: 120 },
        },
    };
    const right: EntityViewConfig = {
        columns: {
            widths: { status: 120, title: 260 },
            order: ['title'],
            visible: ['title'],
        },
        sort: [{ order: 'desc', field: 'updatedAt' }],
    };

    assert.equal(areEntityViewConfigsEqual(left, right), true);
});

test('maps stored leaf IDs to cascader paths and back', () => {
    const options = [{
        value: 'business-a',
        label: '业务线 A',
        children: [
            { value: 'business-a-1', label: '业务线 A-1' },
            { value: 'business-a-2', label: '业务线 A-2' },
        ],
    }];

    assert.equal(hasHierarchicalSelectOptions(options), true);
    assert.deepEqual(toCascaderValue(options, 'business-a-2', false), ['business-a', 'business-a-2']);
    assert.deepEqual(toCascaderValue(options, ['business-a-1', 'business-a-2'], true), [
        ['business-a', 'business-a-1'],
        ['business-a', 'business-a-2'],
    ]);
    assert.deepEqual(toCascaderValue(options, ['business-a', 'business-a-1', 'business-a-2'], true), [
        ['business-a', 'business-a-1'],
        ['business-a', 'business-a-2'],
    ]);
    assert.equal(fromCascaderValue(['business-a', 'business-a-2'], false), 'business-a-2');
    assert.deepEqual(fromCascaderValue([
        ['business-a', 'business-a-1'],
        ['business-a', 'business-a-2'],
    ], true), ['business-a-1', 'business-a-2']);
    assert.deepEqual(fromCascaderValue([
        ['business-a', 'business-a-1'],
        ['business-a', 'business-a-2'],
    ], true, options), ['business-a-1', 'business-a-2', 'business-a']);
    assert.deepEqual(fromCascaderValue([
        ['business-a'],
    ], true, options), ['business-a', 'business-a-1', 'business-a-2']);
});
test('never persists nonselectable space IDs from hierarchical values', () => {
    const options = [{
        value: 'space-risk',
        label: 'Risk',
        nonSelectable: true,
        children: [{
            value: 'business-platform',
            label: 'Platform',
            children: [{ value: 'business-codriver', label: 'Codriver' }],
        }],
    }];

    const values = fromCascaderValue([['space-risk']], true, options);
    if (!Array.isArray(values)) throw new Error('expected multiple cascader values');
    assert.equal(values.includes('space-risk'), false);
    const leafValues = fromCascaderValue([['space-risk', 'business-platform', 'business-codriver']], true, options);
    if (!Array.isArray(leafValues)) throw new Error('expected leaf cascader values');
    assert.equal(leafValues.includes('space-risk'), false);
    assert.equal(leafValues.includes('business-codriver'), true);
});

test('builds space-scoped local storage key', () => {
    assert.equal(
        buildEntityViewStorageKey('requirements', ' space-1 '),
        'aicp.advanced-entity.views.v1.requirements.space-1',
    );
    assert.equal(
        buildEntityViewStorageKey('bugs', ''),
        'aicp.advanced-entity.views.v1.bugs.global',
    );
});

test('uses saved views as the full tab list with a default fallback', () => {
    const defaultView = {
        id: 'system-all',
        entity: 'requirements' as const,
        name: '全部需求',
        visibility: 'space' as const,
        config: {},
    };
    const savedView = {
        id: 'saved-a',
        entity: 'requirements' as const,
        name: '本周需求',
        visibility: 'private' as const,
        config: {},
    };

    assert.deepEqual(resolveEntityListViews([defaultView], [], {
        savedViewsReplaceSystemViews: true,
        savedViewsLoaded: false,
    }), []);
    assert.deepEqual(resolveEntityListViews([defaultView], [savedView], {
        savedViewsReplaceSystemViews: true,
        savedViewsLoaded: true,
    }), [savedView]);
    assert.deepEqual(resolveEntityListViews([defaultView], [], {
        savedViewsReplaceSystemViews: true,
        savedViewsLoaded: true,
    }), [defaultView]);
    assert.deepEqual(resolveEntityListViews([defaultView], [savedView], {
        savedViewsReplaceSystemViews: false,
        savedViewsLoaded: true,
    }), [defaultView, savedView]);
    assert.deepEqual(resolveEntityListViews([defaultView], [savedView], {
        showSavedViewsInList: false,
        savedViewsLoaded: true,
    }), [defaultView]);
});

test('uses backend view permissions to control edit actions without filtering the view', () => {
    const readOnlyView = {
        id: 'shared-view',
        entity: 'requirements' as const,
        name: '共享视图',
        visibility: 'space' as const,
        editable: true,
        deletable: true,
        permissions: {
            canEdit: false,
            canDelete: false,
            canChangeVisibility: false,
        },
        config: {},
    };

    assert.equal(canEditEntityView(readOnlyView), false);
    assert.equal(canDeleteEntityView(readOnlyView), false);
    assert.deepEqual(resolveEntityListViews([], [readOnlyView]), [readOnlyView]);
});

test('uses enableWrite as the primary save and delete permission', () => {
    const view = {
        id: 'backend-view',
        entity: 'requirements' as const,
        name: '接口视图',
        visibility: 'space' as const,
        config: {},
        permissions: {
            canEdit: true,
            canDelete: true,
            canChangeVisibility: true,
        },
    };

    assert.equal(canEditEntityView({ ...view, enableWrite: false }), false);
    assert.equal(canDeleteEntityView({ ...view, enableWrite: false }), false);
    assert.equal(canShowEntityViewSaveAction({ ...view, enableWrite: false }), false);
    assert.equal(canEditEntityView({ ...view, enableWrite: true }), true);
    assert.equal(canDeleteEntityView({ ...view, enableWrite: true }), true);
    assert.equal(canShowEntityViewSaveAction({ ...view, enableWrite: true }), true);
});

test('allows custom view actions when backend permissions are absent', () => {
    const view = {
        id: 'legacy-view',
        entity: 'requirements' as const,
        name: '旧视图',
        visibility: 'space' as const,
        config: {},
    };

    assert.equal(canEditEntityView(view), true);
    assert.equal(canDeleteEntityView(view), true);
    assert.equal(canEditEntityView({ ...view, isSystem: true }), false);
    assert.equal(canDeleteEntityView({ ...view, isSystem: true }), false);
});

test('hides the unsaved tag for all-content views', () => {
    const allContentView = {
        id: 'system-all',
        entity: 'requirements' as const,
        name: '全部需求',
        visibility: 'space' as const,
        isSystem: true,
        config: { baseView: 'all' as const },
    };
    const customView = {
        ...allContentView,
        id: 'custom-view',
        name: '自定义视图',
        isSystem: false,
        config: {},
    };

    assert.equal(shouldShowEntityViewUnsavedTag(allContentView, true), false);
    assert.equal(shouldShowEntityViewUnsavedTag(customView, true), true);
    assert.equal(shouldShowEntityViewUnsavedTag(customView, false), false);
});

test('allows save-as for all-content system views but hides it for mine and read-only shared views', () => {
    const allContentView = {
        id: 'system-view',
        entity: 'requirements' as const,
        name: '全部需求',
        visibility: 'space' as const,
        isSystem: true,
        editable: false,
        config: { baseView: 'all' as const },
    };
    const mineView = {
        ...allContentView,
        id: 'mine-view',
        name: '我参与的',
        config: { baseView: 'mine_participated' },
    };
    const readOnlySharedView = {
        ...allContentView,
        id: 'shared-view',
        name: '共享视图',
        isSystem: false,
        permissions: {
            canEdit: false,
            canDelete: false,
            canChangeVisibility: false,
        },
    };

    assert.equal(canShowEntityViewSaveAction(allContentView), true);
    assert.equal(canShowEntityViewSaveAction(mineView), false);
    assert.equal(canShowEntityViewSaveAction(readOnlySharedView), false);
});

test('identifies only read-only views shared by another user', () => {
    const sharedView = {
        id: 'shared-view',
        entity: 'requirements' as const,
        name: '共享视图',
        visibility: 'space' as const,
        ownerUserId: 'user-b',
        editable: false,
        config: {},
    };

    assert.equal(isReadOnlySharedEntityView(sharedView, 'user-a'), true);
    assert.equal(isReadOnlySharedEntityView({ ...sharedView, editable: true }, 'user-a'), false);
    assert.equal(isReadOnlySharedEntityView({ ...sharedView, ownerUserId: 'user-a' }, 'user-a'), false);
    assert.equal(isReadOnlySharedEntityView({ ...sharedView, isSystem: true }, 'user-a'), false);
});

test('waits only while a requested custom view is loading or being applied', () => {
    const systemView = {
        id: 'system-all',
        entity: 'requirements' as const,
        name: '全部需求',
        visibility: 'space' as const,
        config: {},
    };
    const customView = {
        ...systemView,
        id: 'custom-view',
        name: '本周需求',
    };
    const base = {
        requestedViewId: 'custom-view',
        systemViews: [systemView],
        customViews: [customView],
        activeViewId: 'system-all',
        configViewId: 'system-all',
    };

    assert.equal(isRequestedEntityViewPending({ ...base, customViews: [], viewsLoaded: false }), true);
    assert.equal(isRequestedEntityViewPending({ ...base, viewsLoaded: true }), true);
    assert.equal(isRequestedEntityViewPending({
        ...base,
        viewsLoaded: true,
        activeViewId: 'custom-view',
        configViewId: 'custom-view',
    }), false);
    assert.equal(isRequestedEntityViewPending({
        ...base,
        requestedViewId: null,
        viewsLoaded: false,
    }), false);
});

test('隐藏的缓存自定义视图不会阻塞默认需求查询', () => {
    const systemView = {
        id: 'system-all', entity: 'requirements' as const, name: '全部需求',
        visibility: 'space' as const, config: {},
    };
    const rememberedViewId = '7568758f-9ede-41b0-a7fe-2d112acfe101';
    const customViews = [{ ...systemView, id: rememberedViewId }];
    const allViews = resolveEntityListViews([systemView], customViews, {
        showSavedViewsInList: false,
        savedViewsLoaded: true,
    });
    for (const viewsLoaded of [false, true]) {
        const pending = isRequestedEntityViewPending({
            requestedViewId: rememberedViewId,
            systemViews: [systemView],
            customViews,
            viewsLoaded,
            activeViewId: allViews[0].id,
            configViewId: allViews[0].id,
            showSavedViewsInList: false,
        });
        assert.equal(isEntityListQueryReady({
            activeViewId: allViews[0].id,
            configViewId: allViews[0].id,
            requestedViewPending: pending,
        }), true);
    }
});

test('starts an entity query only after the active view config is synchronized', () => {
    assert.equal(isEntityListQueryReady({
        activeViewId: 'system-all',
        configViewId: '',
        requestedViewPending: false,
    }), false);
    assert.equal(isEntityListQueryReady({
        activeViewId: 'system-all',
        configViewId: 'system-all',
        requestedViewPending: false,
    }), true);
    assert.equal(isEntityListQueryReady({
        activeViewId: 'custom-view',
        configViewId: 'custom-view',
        requestedViewPending: true,
    }), false);
});

test('detects only view configurations that depend on the current user', () => {
    const fields = [
        { key: 'title', label: '标题', type: 'text' as const, operators: ['contains' as const] },
        { key: 'mine_created', label: '我创建的', type: 'mine' as const, operators: ['eq' as const] },
    ];

    assert.equal(doesEntityViewConfigUseCurrentUser({ baseView: 'all' }, fields), false);
    assert.equal(doesEntityViewConfigUseCurrentUser({ baseView: 'created' }, fields), true);
    assert.equal(doesEntityViewConfigUseCurrentUser({
        filter: {
            type: 'group',
            logic: 'and',
            children: [{ type: 'condition', field: 'mine_created', op: 'eq' }],
        },
    }, fields), true);
});

test('builds the same query key for semantically equal view configs', () => {
    const fields = [
        { key: 'title', label: '标题', type: 'text' as const, operators: ['contains' as const] },
    ];
    const base = {
        entity: 'requirements' as const,
        viewId: 'system-all',
        spaceId: 'space-a',
        page: 1,
        pageSize: 20,
        fields,
    };
    const firstKey = buildEntityListQueryKey({
        ...base,
        config: { keyword: '', sort: [{ field: 'created_at', order: 'desc' }] },
    });
    const secondKey = buildEntityListQueryKey({
        ...base,
        config: { sort: [{ order: 'desc', field: 'created_at' }], keyword: '' },
    });

    assert.equal(firstKey, secondKey);
    assert.notEqual(firstKey, buildEntityListQueryKey({
        ...base,
        config: { keyword: '', sort: [{ field: 'created_at', order: 'desc' }] },
        refreshKey: 1,
    }));
});


test('preserves explicit empty fixed columns while leaving legacy omission unset', () => {
    const columns = [{ key: 'title', label: 'Title', fixed: 'left' as const }];
    const layout = { visible: ['title'], order: ['title'], widths: {}, fixedLeft: [] };
    assert.deepEqual(normalizeEntityViewConfig({ columns: layout }, columns).columns?.fixedLeft, []);
    assert.equal(normalizeEntityViewConfig({ columns: { visible: ['title'], order: ['title'], widths: {} } }, columns).columns?.fixedLeft, undefined);
});
