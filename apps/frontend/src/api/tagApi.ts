/**
 * @file src/api/tagApi.ts
 * @module api
 * @description 需求、缺陷与项目标签字典查询及替换接口。
 * @owner miquel-fe
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { invalidateBugCollectionQueries } from '@/api/bugApi';
import { invalidateProjectCollectionQueries, invalidateRequirementCollectionQueries, type Project } from '@/api/requirementApi';
import type { BugDetail } from '@/types/bug';
import type { Requirement } from '@/types/requirementWorkflow';
import type { WorkItemTag, WorkItemTagsResponse } from '@/types/tag';
import { request } from '@/utils/request';

const TAG_PAGE_SIZE = 100;
const MAX_TAG_PAGES = 200;

export type WorkItemTagEntity = 'requirement' | 'bug' | 'project';

interface TagsPageResponse {
    list: WorkItemTag[];
    page: number;
    pageSize: number;
    total: number;
}

export function visibleTagsQueryKey(spaceId: string) {
    return ['tags', 'visible', spaceId] as const;
}

async function fetchTagsPage(spaceId: string, page: number): Promise<TagsPageResponse> {
    const params = new URLSearchParams({
        spaceId,
        page: String(page),
        pageSize: String(TAG_PAGE_SIZE),
    });
    const { data } = await request.get<TagsPageResponse>(`/api/tags?${params.toString()}`);
    return data;
}

/** 标签字典允许超过单页上限；详情选择器读取全部页，避免只能选到前 100 个。 */
export async function fetchAllVisibleTags(spaceId: string): Promise<WorkItemTag[]> {
    const normalizedSpaceId = spaceId.trim();
    if (!normalizedSpaceId) return [];

    const byId = new Map<string, WorkItemTag>();
    for (let page = 1; page <= MAX_TAG_PAGES; page += 1) {
        const response = await fetchTagsPage(normalizedSpaceId, page);
        const before = byId.size;
        for (const tag of response.list ?? []) {
            if (tag?.id) byId.set(tag.id, tag);
        }
        if (byId.size >= response.total || response.list.length < TAG_PAGE_SIZE || byId.size === before) {
            break;
        }
    }
    return [...byId.values()];
}

export function useVisibleTagsQuery(spaceId: string) {
    const normalizedSpaceId = spaceId.trim();
    return useQuery({
        queryKey: visibleTagsQueryKey(normalizedSpaceId),
        queryFn: () => fetchAllVisibleTags(normalizedSpaceId),
        enabled: Boolean(normalizedSpaceId),
        staleTime: 60_000,
    });
}

export interface RequirementInteractionPolicy {
    isControlledBusinessLine: boolean;
    disabledTagCodes: string[];
    hiddenDecisionCodes: string[];
}

export function useRequirementInteractionPolicyQuery(requirementId: string) {
    const normalizedId = requirementId.trim();
    return useQuery({
        queryKey: ['requirement-interaction-policy', normalizedId],
        queryFn: async () => (await request.get<RequirementInteractionPolicy>(`/api/requirements/${encodeURIComponent(normalizedId)}/interaction-policy`)).data,
        enabled: Boolean(normalizedId),
        staleTime: 60_000,
    });
}

async function replaceRequirementTags(id: string, names: string[]): Promise<WorkItemTagsResponse> {
    const { data } = await request.put<WorkItemTagsResponse>(
        `/api/requirements/${encodeURIComponent(id)}/tags`,
        { names },
    );
    return data;
}

async function replaceBugTags(id: string, spaceId: string, names: string[]): Promise<WorkItemTagsResponse> {
    const { data } = await request.put<WorkItemTagsResponse>(
        `/api/bugs/${encodeURIComponent(id)}/tags`,
        { names, spaceId },
    );
    return data;
}

async function replaceProjectTags(id: string, names: string[]): Promise<WorkItemTagsResponse> {
    const { data } = await request.put<WorkItemTagsResponse>(
        `/api/projects/${encodeURIComponent(id)}/tags`,
        { names },
    );
    return data;
}

function mergeTagsById(current: WorkItemTag[], added: WorkItemTag[]) {
    const byId = new Map(current.map((tag) => [tag.id, tag]));
    for (const tag of added) byId.set(tag.id, tag);
    return [...byId.values()];
}

export function useReplaceWorkItemTagsMutation({
    entity,
    id,
    spaceId,
}: {
    entity: WorkItemTagEntity;
    id: string;
    spaceId: string;
}) {
    const queryClient = useQueryClient();
    const normalizedSpaceId = spaceId.trim();
    return useMutation({
        mutationFn: (names: string[]) => {
            if (entity === 'requirement') return replaceRequirementTags(id, names);
            if (entity === 'project') return replaceProjectTags(id, names);
            return replaceBugTags(id, normalizedSpaceId, names);
        },
        onSuccess: ({ tags }) => {
            queryClient.invalidateQueries({ queryKey: ['collaboration-assessment'] });
            if (entity === 'requirement') {
                // 同步更新 tags 到本地缓存，同时 invalidate 触发完整刷新
                // （后端 syncBusinessLines 可能更新了 businessIds，需要重新获取）
                queryClient.setQueryData<Requirement>(['requirement', id], (current) => (
                    current ? { ...current, tags } : current
                ));
                invalidateRequirementCollectionQueries(queryClient);
                void queryClient.invalidateQueries({ queryKey: ['query-view-search'] });
                void queryClient.invalidateQueries({ queryKey: ['requirement', id] });
            } else if (entity === 'bug') {
                queryClient.setQueryData<BugDetail>(['bug-detail', id], (current) => (
                    current ? { ...current, tags } : current
                ));
                invalidateBugCollectionQueries(queryClient);
            } else {
                queryClient.setQueryData<Project>(['project-detail', id], (current) => (
                    current ? { ...current, tags } : current
                ));
                invalidateProjectCollectionQueries(queryClient);
            }
            if (normalizedSpaceId) {
                queryClient.setQueryData<WorkItemTag[]>(visibleTagsQueryKey(normalizedSpaceId), (current) => (
                    current ? mergeTagsById(current, tags) : current
                ));
            }
        },
    });
}
