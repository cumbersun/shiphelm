/**
 * @file src/api/projectEnumApi.ts
 * @module api
 * @description 项目 enum_configs 查询（GET /api/enums?entityType=project）。
 * @owner miquel-fe
 */
import { useQuery } from '@tanstack/react-query';
import { fetchEnums, type EnumItem, type EnumMap } from '@/api/enumApi';

/** 与 enum_configs.field_key 一致，真源见接口契约 §三。 */
export const PROJECT_ENUM_FIELD_KEYS = [
    'status',
    'projectLevel',
    'projectType',
    'healthStatus',
    'benefitAchievement',
] as const;

export type ProjectEnumFieldKey = (typeof PROJECT_ENUM_FIELD_KEYS)[number];

export type ProjectEnumItem = EnumItem;
export type ProjectEnumsMap = Partial<Record<ProjectEnumFieldKey, ProjectEnumItem[]>>;

export async function fetchProjectEnums(options?: { showAll?: boolean }): Promise<ProjectEnumsMap> {
    const data = await fetchEnums({
        entityType: 'project',
        keys: [...PROJECT_ENUM_FIELD_KEYS],
        showAll: options?.showAll,
    });
    return normalizeProjectEnumsMap(data);
}

function normalizeProjectEnumsMap(data: EnumMap): ProjectEnumsMap {
    const out: ProjectEnumsMap = {};
    for (const key of PROJECT_ENUM_FIELD_KEYS) {
        out[key] = Array.isArray(data[key]) ? data[key] : [];
    }
    return out;
}

export function useProjectEnumsQuery(options?: { enabled?: boolean; showAll?: boolean }) {
    return useQuery({
        queryKey: ['project-enums', options?.showAll ?? false] as const,
        queryFn: () => fetchProjectEnums({ showAll: options?.showAll }),
        staleTime: 5 * 60_000,
        enabled: options?.enabled ?? true,
    });
}
