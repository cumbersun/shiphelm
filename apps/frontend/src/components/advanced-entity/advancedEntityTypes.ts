/**
 * @file src/components/advanced-entity/advancedEntityTypes.ts
 * @module query-views
 * @description 视图管理共享类型与交互支持。
 * @owner Steve-Tools-FE, black-fe, totoro-wbe
 */
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
import type { ReactNode } from 'react';

export type EntityKind = 'projects' | 'requirements' | 'bugs' | 'tasks' | 'feedbacks';

export type FieldValueType = 'text' | 'enum' | 'user' | 'mine' | 'date' | 'number' | 'boolean' | 'relation' | 'other';

export type FilterOperator =
    | 'any'
    | 'none'
    | 'all'
    | 'eq'
    | 'neq'
    | 'in'
    | 'notIn'
    | 'containsAll'
    | 'notContainsAll'
    | 'setEquals'
    | 'contains'
    | 'notContains'
    | 'empty'
    | 'notEmpty'
    | 'gt'
    | 'gte'
    | 'lt'
    | 'lte'
    | 'between';

export type SelectOption = {
    label: string;
    value: string;
    avatarUrl?: string;
    disabled?: boolean;
    inactive?: boolean;
    nonSelectable?: boolean;
    children?: SelectOption[];
};

export type FieldOptionsPage = {
    options: SelectOption[];
    hasMore: boolean;
};

export type FieldOptionsLoader = {
    (fieldKey: string, keyword?: string): Promise<SelectOption[]>;
    (fieldKey: string, keyword: string | undefined, page: number): Promise<SelectOption[] | FieldOptionsPage>;
};

export type FieldOptionSource = {
    url: string;
    queryParam: string;
    labelField: string;
    valueField: string;
};

export type EntityFieldDef = {
    /** Presentation only; query values and labels remain plain serializable data. */
    filterIcon?: ReactNode;
    renderFilterOption?: (option: SelectOption) => ReactNode;
    related?: { entity: string; fields: EntityFieldDef[] };
    groupOnly?: boolean;
    valueAliases?: Record<string, string>;
    normalizationVersion?: string;
    key: string;
    label: string;
    type: FieldValueType;
    dateType?: 'date' | 'timestamptz';
    operators: FilterOperator[];
    operatorLabels?: Partial<Record<FilterOperator, string>>;
    options?: SelectOption[];
    optionSource?: FieldOptionSource;
    optionsLoadable?: boolean;
    optionsSearchable?: boolean;
    sortable?: boolean;
    groupable?: boolean;
    colorable?: boolean;
};

export type FilterCondition = {
    type: 'condition';
    field: string;
    op: FilterOperator;
    value?: unknown;
    /** Resource ID -> label snapshot used to keep remote selections readable. */
    dicts?: Record<string, string>;
    /** Original operator returned by Query Platform, used for lossless round trips. */
    backendOperator?: string;
    /** Original related predicate for unknown-Schema round trips. */
    backendValue?: unknown;
    /** Explains why this condition cannot be edited with the current Schema. */
    renderError?: string;
};

export type FilterGroup = {
    type: 'group';
    logic: 'and' | 'or';
    children: Array<FilterGroup | FilterCondition>;
};

export type EntitySortRule = {
    field: string;
    order: 'asc' | 'desc';
};

export type EntityColumnConfig = {
    visible: string[];
    order: string[];
    widths: Record<string, number>;
    fixedLeft?: string[];
};

export type EntityColumnVisibilityMigration = {
    version: string;
    visible: string[];
};

export type EntityViewConfig = {
    baseView?: string;
    keyword?: string;
    filter?: FilterGroup;
    sort?: EntitySortRule[];
    /** Ordered grouping fields. Query Platform supports at most three levels. */
    groupBy?: string[];
    colorBy?: string;
    includeClosed?: boolean;
    columns?: EntityColumnConfig;
    pageSize?: number;
    density?: 'compact' | 'normal';
    schemaVersion?: number;
};

export type ViewCollaborator = {
    type: 'user' | 'group';
    id: string;
    name?: string;
    avatarUrl?: string;
    role: 'viewer' | 'editor';
};

export type ViewNavConfig = {
    pinned: boolean;
    scope: 'personal' | 'space';
    parentId?: string;
    sortOrder?: number;
};

export type EntityViewPermissions = {
    canEditInfo?: boolean;
    canCopy?: boolean;
    canEdit: boolean;
    canDelete: boolean;
    canChangeVisibility: boolean;
};

export type EntityViewContext = {
    spaceId?: string | null;
    currentUserId?: string;
    currentUserName?: string;
};

export type EntityView = {
    management?: QueryViewSettings;
    id: string;
    entity: EntityKind;
    spaceId?: string;
    spaceIds?: string[];
    name: string;
    visibility: 'private' | 'space' | 'specified';
    collaborators?: ViewCollaborator[];
    config: EntityViewConfig;
    nav?: ViewNavConfig;
    isSystem?: boolean;
    enableWrite?: boolean;
    editable?: boolean;
    deletable?: boolean;
    permissions?: EntityViewPermissions;
    ownerUserId?: string;
    ownerName?: string;
    ownerAvatarUrl?: string;
    createdAt?: number;
    updatedAt?: number;
    revision?: number;
    isPinned?: boolean;
    pinnedAt?: string | number;
};

