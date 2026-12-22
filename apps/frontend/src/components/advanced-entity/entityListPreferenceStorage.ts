import {
  normalizeEntityGroupBy,
  normalizeEntityViewConfig,
} from "./advancedEntityModel";
import type {
  EntityColumnConfig,
  EntityColumnDef,
  EntityColumnVisibilityMigration,
  EntityFieldDef,
  EntityKind,
  EntitySortRule,
  EntityViewConfig,
  FilterCondition,
  FilterGroup,
  FilterOperator,
} from "./advancedEntityTypes";

const STORAGE_PREFIX = "aicp.advanced-entity.list-preferences.v2";
const STORAGE_VERSION = 2;
const FILTER_OPERATORS = new Set<FilterOperator>([
  "any",
  "none",
  "all",
  "eq",
  "neq",
  "in",
  "notIn",
  "containsAll",
  "notContainsAll",
  "setEquals",
  "contains",
  "notContains",
  "empty",
  "notEmpty",
  "gt",
  "gte",
  "lt",
  "lte",
  "between",
]);

type StorageLike = Pick<Storage, "getItem" | "setItem" | "removeItem">;

export type EntityListPreferenceContext = {
  entity: EntityKind | 'resource-calendar';
  spaceId?: string | null;
  currentUserId?: string;
  viewId: string;
};

export type EntityListPreferencePatch = {
  filter?: FilterGroup | null;
  sort?: EntitySortRule[] | null;
  groupBy?: string[] | null;
  columns?: EntityColumnConfig | null;
  pageSize?: number | null;
};

type StoredEntityListPreferences = {
  version: 2;
  normalizationVersion?: string;
  columnVisibilityMigrationVersion?: string;
  preferences: Record<string, unknown>;
};

export function buildEntityListPreferenceStorageKey(
  context: EntityListPreferenceContext,
) {
  return [
    STORAGE_PREFIX,
    normalizeStorageKeyPart(context.entity),
    normalizeStorageKeyPart(context.spaceId, "global"),
    normalizeStorageKeyPart(context.currentUserId, "anonymous"),
    normalizeStorageKeyPart(context.viewId),
  ].join(".");
}

export function loadEntityListPreferences<Row>(
  context: EntityListPreferenceContext,
  compatibility: {
    fields: EntityFieldDef[];
    columns: EntityColumnDef<Row>[];
    columnVisibilityMigration?: EntityColumnVisibilityMigration;
  },
  storage: StorageLike | undefined = getLocalStorage(),
): EntityListPreferencePatch | undefined {
  if (!storage) return undefined;
  try {
    const stored = readStoredPreferences(context, storage);
    const migration = compatibility.columnVisibilityMigration;
    if (!stored && !migration) return undefined;
    const normalized = normalizeStoredPreferences(
      stored?.preferences ?? {},
      compatibility,
    );
    const migrateColumns = Boolean(
      migration &&
      stored?.columnVisibilityMigrationVersion !== migration.version &&
      migration.visible.length > 0 &&
      migration.visible.every((key) => compatibility.columns.some((column) => column.key === key)),
    );
    if (migrateColumns && migration) {
      const columns = normalized.columns ?? normalizeEntityViewConfig(undefined, compatibility.columns).columns!;
      normalized.columns = {
        ...columns,
        visible: [...new Set([...columns.visible, ...migration.visible])],
      };
    }
    const normalizationVersion = compatibility.fields
      .filter((field) => field.normalizationVersion)
      .map((field) => `${field.key}:${field.normalizationVersion}`)
      .sort()
      .join("|");
    if (
      migrateColumns ||
      (stored && normalizationVersion &&
        stored.normalizationVersion !== normalizationVersion)
    ) {
      try {
        storage.setItem(
          buildEntityListPreferenceStorageKey(context),
          JSON.stringify({
            ...stored,
            version: STORAGE_VERSION,
            normalizationVersion,
            ...(migrateColumns ? { columnVisibilityMigrationVersion: migration!.version } : {}),
            preferences: { ...stored?.preferences, ...normalized },
          }),
        );
      } catch {
        /* Read remains usable when browser storage is full or read-only. */
      }
    }
    return Object.keys(normalized).length > 0 ? normalized : undefined;
  } catch {
    return undefined;
  }
}

export function saveEntityListPreferences(
  context: EntityListPreferenceContext,
  patch: EntityListPreferencePatch,
  storage: StorageLike | undefined = getLocalStorage(),
) {
  if (!storage) return;
  let current: Record<string, unknown> = {};
  let normalizationVersion: string | undefined;
  let columnVisibilityMigrationVersion: string | undefined;
  try {
    const stored = readStoredPreferences(context, storage);
    current = stored?.preferences ?? {};
    normalizationVersion = stored?.normalizationVersion;
    columnVisibilityMigrationVersion = stored?.columnVisibilityMigrationVersion;
  } catch {
    // Replace malformed legacy data with the next valid preference update.
  }
  try {
    const next = { ...current };
    (Object.keys(patch) as Array<keyof EntityListPreferencePatch>).forEach(
      (key) => {
        const value = patch[key];
        if (value === undefined) return;
        next[key] = value;
      },
    );
    const payload: StoredEntityListPreferences = {
      version: STORAGE_VERSION,
      normalizationVersion,
      columnVisibilityMigrationVersion,
      preferences: next,
    };
    storage.setItem(
      buildEntityListPreferenceStorageKey(context),
      JSON.stringify(payload),
    );
  } catch {
    // Browser storage can be disabled or full. Keep the list usable without persistence.
  }
}

export function clearEntityListPreferences(
  context: EntityListPreferenceContext,
  storage: StorageLike | undefined = getLocalStorage(),
) {
  if (!storage) return;
  try {
    storage.removeItem(buildEntityListPreferenceStorageKey(context));
  } catch {
    // Ignore storage failures because the server-side view remains authoritative.
  }
}

export function applyEntityListPreferences(
  config: EntityViewConfig,
  preferences: EntityListPreferencePatch | undefined,
): EntityViewConfig {
  if (!preferences) return config;
  const next = { ...config };
  if ("filter" in preferences) {
    if (preferences.filter) next.filter = preferences.filter;
    else delete next.filter;
  }
  if ("sort" in preferences) {
    if (preferences.sort) next.sort = preferences.sort;
    else delete next.sort;
  }
  if ("groupBy" in preferences) {
    if (preferences.groupBy?.length) next.groupBy = preferences.groupBy;
    else delete next.groupBy;
  }
  if ("columns" in preferences) {
    if (preferences.columns) next.columns = preferences.columns;
    else delete next.columns;
  }
  if ("pageSize" in preferences) {
    if (preferences.pageSize) next.pageSize = preferences.pageSize;
    else delete next.pageSize;
  }
  return next;
}

function readStoredPreferences(
  context: EntityListPreferenceContext,
  storage: StorageLike,
): StoredEntityListPreferences | undefined {
  const raw = storage.getItem(buildEntityListPreferenceStorageKey(context));
  if (!raw) return undefined;
  const parsed: unknown = JSON.parse(raw);
  if (
    !isRecord(parsed) ||
    parsed.version !== STORAGE_VERSION ||
    !isRecord(parsed.preferences)
  ) {
    return undefined;
  }
  return parsed as StoredEntityListPreferences;
}

function normalizeStoredPreferences<Row>(
  value: Record<string, unknown>,
  compatibility: {
    fields: EntityFieldDef[];
    columns: EntityColumnDef<Row>[];
  },
): EntityListPreferencePatch {
  const normalized: EntityListPreferencePatch = {};
  if (value.filter === null) {
    normalized.filter = null;
  } else if (value.filter !== undefined) {
    const filter = normalizeFilterGroup(value.filter, compatibility.fields);
    if (filter) normalized.filter = filter;
  }

  if (value.sort === null) {
    normalized.sort = null;
  } else if (Array.isArray(value.sort)) {
    const sort = normalizeSortRules(value.sort, compatibility.fields);
    if (value.sort.length === 0 || sort.length > 0) normalized.sort = sort;
  }

  if (value.groupBy === null) {
    normalized.groupBy = null;
  } else if (Array.isArray(value.groupBy)) {
    const groupBy = normalizeEntityGroupBy(value.groupBy, compatibility.fields);
    if (value.groupBy.length === 0 || groupBy)
      normalized.groupBy = groupBy ?? [];
  }

  if (value.columns === null) {
    normalized.columns = null;
  } else if (
    isColumnConfig(value.columns) &&
    hasCompatibleColumn(value.columns, compatibility.columns)
  ) {
    normalized.columns = normalizeEntityViewConfig(
      { columns: value.columns },
      compatibility.columns,
    ).columns;
  }

  if (value.pageSize === null) {
    normalized.pageSize = null;
  } else if (isSupportedPageSize(value.pageSize)) {
    normalized.pageSize = value.pageSize;
  }
  return normalized;
}

function normalizeFilterGroup(
  value: unknown,
  fields: EntityFieldDef[],
): FilterGroup | undefined {
  if (
    !isRecord(value) ||
    value.type !== "group" ||
    (value.logic !== "and" && value.logic !== "or")
  ) {
    return undefined;
  }
  if (!Array.isArray(value.children)) return undefined;
  const fieldByKey = new Map(fields.map((field) => [field.key, field]));
  const children: Array<FilterGroup | FilterCondition> = [];
  value.children.forEach((child) => {
    if (isRecord(child) && child.type === "group") {
      const group = normalizeFilterGroup(child, fields);
      if (group) children.push(group);
      return;
    }
    const condition = normalizeFilterCondition(child, fieldByKey);
    if (condition) children.push(condition);
  });
  if (value.children.length > 0 && children.length === 0) return undefined;
  return { type: "group", logic: value.logic, children };
}