export type EntityViewFetchWithPinsResult = {
    views: EntityView[];
    pinnedViews: EntityView[];
};

export type EntityViewPayload = {
    management?: QueryViewSettings;
    entity?: EntityKind;
    spaceId?: string | null;
    spaceIds?: string[];
    name: string;
    visibility: EntityView['visibility'];
    collaborators?: ViewCollaborator[];
    nav?: ViewNavConfig;
    config: EntityViewConfig;
};

export type EntityViewStore = {
    copy?: (viewId: string, context: EntityViewContext) => Promise<EntityView>;
    fetch: (context: EntityViewContext) => Promise<EntityView[]>;
    fetchWithPins?: (context: EntityViewContext) => Promise<EntityViewFetchWithPinsResult>;
    pin?: (viewId: string) => Promise<void>;
    unpin?: (viewId: string) => Promise<void>;
    create: (payload: EntityViewPayload, context: EntityViewContext) => Promise<EntityView>;
    update: (
        viewId: string,
        payload: Partial<EntityViewPayload>,
        context: EntityViewContext,
    ) => Promise<EntityView>;
    delete: (viewId: string, context: EntityViewContext) => Promise<void>;
};

export type EntityColumnDef<Row> = {
    /** Display classification includes columns that cannot be filtered. */
    dataType?: string;
    key: string;
    label: string;
    header?: ReactNode;
    /** Query sort field when the display column uses a different key. */
    sortField?: string;
    defaultVisible?: boolean;
    width?: number;
    minWidth?: number;
    maxWidth?: number;
    sortable?: boolean;
    groupable?: boolean;
    colorable?: boolean;
    fixed?: 'left' | 'right';
    render?: (row: Row) => ReactNode;
};

export type EntityQueryRequest = {
    groupMode?: 'combination';
    viewId?: string;
    spaceId?: string | null;
    spaceIds?: string[];
    currentUserId?: string;
    config: EntityViewConfig;
    page?: number;
    pageSize: number;
    cursor?: string;
    groupPath?: EntityGroupPathSegment[];
};

export type EntityGroupPathSegment = {
    key: string;
    value: unknown | null;
};

export type EntityQueryGroup = {
    key: string;
    value: unknown | null;
    count: number;
    children?: EntityQueryGroup[];
};

export type EntityGroupsRequest = {
    groupMode?: 'combination';
    viewId?: string;
    spaceId?: string | null;
    spaceIds?: string[];
    currentUserId?: string;
    config: EntityViewConfig;
};

export type EntityGroupsResponse = {
    groups: EntityQueryGroup[];
    dicts?: Record<string, Record<string, string>>;
    warnings?: string[];
};

export type EntityQueryResponse<Row> = {
    list: Row[];
    total: number;
    page: number;
    pageSize: number;
    hasMore?: boolean;
    nextCursor?: string;
    summary?: Record<string, number>;
    groups?: EntityQueryGroup[];
    appliedConfig?: EntityViewConfig;
    warnings?: string[];
};

export type EntityListConfig<Row> = {
    entity: EntityKind;
    title: string;
    searchPlaceholder?: string;
    allowSaveSystemViews?: boolean;
    rowKey: keyof Row | ((row: Row) => string);
    defaultViewId: string;
    fields: EntityFieldDef[];
    columns: EntityColumnDef<Row>[];
    systemViews: EntityView[];
    views?: EntityViewStore;
    viewCollaboratorOptions?: SelectOption[];
    viewCollaboratorSearch?: (keyword: string) => Promise<SelectOption[]>;
    filterUserSearch?: (keyword: string) => Promise<SelectOption[]>;
    filterUserResolve?: (userIds: string[]) => Promise<SelectOption[]>;
    loadFilterOptions?: FieldOptionsLoader;
    viewNavigationConfigurable?: boolean;
    groupingConfigurable?: boolean;
    coloringConfigurable?: boolean;
    showSavedViewsInList?: boolean;
    savedViewsReplaceSystemViews?: boolean;
    persistTemporaryFilters?: boolean;
    /** One-time default column upgrade for system lists; saved views keep their own columns. */
    columnVisibilityMigration?: EntityColumnVisibilityMigration;
    columnWidthStorageVersion?: string;
    tableClassName?: string;
    query: (request: EntityQueryRequest) => Promise<EntityQueryResponse<Row>>;
    queryGroups?: (request: EntityGroupsRequest) => Promise<EntityGroupsResponse>;
    getDetailPath: (row: Row, context: { locationPath: string; locationSearch: string }) => string;
    summaryCards?: Array<{
        key: string;
        label: string;
        hint?: string;
    }>;
};