function normalizeFilterCondition(
  value: unknown,
  fieldByKey: Map<string, EntityFieldDef>,
): FilterCondition | undefined {
  if (
    !isRecord(value) ||
    value.type !== "condition" ||
    typeof value.field !== "string"
  )
    return undefined;
  if (
    typeof value.op !== "string" ||
    !FILTER_OPERATORS.has(value.op as FilterOperator)
  )
    return undefined;
  const field = fieldByKey.get(value.field);
  const operator = value.op as FilterOperator;
  if (!field || !field.operators.includes(operator)) return undefined;
  if ("value" in value && !field.related && !isFilterValue(value.value)) return undefined;

  const condition: FilterCondition = {
    type: "condition",
    field: value.field,
    op: operator,
  };
  if ("value" in value) {
    const aliases = field.valueAliases ?? {};
    const normalize = (v: unknown) =>
      typeof v === "string" ? (aliases[v] ?? v) : v;
    condition.value = field.related && !['empty','notEmpty'].includes(operator)
      ? normalizeFilterGroup(value.value, field.related.fields)
      : Array.isArray(value.value)
      ? [...new Set(value.value.map(normalize))]
      : normalize(value.value);
  }
  const dicts = normalizeDicts(value.dicts);
  if (dicts) {
    const aliases = field.valueAliases ?? {};
    condition.dicts = Object.fromEntries(
      Object.entries(dicts).map(([key, label]) => [
        aliases[key] ?? key,
        aliases[label] ?? label,
      ]),
    );
  }
  if (typeof value.backendOperator === "string")
    condition.backendOperator = value.backendOperator;
  return condition;
}

function normalizeSortRules(
  value: unknown[],
  fields: EntityFieldDef[],
): EntitySortRule[] {
  const sortable = new Set(
    fields.filter((field) => field.sortable).map((field) => field.key),
  );
  const seen = new Set<string>();
  return value.flatMap((item) => {
    if (
      !isRecord(item) ||
      typeof item.field !== "string" ||
      seen.has(item.field)
    )
      return [];
    if (
      !sortable.has(item.field) ||
      (item.order !== "asc" && item.order !== "desc")
    )
      return [];
    seen.add(item.field);
    return [{ field: item.field, order: item.order }];
  });
}

function isColumnConfig(value: unknown): value is EntityColumnConfig {
  if (!isRecord(value)) return false;
  if (
    !isStringArray(value.visible) ||
    !isStringArray(value.order) ||
    !isRecord(value.widths)
  )
    return false;
  if (value.fixedLeft !== undefined && !isStringArray(value.fixedLeft))
    return false;
  return Object.values(value.widths).every(
    (width) => typeof width === "number" && Number.isFinite(width),
  );
}

function hasCompatibleColumn<Row>(
  value: EntityColumnConfig,
  columns: EntityColumnDef<Row>[],
) {
  const currentKeys = new Set(columns.map((column) => column.key));
  return [...value.visible, ...value.order, ...Object.keys(value.widths)].some(
    (key) => currentKeys.has(key),
  );
}

function isSupportedPageSize(value: unknown): value is number {
  return (
    typeof value === "number" &&
    Number.isInteger(value) &&
    value >= 1 &&
    value <= 100
  );
}

function isFilterValue(value: unknown): boolean {
  if (value === null || ["string", "number", "boolean"].includes(typeof value))
    return true;
  return (
    Array.isArray(value) &&
    value.every(
      (item) =>
        item === null || ["string", "number", "boolean"].includes(typeof item),
    )
  );
}

function normalizeDicts(value: unknown): Record<string, string> | undefined {
  if (!isRecord(value)) return undefined;
  const entries = Object.entries(value).filter(
    (entry): entry is [string, string] => typeof entry[1] === "string",
  );
  return entries.length > 0 ? Object.fromEntries(entries) : undefined;
}

function isStringArray(value: unknown): value is string[] {
  return (
    Array.isArray(value) && value.every((item) => typeof item === "string")
  );
}

function normalizeStorageKeyPart(value: unknown, fallback = "unknown") {
  const normalized = String(value ?? "").trim() || fallback;
  return encodeURIComponent(normalized);
}

function getLocalStorage(): StorageLike | undefined {
  if (typeof window === "undefined") return undefined;
  try {
    return window.localStorage;
  } catch {
    return undefined;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}
